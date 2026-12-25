package device

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/direct"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/lockdown"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/pairing"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/vpnpeer"
)

const (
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

func (r *PairingRecord) udid() string {
	if r.Lockdown != nil {
		return r.Lockdown.UDID
	}
	return r.Remote.DeviceUDID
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
	var directErr error
	if record != nil && record.Lockdown != nil {
		directErr = probeDirect(ctx)
		if directErr == nil {
			return Route{Direct: true}, nil
		}
	}
	peer, err := vpnpeer.Find(ctx, port, true)
	if ctx.Err() != nil {
		return Route{}, ctx.Err()
	}
	if err != nil {
		return Route{}, E.Errors(directErr, err)
	}
	return Route{LocalNetwork: peer.LocalNetwork}, nil
}

func probeDirect(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, directProbeTimeout)
	defer cancel()
	kind, err := lockdown.QueryType(ctx, new(direct.Dialer).Dial)
	if err != nil {
		return err
	}
	if kind != "com.apple.mobile.lockdown" {
		return E.New("direct: unexpected lockdown type ", kind)
	}
	return nil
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
	for _, allowLocal := range []bool{true, false} {
		if allowLocal && !coredevice.IsGuest(record.udid()) {
			continue
		}
		peer, err := vpnpeer.Find(ctx, port, allowLocal)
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
	dialer := new(direct.Dialer)
	return path{
		Route: Route{Direct: true},
		dial: func(ctx context.Context) (*coredevice.Transport, error) {
			return coredevice.DialLockdown(ctx, coredevice.LockdownOptions{Dial: dialer.Dial, Record: record, Logger: s.logger})
		},
		reachable: dialer.Reachable,
	}
}

func (s *Connection) peerPath(record *PairingRecord, peer vpnpeer.Peer, port uint16) path {
	address := netip.AddrPortFrom(peer.Address, port)
	through := path{
		Route:     Route{LocalNetwork: peer.LocalNetwork},
		reachable: func(ctx context.Context) error { return vpnpeer.Check(ctx, address) },
	}
	if record.Lockdown == nil {
		through.dial = func(ctx context.Context) (*coredevice.Transport, error) {
			return coredevice.DialRemotePairing(ctx, coredevice.RemotePairingOptions{Address: address, Record: record.Remote, Logger: s.logger})
		}
		return through
	}
	through.dial = func(ctx context.Context) (*coredevice.Transport, error) {
		return coredevice.DialLockdown(ctx, coredevice.LockdownOptions{
			Dial: func(ctx context.Context, port uint16) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, "tcp", netip.AddrPortFrom(peer.Address, port).String())
			},
			Record: record.Lockdown, Logger: s.logger,
		})
	}
	return through
}
