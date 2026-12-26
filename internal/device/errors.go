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

type problem int

const (
	problemNone problem = iota
	problemNoTunnel
	problemPairingRejected
	problemDeveloperModeOff
	problemNoDiskImage
	problemDiskImage
	problemUnsupported
	problemLoopbackAddress
	problemOther
)

func (p problem) String() string {
	switch p {
	case problemNone:
		return "none"
	case problemNoTunnel:
		return "no tunnel"
	case problemPairingRejected:
		return "pairing rejected"
	case problemDeveloperModeOff:
		return "developer mode off"
	case problemNoDiskImage:
		return "no disk image"
	case problemDiskImage:
		return "disk image"
	case problemUnsupported:
		return "unsupported"
	case problemLoopbackAddress:
		return "loopback address"
	}
	return "other"
}

type deviceError struct {
	problem problem
	err     error
}

func (e *deviceError) Error() string {
	return e.err.Error()
}

func (e *deviceError) Unwrap() error {
	return e.err
}

func problemOf(err error) problem {
	if err == nil {
		return problemNone
	}
	if failure, ok := errors.AsType[*deviceError](err); ok {
		return failure.problem
	}
	_, rejected := errors.AsType[*pairing.RejectedError](err)
	switch {
	case errors.Is(err, coredevice.ErrLoopbackAddress):
		return problemLoopbackAddress
	case errors.Is(err, pairing.ErrVerifyFailed), rejected:
		return problemPairingRejected
	case errors.Is(err, imagemounter.ErrDeveloperModeOff):
		return problemDeveloperModeOff
	case errors.Is(err, imagemounter.ErrNoImage):
		return problemNoDiskImage
	case errors.Is(err, imagemounter.ErrMountFailed):
		return problemDiskImage
	case unreachable(err):
		return problemNoTunnel
	}
	return problemOther
}

func (p problem) stopsConnecting() bool {
	switch p {
	case problemNone, problemNoTunnel, problemOther:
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
