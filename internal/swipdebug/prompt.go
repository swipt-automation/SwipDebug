package swipdebug

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/apps"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/instruments"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/screencapture"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/springboard"
)

const (
	promptDismissal = 500 * time.Millisecond
	captureAttempts = 5
	captureRetry    = 200 * time.Millisecond
)

type prompt struct {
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
	defer s.options.Connection.Hold()()
	shown, err := s.comeForward(ctx, bundleID)
	if err != nil {
		<-s.asking
		return App{}, err
	}
	allowed, err := s.options.Ask(ctx, shown.app, purpose)
	goBack := shown.brought || err == nil && s.takeOpener(bundleID)
	go func() {
		defer func() { <-s.asking }()
		if goBack {
			time.Sleep(promptDismissal)
			s.returnTo(bundleID, !shown.covered)
		}
		if shown.covered {
			s.uncover()
		}
	}()
	if err != nil {
		return App{}, err
	}
	if !allowed {
		return App{}, &requestError{codeDenied, E.New("the person denied ", shown.app.Name)}
	}
	return shown.app, nil
}

func (s *Server) comeForward(ctx context.Context, bundleID string) (shown prompt, err error) {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	err = s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		front, err := instruments.ForegroundApps(ctx, device)
		if err != nil {
			return E.Cause(err, "find the app in front")
		}
		alreadyInFront := slices.Contains(front, s.options.AppBundleID)
		if !alreadyInFront && !slices.Contains(front, bundleID) {
			return &requestError{codeNotInFront, E.New(bundleID, " is not in front")}
		}
		shown.app = s.describe(ctx, device, bundleID)
		if alreadyInFront {
			return nil
		}
		shown.covered = s.cover(ctx, device)
		err = apps.Launch(ctx, device, s.options.AppBundleID, !shown.covered)
		if err != nil {
			if shown.covered {
				s.uncover()
			}
			return E.Cause(err, "bring the prompt to the front")
		}
		shown.brought = true
		return nil
	})
	return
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
		picture, err := screencapture.Capture(ctx, device)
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
	names, err := springboard.AppNames(ctx, device)
	if err != nil {
		s.logger.Warn(err)
	}
	app.Name = names[bundleID]
	if app.Name == "" {
		list, err := apps.List(ctx, device)
		if err != nil {
			s.logger.Warn(err)
		}
		app.Name = common.Find(list, func(it apps.App) bool { return it.BundleID == bundleID }).Name
	}
	if app.Name == "" {
		app.Name = bundleID
	}
	app.Icon, err = springboard.IconPNG(ctx, device, bundleID)
	if err != nil {
		s.logger.Warn(err)
	}
	return app
}

func (s *Server) returnTo(bundleID string, animated bool) {
	ctx, cancel := context.WithTimeout(s.ctx, deviceTimeout)
	defer cancel()
	err := s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		front, err := instruments.ForegroundApps(ctx, device)
		if err != nil {
			return err
		}
		if !slices.Contains(front, s.options.AppBundleID) {
			return nil
		}
		return apps.Launch(ctx, device, bundleID, animated)
	})
	if err != nil {
		s.logger.Warn(E.Cause(err, "return to ", bundleID))
	}
}

func (s *Server) OpenedBy(bundleID string) {
	s.access.Lock()
	connected := false
	for peer := range s.sessions {
		connected = connected || peer.relaying && peer.bundleID == bundleID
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

func (s *Server) takeOpener(bundleID string) bool {
	s.access.Lock()
	defer s.access.Unlock()
	return s.takeOpenerLocked(bundleID)
}

func (s *Server) takeOpenerLocked(bundleID string) bool {
	if s.openedBy != bundleID {
		return false
	}
	s.openedBy = ""
	return true
}
