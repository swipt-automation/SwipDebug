package swipdebug

import (
	"context"
	"errors"
	"net"
	"sync"
	"syscall"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/jitscript"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/apps"
	"github.com/swipt-automation/libcoredevice/debugserver"

	"github.com/google/uuid"
)

type scriptClient struct {
	conn     *clientConn
	cancel   context.CancelCauseFunc
	relaunch bool
	access   sync.Mutex
	ready    bool
}

func (c *scriptClient) listen() {
	defer c.conn.Close()
	for {
		control, err := c.conn.readRequest()
		if err != nil {
			c.access.Lock()
			if !c.ready {
				c.cancel(net.ErrClosed)
			}
			c.access.Unlock()
			return
		}
		if control.Method == "close" {
			c.cancel(net.ErrClosed)
			return
		}
	}
}

func (c *scriptClient) onResume() {
	c.access.Lock()
	defer c.access.Unlock()
	if c.ready {
		return
	}
	if c.relaunch {
		_ = c.conn.succeed(struct{}{})
		c.conn.Close()
	} else if err := c.conn.succeed(jitScriptReadyResult{Finished: false}); err != nil {
		c.cancel(err)
		return
	}
	c.ready = true
}

func (s *Server) startJIT(ctx context.Context, peer *session, conn *clientConn, req request) error {
	relaunch := req.Method == "relaunchWithJIT"
	if (!relaunch && req.Script == nil) || (req.Script != nil && *req.Script == "") {
		return conn.refuse(&requestError{codeScriptFailed, E.New("script must not be empty")})
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	client := &scriptClient{conn: conn, cancel: cancel, relaunch: relaunch}
	if !relaunch {
		go client.listen()
	}

	openCtx, cancelOpen := context.WithTimeout(ctx, deviceTimeout)
	defer cancelOpen()
	services, attachedCtx, release, err := s.options.Connection.OpenDevice(openCtx)
	if err != nil {
		if !E.IsClosedOrCanceled(err) {
			s.logger.Info(E.Cause(err, req.Method, " for ", peer.bundleID))
		}
		return conn.refuse(err)
	}
	defer release()
	stopAttach := context.AfterFunc(attachedCtx, func() { cancel(context.Cause(attachedCtx)) })
	defer stopAttach()
	device := services.Device
	if relaunch {
		if s.options.ServiceUsed != nil {
			s.options.ServiceUsed(uuid.NewString(), peer.bundleID, apps.Service)
		}
		req.Process, err = apps.Launch(openCtx, device, apps.LaunchOptions{
			BundleID:          peer.bundleID,
			Arguments:         req.Arguments,
			Environment:       req.Environment,
			TerminateExisting: true,
			StartStopped:      true,
		})
		if err != nil {
			return conn.refuse(err)
		}
	}

	if s.options.ServiceUsed != nil {
		s.options.ServiceUsed(uuid.NewString(), peer.bundleID, debugserver.Service)
	}
	var resumed bool
	if req.Script == nil {
		err = debugserver.EnableJIT(openCtx, device, req.Process, nil)
	} else {
		var dbg *debugserver.Session
		dbg, err = debugserver.Open(openCtx, device, req.Process)
		cancelOpen()
		if err == nil {
			resumed, err = s.runJITScript(ctx, dbg, req, client)
		}
	}

	if relaunch {
		if err != nil && !resumed {
			_ = conn.refuse(err)
			conn.Close()
			err = E.Errors(err, killProcess(device, req.Process))
		} else {
			client.onResume()
		}
	}
	if err != nil && !E.IsClosedOrCanceled(err) {
		s.logger.Info(E.Cause(err, req.Method, " for ", peer.bundleID))
	}
	if relaunch {
		return err
	}
	if err != nil {
		return conn.refuse(err)
	}
	if !client.ready {
		return conn.succeed(jitScriptReadyResult{Finished: true})
	}
	return conn.succeed(struct{}{})
}

func (s *Server) runJITScript(ctx context.Context, dbg *debugserver.Session, req request, client *scriptClient) (resumed bool, err error) {
	err = jitscript.Run(ctx, *req.Script, jitscript.Options{
		Session:  dbg,
		PID:      req.Process,
		HasTXM:   s.options.HasTXM,
		Logger:   s.logger,
		OnResume: client.onResume,
	})
	state := dbg.State()
	switch {
	case state.Exited || errors.Is(err, debugserver.ErrProcessExited):
		dbg.Close()
		return state.Resumed, nil
	case ctx.Err() != nil:
		err = context.Cause(ctx)
	case err != nil:
		err = &requestError{codeScriptFailed, err}
	}
	if client.relaunch && !state.Resumed {
		if err == nil && !state.Attached {
			err = &requestError{codeScriptFailed, E.New("script did not attach to process ", req.Process)}
		}
		if err != nil {
			return false, E.Errors(err, dbg.CloseWithoutDetach())
		}
	}
	if closeErr := dbg.Close(); err == nil {
		err = closeErr
	}
	return state.Resumed, err
}

func killProcess(device *coredevice.Device, pid uint64) error {
	ctx, cancel := context.WithTimeout(context.Background(), deviceTimeout)
	defer cancel()
	_, err := apps.Signal(ctx, device, pid, syscall.SIGKILL)
	return err
}
