//go:build darwin && cgo

package jitscript

import (
	"context"
	"errors"
	"strconv"
	"strings"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	"github.com/swipt-automation/SwipDebug/internal/jsc"
	"github.com/swipt-automation/libcoredevice/debugserver"
)

type Session interface {
	SendCommand(ctx context.Context, command string, onResume func()) (string, error)
	PrepareMemoryRegion(ctx context.Context, start, length uint64) error
	State() debugserver.SessionState
}

type Options struct {
	Session  Session
	PID      uint64
	HasTXM   bool
	OnResume func()
	Logger   logger.ContextLogger
}

func Run(ctx context.Context, script string, options Options) error {
	if err := ctx.Err(); err != nil {
		return context.Cause(ctx)
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	rt := jsc.New()
	defer rt.Close()

	rt.SetFunction("get_pid", func(args []jsc.Value) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, context.Cause(ctx)
		}
		return options.PID, nil
	})
	rt.SetFunction("hasTXM", func(args []jsc.Value) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, context.Cause(ctx)
		}
		return options.HasTXM, nil
	})
	rt.SetFunction("resume_app", func(args []jsc.Value) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, context.Cause(ctx)
		}
		return "OK", nil
	})
	rt.SetFunction("log", func(args []jsc.Value) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, context.Cause(ctx)
		}
		if options.Logger == nil {
			return nil, nil
		}
		parts := make([]string, len(args))
		for i, arg := range args {
			text, err := arg.ToString()
			if err != nil {
				if errors.Is(err, jsc.ErrTerminated) {
					return nil, err
				}
				continue
			}
			parts[i] = text
		}
		options.Logger.Debug("jit script: ", strings.Join(parts, " "))
		return nil, nil
	})
	rt.SetFunction("send_command", func(args []jsc.Value) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, context.Cause(ctx)
		}
		if len(args) == 0 || args[0].IsNullOrUndefined() {
			return nil, E.New("command must not be null or undefined")
		}
		cmd, err := args[0].ToString()
		if err != nil {
			return nil, err
		}
		switch {
		case strings.HasPrefix(cmd, "vAttach;"):
			target, parseErr := strconv.ParseUint(cmd[len("vAttach;"):], 16, 64)
			if parseErr != nil || target != options.PID {
				return nil, E.New("vAttach is only allowed for process ", options.PID)
			}
		case strings.HasPrefix(cmd, "vAttach"),
			strings.HasPrefix(cmd, "vRun"),
			strings.HasPrefix(cmd, "A"):
			return nil, E.New("command not allowed: ", cmd)
		}
		reply, err := options.Session.SendCommand(ctx, cmd, options.OnResume)
		if errors.Is(err, debugserver.ErrProcessExited) || options.Session.State().Exited {
			cancel(debugserver.ErrProcessExited)
			return reply, nil
		}
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(cmd, "vAttach;") && !strings.HasPrefix(reply, "T") && !strings.HasPrefix(reply, "S") {
			return nil, E.New("attach failed for process ", options.PID, ": ", reply)
		}
		return reply, nil
	})
	rt.SetFunction("prepare_memory_region", func(args []jsc.Value) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, context.Cause(ctx)
		}
		if len(args) < 2 {
			return nil, E.New("prepare_memory_region requires start address and size")
		}
		addr, err := args[0].Uint64()
		if err != nil {
			return nil, E.Cause(err, "invalid start address")
		}
		size, err := args[1].Uint64()
		if err != nil {
			return nil, E.Cause(err, "invalid size")
		}
		if err := options.Session.PrepareMemoryRegion(ctx, addr, size); err != nil {
			if options.Session.State().Exited {
				cancel(debugserver.ErrProcessExited)
			}
			return nil, err
		}
		return "OK", nil
	})

	stop := rt.TerminateOn(ctx)
	defer stop()

	err := rt.Evaluate(script, "jit.js")
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}
