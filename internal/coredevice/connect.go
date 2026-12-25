package coredevice

import (
	"context"
	"net"
	"net/netip"
	"strings"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/lockdown"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/pairing"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/tlspsk"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/tunnel"

	"github.com/google/uuid"
)

// vphone guests are built with chip ID 0xFE01, which their UDID starts with
// (vphone-cli 8c3630c7, Research/Guest/xcode_install_signature_gate.md).
func IsGuest(udid string) bool {
	return strings.HasPrefix(udid, "0000FE01-")
}

func tunnelMTU(udid string) int {
	if IsGuest(udid) {
		return tunnel.GuestMTU
	}
	return tunnel.DefaultMTU
}

type RemotePairingOptions struct {
	Address netip.AddrPort
	Record  *pairing.Record
	Logger  logger.ContextLogger
}

var ErrLoopbackAddress = E.New("remote pairing through a loopback address is refused: " +
	"it leaves the device's remotepairingd unable to set up tunnels until Developer Mode is turned off and on again; " +
	"use the VPN's loopback address (such as 10.7.0.1) instead")

func DialRemotePairing(ctx context.Context, options RemotePairingOptions) (*Transport, error) {
	if address := options.Address.Addr().Unmap(); address.IsLoopback() || address.IsUnspecified() {
		return nil, ErrLoopbackAddress
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", options.Address.String())
	if err != nil {
		return nil, E.Cause(err, "connect to remote pairing")
	}
	session, err := pairing.Verify(ctx, conn, options.Record, options.Logger)
	if err != nil {
		return nil, err
	}
	port, err := session.CreateListener(ctx)
	if err != nil {
		session.Close()
		return nil, err
	}
	options.Logger.Debug("remote pairing listener: ", port)
	tunnelConn, err := dialer.DialContext(ctx, "tcp", netip.AddrPortFrom(options.Address.Addr(), port).String())
	if err != nil {
		session.Close()
		return nil, E.Cause(err, "connect to tunnel port")
	}
	secureConn, err := tlspsk.Client(ctx, tunnelConn, session.Key())
	if err != nil {
		session.Close()
		return nil, E.Cause(err, "tunnel TLS")
	}
	return &Transport{
		Conn: secureConn, session: session, mtu: tunnelMTU(options.Record.DeviceUDID),
		identity: handshakeIdentity(options.Record.Identifier), logger: options.Logger,
	}, nil
}

type LockdownOptions struct {
	Dial   lockdown.Dialer
	Record *lockdown.PairRecord
	Logger logger.ContextLogger
}

func DialLockdown(ctx context.Context, options LockdownOptions) (*Transport, error) {
	heartbeat, err := lockdown.StartHeartbeat(ctx, options.Record, options.Dial, options.Logger)
	if err != nil {
		return nil, E.Cause(err, "start lockdown heartbeat")
	}
	conn, err := lockdown.DialService(ctx, options.Record, options.Dial, lockdown.CoreDeviceProxy, options.Logger)
	if err != nil {
		heartbeat.Close()
		return nil, err
	}
	return &Transport{
		Conn: conn, session: heartbeat, mtu: tunnelMTU(options.Record.UDID),
		identity: handshakeIdentity(options.Record.HostID), logger: options.Logger,
	}, nil
}

// pymobiledevice3 sends a stable host UUID in RSD handshakes
// (pymobiledevice3 9c33842, pymobiledevice3/remote/remotexpc.py:82-110).
func handshakeIdentity(name string) uuid.UUID {
	identity, err := uuid.Parse(name)
	if err != nil {
		identity = uuid.NewSHA1(uuid.NameSpaceOID, []byte("swipdebug:"+name))
	}
	return identity
}
