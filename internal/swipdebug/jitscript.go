package swipdebug

import (
	"context"
	"net"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/jitscript"
	"github.com/swipt-automation/libcoredevice/debugserver"

	"github.com/google/uuid"
)

func (s *Server) enableJITScript(ctx context.Context, peer *session, conn *clientConn, req request) error {
	if req.Process == 0 {
		return conn.refuse(E.New("process must not be zero"))
	}
	if req.Script == "" {
		return conn.refuse(&requestError{codeScriptFailed, E.New("script must not be empty")})
	}

	scriptCtx, cancelScript := context.WithCancelCause(ctx)
	defer cancelScript(nil)
	go func() {
		_, _ = conn.reader.Peek(1)
		cancelScript(net.ErrClosed)
	}()

	openCtx, cancelOpen := context.WithTimeout(scriptCtx, deviceTimeout)
	services, attachedCtx, release, err := s.options.Connection.OpenDevice(openCtx)
	if err != nil {
		cancelOpen()
		if !E.IsClosedOrCanceled(err) {
			s.logger.Info(E.Cause(err, "enable JIT script for ", peer.bundleID))
		}
		return conn.refuse(err)
	}
	defer release()
	dbg, err := debugserver.Open(openCtx, services.Device, req.Process)
	cancelOpen()
	if err != nil {
		if !E.IsClosedOrCanceled(err) {
			s.logger.Info(E.Cause(err, "enable JIT script for ", peer.bundleID))
		}
		return conn.refuse(err)
	}
	defer dbg.Close()

	stopAttach := context.AfterFunc(attachedCtx, func() {
		cancelScript(context.Cause(attachedCtx))
	})
	defer stopAttach()

	if s.options.ServiceUsed != nil {
		s.options.ServiceUsed(uuid.NewString(), peer.bundleID, debugserver.Service)
	}

	var (
		readySent     bool
		readyWriteErr error
	)
	runErr := jitscript.Run(scriptCtx, req.Script, jitscript.Options{
		Session: dbg,
		PID:     req.Process,
		HasTXM:  s.options.HasTXM,
		Logger:  s.logger,
		OnResume: func() {
			if readySent {
				return
			}
			readySent = true
			if writeErr := conn.succeed(jitScriptReadyResult{Finished: false}); writeErr != nil {
				readyWriteErr = writeErr
				cancelScript(writeErr)
			}
		},
	})

	closeErr := dbg.Close()
	if readyWriteErr != nil {
		return readyWriteErr
	}

	var finalErr error
	switch {
	case scriptCtx.Err() != nil:
		finalErr = context.Cause(scriptCtx)
	case runErr != nil:
		finalErr = &requestError{codeScriptFailed, runErr}
	case closeErr != nil:
		finalErr = closeErr
	}
	if finalErr != nil {
		if !E.IsClosedOrCanceled(finalErr) {
			s.logger.Info(E.Cause(finalErr, "enable JIT script for ", peer.bundleID))
		}
		return conn.refuse(finalErr)
	}
	if !readySent {
		return conn.succeed(jitScriptReadyResult{Finished: true})
	}
	return conn.succeed(struct{}{})
}
