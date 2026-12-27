package device

import (
	"cmp"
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
	defaultHostName          = "SwipDebug"
	defaultRemotePairingPort = 49152
	directConnectTimeout     = 5 * time.Second
	directProbeTimeout       = 2 * time.Second
	remotePairingTimeout     = 10 * time.Second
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
	Direct bool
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

func (s *Connection) remotePort() uint16 {
	s.access.Lock()
	defer s.access.Unlock()
	return s.remotePairingPort
}

func (s *Connection) FindRoute(ctx context.Context) (Route, error) {
	if s.options.UseRemoted {
		return Route{Direct: true}, nil
	}
	record, port := s.target()
	if record == nil {
		return Route{}, errNotPaired
	}
	var failure error
	if record.Lockdown != nil {
		failure = s.probeDirect(ctx, record.Lockdown)
		if failure == nil {
			return Route{Direct: true}, nil
		}
	}
	for _, err := range ondevice.Peers(ctx, port) {
		if err == nil {
			return Route{}, nil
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
	if s.options.UseRemoted {
		through := path{
			Route: Route{Direct: true},
			dial: func(ctx context.Context) (*coredevice.Transport, error) {
				return coredevice.DialRemoted(ctx, coredevice.RemotedOptions{
					ClientName: clientName,
					Logger:     s.logger,
				})
			},
		}
		device, err := through.connect(ctx)
		if err != nil {
			return nil, path{}, err
		}
		return device, through, nil
	}
	record, port := s.target()
	if record == nil {
		return nil, path{}, errNotPaired
	}
	var failure error
	if record.Lockdown != nil {
		dialer := new(ondevice.InterfaceDialer)
		through := s.directPath(record.Lockdown, dialer)
		directCtx, cancel := context.WithTimeout(ctx, directConnectTimeout)
		device, err := through.connect(directCtx)
		cancel()
		if err == nil {
			return device, through, nil
		}
		if errors.Is(err, lockdown.ErrInvalidService) {
			upgraded, upgradeErr := s.upgradeLockdown(ctx, record, dialer.Dial)
			if upgradeErr != nil {
				return nil, path{}, upgradeErr
			}
			record, port = upgraded, s.remotePort()
		} else {
			failure = err
			s.logger.Debug("direct connection failed: ", err)
		}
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
			if record.Lockdown != nil && errors.Is(err, lockdown.ErrInvalidService) {
				upgraded, upgradeErr := s.upgradeLockdown(ctx, record, peer.Dial)
				if upgradeErr != nil {
					return nil, path{}, upgradeErr
				}
				record, port = upgraded, s.remotePort()
				through = s.peerPath(record, peer, port)
				device, err = through.connect(ctx)
				if err == nil {
					return device, through, nil
				}
			}
		}
		failure = E.Errors(failure, err)
	}
	return nil, path{}, failure
}

func (s *Connection) upgradeLockdown(ctx context.Context, original *PairingRecord, dial func(ctx context.Context, port uint16) (net.Conn, error)) (*PairingRecord, error) {
	s.logger.Info("the device has no CoreDeviceProxy; pairing for remote pairing")
	setupCtx, cancel := context.WithTimeout(ctx, remotePairingTimeout)
	defer cancel()
	client := lockdown.NewClient(s.lockdownOptions(original.Lockdown, dial))
	conn, err := client.DialService(setupCtx, lockdown.RemotePairing)
	if err != nil {
		return nil, E.Cause(err, "pair for connections over the local network")
	}
	remote, err := pairing.Setup(setupCtx, conn, pairing.SetupOptions{
		HostName: cmp.Or(s.options.HostName, defaultHostName),
		Logger:   s.logger,
	})
	if err != nil {
		return nil, E.Cause(err, "pair for connections over the local network")
	}
	err = client.SetValue(setupCtx, "com.apple.mobile.wireless_lockdown", "EnableWifiConnections", true)
	if err != nil {
		return nil, E.Cause(err, "enable connections over the local network")
	}
	upgraded := &PairingRecord{Remote: remote}
	s.access.Lock()
	if s.record != original {
		s.access.Unlock()
		return nil, errRetarget
	}
	s.record = upgraded
	s.access.Unlock()
	if s.options.SavePairingRecord != nil {
		if err = s.options.SavePairingRecord(ctx, upgraded); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			s.logger.Warn(E.Cause(err, "save upgraded pairing record"))
		}
	}
	return upgraded, nil
}

func (s *Connection) directPath(record *lockdown.PairRecord, dialer *ondevice.InterfaceDialer) path {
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
