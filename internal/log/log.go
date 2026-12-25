package log

import (
	"context"
	"sync/atomic"

	F "github.com/sagernet/sing/common/format"
	"github.com/sagernet/sing/common/logger"
)

type Level uint8

const (
	LevelPanic Level = iota
	LevelFatal
	LevelError
	LevelWarn
	LevelInfo
	LevelDebug
	LevelTrace
)

type output struct {
	maximum Level
	write   func(level Level, message string)
}

var current atomic.Pointer[output]

func SetOutput(maximum Level, write func(level Level, message string)) {
	current.Store(&output{maximum, write})
}

type tagLogger string

func New(tag string) logger.ContextLogger {
	return tagLogger(tag)
}

func (l tagLogger) log(level Level, args []any) {
	target := current.Load()
	if target != nil && level <= target.maximum {
		target.write(level, string(l)+": "+F.ToString(args...))
	}
}

func (l tagLogger) Trace(args ...any) {
	l.log(LevelTrace, args)
}

func (l tagLogger) Debug(args ...any) {
	l.log(LevelDebug, args)
}

func (l tagLogger) Info(args ...any) {
	l.log(LevelInfo, args)
}

func (l tagLogger) Warn(args ...any) {
	l.log(LevelWarn, args)
}

func (l tagLogger) Error(args ...any) {
	l.log(LevelError, args)
}

func (l tagLogger) Fatal(args ...any) {
	l.log(LevelFatal, args)
}

func (l tagLogger) Panic(args ...any) {
	l.log(LevelPanic, args)
}

func (l tagLogger) TraceContext(_ context.Context, args ...any) {
	l.log(LevelTrace, args)
}

func (l tagLogger) DebugContext(_ context.Context, args ...any) {
	l.log(LevelDebug, args)
}

func (l tagLogger) InfoContext(_ context.Context, args ...any) {
	l.log(LevelInfo, args)
}

func (l tagLogger) WarnContext(_ context.Context, args ...any) {
	l.log(LevelWarn, args)
}

func (l tagLogger) ErrorContext(_ context.Context, args ...any) {
	l.log(LevelError, args)
}

func (l tagLogger) FatalContext(_ context.Context, args ...any) {
	l.log(LevelFatal, args)
}

func (l tagLogger) PanicContext(_ context.Context, args ...any) {
	l.log(LevelPanic, args)
}
