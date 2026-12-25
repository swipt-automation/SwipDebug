package device

import (
	"context"
	"errors"
	"net"
	"syscall"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/imagemounter"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/pairing"
)

type Problem int

const (
	ProblemNone Problem = iota
	ProblemNoTunnel
	ProblemPairingRejected
	ProblemDeveloperModeOff
	ProblemNoDiskImage
	ProblemDiskImage
	ProblemUnsupported
	ProblemLoopbackAddress
	ProblemOther
)

func (p Problem) String() string {
	switch p {
	case ProblemNone:
		return "none"
	case ProblemNoTunnel:
		return "no tunnel"
	case ProblemPairingRejected:
		return "pairing rejected"
	case ProblemDeveloperModeOff:
		return "developer mode off"
	case ProblemNoDiskImage:
		return "no disk image"
	case ProblemDiskImage:
		return "disk image"
	case ProblemUnsupported:
		return "unsupported"
	case ProblemLoopbackAddress:
		return "loopback address"
	}
	return "other"
}

type Error struct {
	Problem Problem
	Err     error
}

func (e *Error) Error() string {
	return e.Err.Error()
}

func (e *Error) Unwrap() error {
	return e.Err
}

func newError(problem Problem, message ...any) *Error {
	return &Error{Problem: problem, Err: E.New(message...)}
}

func ProblemOf(err error) Problem {
	if err == nil {
		return ProblemNone
	}
	if problemError, ok := errors.AsType[*Error](err); ok {
		return problemError.Problem
	}
	_, rejected := errors.AsType[*pairing.PairingRejectedError](err)
	switch {
	case errors.Is(err, coredevice.ErrLoopbackAddress):
		return ProblemLoopbackAddress
	case errors.Is(err, pairing.ErrPairVerifyFailed), rejected:
		return ProblemPairingRejected
	case errors.Is(err, imagemounter.ErrDeveloperModeOff):
		return ProblemDeveloperModeOff
	case unreachable(err):
		return ProblemNoTunnel
	}
	return ProblemOther
}

func (p Problem) stopsConnecting() bool {
	switch p {
	case ProblemNone, ProblemNoTunnel, ProblemOther:
		return false
	}
	return true
}

func unreachable(err error) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	if E.IsMulti(err, syscall.ECONNREFUSED, syscall.ETIMEDOUT, syscall.EHOSTUNREACH, syscall.ENETUNREACH,
		syscall.ENETDOWN, syscall.EHOSTDOWN, syscall.EADDRNOTAVAIL) {
		return true
	}
	operationError, ok := errors.AsType[*net.OpError](err)
	return ok && operationError.Op == "dial"
}
