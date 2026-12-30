package swipdebug

import (
	"context"
	"errors"
	"time"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/task"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/apps"
	"github.com/swipt-automation/libcoredevice/screencapture"
	"github.com/swipt-automation/libcoredevice/springboard"
)

const sceneTransition = 2 * time.Second

var errLeft = &requestError{codeCanceled, E.New("the person left the prompt")}

type shownPrompt struct {
	app     App
	brought bool
	covered bool
}

func (s *Server) ask(ctx context.Context, bundleID, purpose string) error {
	select {
	case s.asking <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.asking }()
	if s.hasAnswer(bundleID) {
		return nil
	}
	defer s.options.Connection.Hold()()
	shown, err := s.comeForward(ctx, bundleID)
	if shown.covered {
		defer s.uncover()
	}
	if err != nil {
		return err
	}
	allowed, err := s.prompt(ctx, shown.app, purpose)
	if err == nil {
		err = s.saveGrant(shown.app, allowed)
	}
	if shown.brought && !errors.Is(err, errLeft) {
		phase, _ := s.currentScenePhase()
		if phase != SceneBackground && s.returnTo(bundleID, !shown.covered) {
			left, done := context.WithTimeout(s.ctx, sceneTransition)
			s.awaitScenePhase(left, func(phase ScenePhase) bool { return phase == SceneBackground })
			done()
		}
	}
	return err
}

func (s *Server) prompt(ctx context.Context, app App, purpose string) (allowed bool, err error) {
	arrival, arrived := context.WithTimeoutCause(ctx, sceneTransition, E.New("timed out waiting for SwipDebug to leave the background"))
	defer arrived()
	if !s.awaitScenePhase(arrival, func(phase ScenePhase) bool { return phase != SceneBackground }) {
		return false, context.Cause(arrival)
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

func (s *Server) comeForward(ctx context.Context, bundleID string) (shown shownPrompt, err error) {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	err = s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		var group task.Group
		group.FastFail()
		group.Append0(func(ctx context.Context) error {
			shown.app = s.describe(ctx, device, bundleID)
			return nil
		})
		if !s.sceneIsActive(ctx) {
			shown.brought = true
			group.Append("bring the prompt to the front", func(ctx context.Context) error {
				shown.covered = s.cover(ctx, device)
				_, err := apps.Launch(ctx, device, apps.LaunchOptions{BundleID: s.options.AppBundleID, WithoutAnimation: shown.covered})
				return err
			})
		}
		return group.Run(ctx)
	})
	return
}

func (s *Server) sceneIsActive(ctx context.Context) bool {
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
}

func (s *Server) cover(ctx context.Context, device *coredevice.Device) bool {
	picture, err := screencapture.CapturePNG(ctx, device)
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

func (s *Server) describe(ctx context.Context, device *coredevice.Device, bundleID string) App {
	icon, err := springboard.IconPNG(ctx, device, bundleID)
	if err != nil {
		s.logger.Warn(err)
	}
	return App{BundleID: bundleID, Name: s.nameOf(ctx, device, bundleID), Icon: icon}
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

func (s *Server) returnTo(bundleID string, animated bool) bool {
	ctx, cancel := context.WithTimeout(s.ctx, deviceTimeout)
	defer cancel()
	err := s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		_, err := apps.Launch(ctx, device, apps.LaunchOptions{BundleID: bundleID, WithoutAnimation: !animated})
		return err
	})
	if err != nil {
		s.logger.Warn(E.Cause(err, "return to ", bundleID))
		return false
	}
	return true
}
