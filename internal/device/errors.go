package device

import (
	"context"
	"errors"
	"net"
	"syscall"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/imagemounter"
	"github.com/swipt-automation/libcoredevice/pairing"
)

type UnavailableError struct {
	Reason string
}

func (e *UnavailableError) Error() string {
	return e.Reason
}

type Problem int32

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

type deviceError struct {
	problem Problem
	err     error
}

func (e *deviceError) Error() string {
	return e.err.Error()
}

func (e *deviceError) Unwrap() error {
	return e.err
}

func problemOf(err error) Problem {
	if err == nil {
		return ProblemNone
	}
	if failure, ok := errors.AsType[*deviceError](err); ok {
		return failure.problem
	}
	_, rejected := errors.AsType[*pairing.RejectedError](err)
	switch {
	case errors.Is(err, coredevice.ErrLoopbackAddress):
		return ProblemLoopbackAddress
	case errors.Is(err, pairing.ErrVerifyFailed), rejected:
		return ProblemPairingRejected
	case errors.Is(err, imagemounter.ErrDeveloperModeOff):
		return ProblemDeveloperModeOff
	case errors.Is(err, imagemounter.ErrNoImage):
		return ProblemNoDiskImage
	case errors.Is(err, imagemounter.ErrMountFailed):
		return ProblemDiskImage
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
