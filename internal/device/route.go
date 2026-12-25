package device

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/lockdown"
	"github.com/swipt-automation/libcoredevice/ondevice"
	"github.com/swipt-automation/libcoredevice/pairing"
)

const (
	clientName               = "swipdebug"
	defaultRemotePairingPort = 49152
	directConnectTimeout     = 5 * time.Second
	directProbeTimeout       = 2 * time.Second
)

type PairingRecord struct {
	Remote   *pairing.Record
	Lockdown *lockdown.PairRecord
}

func ParsePairingRecord(data []byte) (*PairingRecord, error) {
	record, err := lockdown.ParsePairRecord(data)
	if err == nil {
		return &PairingRecord{Lockdown: record}, nil
	}
	if !errors.Is(err, lockdown.ErrNotPairRecord) {
		return nil, err
	}
	remote, err := pairing.ParseRecord(data)
	if err != nil {
		return nil, err
	}
	return &PairingRecord{Remote: remote}, nil
}

type Route struct {
	Direct       bool
	LocalNetwork bool
}

type path struct {
	Route
	dial      func(ctx context.Context) (*coredevice.Transport, error)
	reachable func(ctx context.Context) error
}

func (p path) connect(ctx context.Context) (*coredevice.Device, error) {
	transport, err := p.dial(ctx)
	if err != nil {
		return nil, err
	}
	return coredevice.Connect(ctx, transport)
}

func (s *Connection) target() (*PairingRecord, uint16) {
	s.access.Lock()
	defer s.access.Unlock()
	if s.record != nil && s.record.Lockdown != nil {
		return s.record, lockdown.Port
	}
	return s.record, s.remotePairingPort
}

func (s *Connection) FindRoute(ctx context.Context) (Route, error) {
	record, port := s.target()
	var failure error
	if record != nil && record.Lockdown != nil {
		failure = s.probeDirect(ctx, record.Lockdown)
		if failure == nil {
			return Route{Direct: true}, nil
		}
	}
	for peer, err := range ondevice.Peers(ctx, port) {
		if err == nil {
			return Route{LocalNetwork: peer.LocalNetwork}, nil
		}
		failure = E.Errors(failure, err)
	}
	if ctx.Err() != nil {
		return Route{}, ctx.Err()
	}
	return Route{}, failure
}

func (s *Connection) probeDirect(ctx context.Context, record *lockdown.PairRecord) error {
	ctx, cancel := context.WithTimeout(ctx, directProbeTimeout)
	defer cancel()
	return lockdown.NewClient(s.lockdownOptions(record, new(ondevice.InterfaceDialer).Dial)).Probe(ctx)
}

func (s *Connection) connect(ctx context.Context) (*coredevice.Device, path, error) {
	record, port := s.target()
	if record == nil {
		return nil, path{}, errNotPaired
	}
	var failure error
	if record.Lockdown != nil {
		through := s.directPath(record.Lockdown)
		directCtx, cancel := context.WithTimeout(ctx, directConnectTimeout)
		device, err := through.connect(directCtx)
		cancel()
		if err == nil {
			return device, through, nil
		}
		failure = err
		s.logger.Debug("direct connection failed: ", err)
	}
	for peer, err := range ondevice.Peers(ctx, port) {
		if err == nil {
			s.logger.Info("device address: ", peer.Address, ", local network: ", peer.LocalNetwork)
			through := s.peerPath(record, peer, port)
			var device *coredevice.Device
			device, err = through.connect(ctx)
			if err == nil {
				return device, through, nil
			}
		}
		failure = E.Errors(failure, err)
	}
	return nil, path{}, failure
}

func (s *Connection) directPath(record *lockdown.PairRecord) path {
	dialer := new(ondevice.InterfaceDialer)
	return path{
		Route: Route{Direct: true},
		dial: func(ctx context.Context) (*coredevice.Transport, error) {
			return coredevice.DialLockdown(ctx, s.lockdownOptions(record, dialer.Dial))
		},
		reachable: func(ctx context.Context) error { return dialer.Check() },
	}
}

func (s *Connection) peerPath(record *PairingRecord, peer ondevice.Peer, port uint16) path {
	through := path{
		Route:     Route{LocalNetwork: peer.LocalNetwork},
		reachable: func(ctx context.Context) error { return peer.Check(ctx, port) },
	}
	if record.Lockdown == nil {
		through.dial = func(ctx context.Context) (*coredevice.Transport, error) {
			return coredevice.DialRemotePairing(ctx, coredevice.RemotePairingOptions{
				ClientName: clientName, Address: netip.AddrPortFrom(peer.Address, port), Record: record.Remote, Logger: s.logger,
			})
		}
		return through
	}
	through.dial = func(ctx context.Context) (*coredevice.Transport, error) {
		return coredevice.DialLockdown(ctx, s.lockdownOptions(record.Lockdown, peer.Dial))
	}
	return through
}

func (s *Connection) lockdownOptions(record *lockdown.PairRecord, dial func(ctx context.Context, port uint16) (net.Conn, error)) lockdown.Options {
	return lockdown.Options{ClientName: clientName, Dial: dial, Record: record, Logger: s.logger}
}
