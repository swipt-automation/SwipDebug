package swipdebug

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/task"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/apps"
	"github.com/swipt-automation/libcoredevice/instruments"
	"github.com/swipt-automation/libcoredevice/screencapture"
	"github.com/swipt-automation/libcoredevice/springboard"
)

const (
	promptDismissal = 500 * time.Millisecond
	sceneTransition = 2 * time.Second
	captureAttempts = 5
	captureRetry    = 200 * time.Millisecond
)

var errLeft = &requestError{codeCanceled, E.New("the person left the prompt")}

type shownPrompt struct {
	app     App
	brought bool
	covered bool
}

func (s *Server) ask(ctx context.Context, bundleID, purpose string) (app App, err error) {
	select {
	case s.asking <- struct{}{}:
	case <-ctx.Done():
		return App{}, ctx.Err()
	}
	allowed, answered := s.answer(bundleID)
	if answered {
		<-s.asking
		return s.answeredBefore(ctx, bundleID, allowed)
	}
	defer s.options.Connection.Hold()()
	shown, err := s.comeForward(ctx, bundleID)
	if err != nil {
		<-s.asking
		return App{}, err
	}
	allowed, err = s.prompt(ctx, shown.app, purpose)
	goBack := !errors.Is(err, errLeft) && (shown.brought || err == nil && s.takeOpener(bundleID))
	go func() {
		defer func() { <-s.asking }()
		if goBack {
			time.Sleep(promptDismissal)
			phase, _ := s.currentScenePhase()
			if phase != SceneBackground {
				s.returnTo(bundleID, !shown.covered)
			}
		}
		if shown.covered {
			s.uncover()
		}
	}()
	if err != nil {
		return App{}, err
	}
	if !allowed {
		err = s.saveGrant(shown.app, Grant{BundleID: bundleID})
		if err != nil {
			s.logger.Error(err)
		}
		return App{}, &requestError{codeDenied, E.New("the person denied ", shown.app.Name)}
	}
	return shown.app, nil
}

func (s *Server) prompt(ctx context.Context, app App, purpose string) (allowed bool, err error) {
	arrival, arrived := context.WithTimeout(ctx, sceneTransition)
	defer arrived()
	if !s.awaitScenePhase(arrival, func(phase ScenePhase) bool { return phase != SceneBackground }) {
		return false, errLeft
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		if s.awaitScenePhase(ctx, func(phase ScenePhase) bool { return phase == SceneBackground }) {
			cancel(errLeft)
		}
	}()
	allowed, err = s.options.Ask(ctx, app, purpose)
	if err != nil && ctx.Err() != nil {
		return false, context.Cause(ctx)
	}
	return
}

func (s *Server) answeredBefore(ctx context.Context, bundleID string, allowed bool) (app App, err error) {
	s.returnToOpener(bundleID)
	if !allowed {
		return App{}, &requestError{codeDenied, E.New("access is off for ", bundleID)}
	}
	err = s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		app = s.describe(ctx, device, bundleID)
		return nil
	})
	return
}

func (s *Server) comeForward(ctx context.Context, bundleID string) (shown shownPrompt, err error) {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	err = s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		if s.inFront(ctx) {
			shown.app = s.describe(ctx, device, bundleID)
			return nil
		}
		var group task.Group
		group.FastFail()
		group.Append0(func(ctx context.Context) error {
			shown.app = s.describe(ctx, device, bundleID)
			return nil
		})
		group.Append0(func(ctx context.Context) (err error) {
			shown.covered, err = s.replace(ctx, device, bundleID)
			return
		})
		err := group.Run(ctx)
		shown.brought = err == nil
		return err
	})
	return
}

func requireInFront(ctx context.Context, device *coredevice.Device, bundleID string) error {
	front, err := instruments.ForegroundApps(ctx, device)
	if err != nil {
		return E.Cause(err, "find the app in front")
	}
	if !slices.Contains(front, bundleID) {
		return &requestError{codeNotInForeground, E.New(bundleID, " is not in front")}
	}
	return nil
}

// replace puts the app in front in place of bundleID.
func (s *Server) replace(ctx context.Context, device *coredevice.Device, bundleID string) (covered bool, err error) {
	var group task.Group
	group.FastFail()
	group.Append0(func(ctx context.Context) error { return requireInFront(ctx, device, bundleID) })
	group.Append0(func(ctx context.Context) error {
		covered = s.cover(ctx, device)
		return nil
	})
	err = group.Run(ctx)
	if err == nil {
		err = apps.Launch(ctx, device, apps.LaunchOptions{BundleID: s.options.AppBundleID, WithoutAnimation: covered})
		if err != nil {
			err = E.Cause(err, "bring the prompt to the front")
		}
	}
	if err != nil && covered {
		s.uncover()
		covered = false
	}
	return
}

// RunningBoard, which instruments.ForegroundApps goes by, still has the app as
// visible about 12 s after the person left it (iOS 27.4 24D5036l).
func (s *Server) inFront(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, sceneTransition)
	defer cancel()
	s.awaitScenePhase(ctx, func(phase ScenePhase) bool { return phase != SceneInactive })
	phase, _ := s.currentScenePhase()
	return phase == SceneActive
}

func (s *Server) awaitScenePhase(ctx context.Context, reached func(phase ScenePhase) bool) bool {
	for {
		phase, changed := s.currentScenePhase()
		if reached(phase) {
			return true
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return false
		}
	}
}

func (s *Server) currentScenePhase() (phase ScenePhase, changed <-chan struct{}) {
	s.access.Lock()
	defer s.access.Unlock()
	return s.scenePhase, s.scenePhaseChanged
}

func (s *Server) SetScenePhase(phase ScenePhase) {
	s.access.Lock()
	defer s.access.Unlock()
	s.scenePhase = phase
	close(s.scenePhaseChanged)
	s.scenePhaseChanged = make(chan struct{})
	if phase == SceneBackground {
		s.openedBy = ""
	}
}

func (s *Server) cover(ctx context.Context, device *coredevice.Device) bool {
	picture, err := capture(ctx, device)
	if err == nil {
		err = s.options.ShowBackdrop(ctx, picture)
	}
	if err != nil {
		s.logger.Warn(E.Cause(err, "show the screen behind the prompt"))
		return false
	}
	// The app shows the snapshot it was suspended with for a frame when it
	// comes back unless the new one, of the backdrop, is in by then
	// (iOS 27.2 24B115).
	select {
	case <-time.After(400 * time.Millisecond):
	case <-ctx.Done():
	}
	return true
}

func (s *Server) uncover() {
	ctx, cancel := context.WithTimeout(s.ctx, requestTimeout)
	defer cancel()
	err := s.options.ShowBackdrop(ctx, nil)
	if err != nil {
		s.logger.Warn(E.Cause(err, "remove the screen behind the prompt"))
	}
}

// dtscreencaptured rejects a request while it takes another screenshot
// (DDI 27B52 dtscreencaptured 0x10000ee80, 0x10000f048).
func capture(ctx context.Context, device *coredevice.Device) ([]byte, error) {
	for attempt := 1; ; attempt++ {
		picture, err := screencapture.CapturePNG(ctx, device)
		_, rejected := errors.AsType[*coredevice.FeatureError](err)
		if !rejected || attempt == captureAttempts {
			return picture, err
		}
		select {
		case <-time.After(captureRetry):
		case <-ctx.Done():
			return nil, err
		}
	}
}

func (s *Server) describe(ctx context.Context, device *coredevice.Device, bundleID string) App {
	app := App{BundleID: bundleID}
	var group task.Group
	group.Append0(func(ctx context.Context) error {
		app.Name = s.nameOf(ctx, device, bundleID)
		return nil
	})
	group.Append0(func(ctx context.Context) (err error) {
		app.Icon, err = springboard.IconPNG(ctx, device, bundleID)
		return
	})
	err := group.Run(ctx)
	if err != nil {
		s.logger.Warn(err)
	}
	return app
}

func (s *Server) nameOf(ctx context.Context, device *coredevice.Device, bundleID string) string {
	names, err := springboard.HomeScreenNames(ctx, device)
	if err != nil {
		s.logger.Warn(err)
	}
	if name := names[bundleID]; name != "" {
		return name
	}
	list, err := apps.List(ctx, device)
	if err != nil {
		s.logger.Warn(err)
	}
	name := common.Find(list, func(it apps.App) bool { return it.BundleID == bundleID }).Name
	if name == "" {
		return bundleID
	}
	return name
}

func (s *Server) returnTo(bundleID string, animated bool) {
	ctx, cancel := context.WithTimeout(s.ctx, deviceTimeout)
	defer cancel()
	err := s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		return apps.Launch(ctx, device, apps.LaunchOptions{BundleID: bundleID, WithoutAnimation: !animated})
	})
	if err != nil {
		s.logger.Warn(E.Cause(err, "return to ", bundleID))
	}
}

func (s *Server) OpenedBy(bundleID string) {
	s.access.Lock()
	connected := false
	for peer := range s.sessions {
		connected = connected || peer.streaming && peer.bundleID == bundleID
	}
	s.openedBy = bundleID
	if connected {
		s.openedBy = ""
	}
	s.access.Unlock()
	if connected {
		go s.returnTo(bundleID, true)
	}
}

func (s *Server) returnToOpener(bundleID string) {
	if s.takeOpener(bundleID) {
		go s.returnTo(bundleID, true)
	}
}

func (s *Server) takeOpener(bundleID string) bool {
	s.access.Lock()
	defer s.access.Unlock()
	if s.openedBy != bundleID {
		return false
	}
	s.openedBy = ""
	return true
}
