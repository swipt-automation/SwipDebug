package coredevice

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/rsd"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/tunnel"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/xpc"

	"github.com/google/uuid"
)

const checkinLabel = "swipdebug"

type DeviceInfo struct {
	UDID         string
	ProductType  string
	OSVersion    string
	BuildVersion string
	ECID         uint64
}

type Device struct {
	tunnel    *tunnel.Tunnel
	session   controlSession
	rsdConn   *xpc.Conn
	services  map[string]uint16
	info      DeviceInfo
	logger    logger.ContextLogger
	done      chan struct{}
	closeOnce sync.Once
	err       error
}

type controlSession interface {
	io.Closer
	Wait() error
}

func newDevice(ctx context.Context, tun *tunnel.Tunnel, session controlSession, identity uuid.UUID, logger logger.ContextLogger) (*Device, error) {
	d := &Device{
		tunnel:  tun,
		session: session,
		logger:  logger,
		done:    make(chan struct{}),
	}
	err := d.handshake(ctx, identity)
	if err != nil {
		d.fail(err)
		return nil, err
	}
	go d.watch()
	return d, nil
}

func (d *Device) handshake(ctx context.Context, identity uuid.UUID) error {
	port := d.tunnel.Parameters().ServerRSDPort
	if port == 0 {
		port = rsd.Port
	}
	conn, err := d.tunnel.DialTCP(ctx, port)
	if err != nil {
		return E.Cause(err, "connect to RSD")
	}
	d.rsdConn, err = xpc.NewConn(ctx, conn, d.logger)
	if err != nil {
		return E.Cause(err, "connect to RSD")
	}
	peer, err := rsd.Handshake(ctx, d.rsdConn, identity)
	if err != nil {
		return err
	}
	d.services = peer.Services
	properties := peer.Properties
	d.info.UDID, _ = properties["UniqueDeviceID"].(string)
	d.info.ProductType, _ = properties["ProductType"].(string)
	d.info.OSVersion, _ = properties["OSVersion"].(string)
	d.info.BuildVersion, _ = properties["BuildVersion"].(string)
	switch ecid := properties["UniqueChipID"].(type) {
	case uint64:
		d.info.ECID = ecid
	case int64:
		d.info.ECID = uint64(ecid)
	}
	d.logger.Debug("connected to device ", d.info.UDID, ": ", d.info.ProductType, " ", d.info.OSVersion,
		", protocol version ", peer.MessagingProtocolVersion, ", ", len(d.services), " services")
	return nil
}

func (d *Device) watch() {
	go func() {
		err := d.session.Wait()
		d.fail(E.Cause(err, "device control connection closed"))
	}()
	go func() {
		for {
			message, err := d.rsdConn.ReceiveMessage(context.Background())
			if err != nil {
				d.fail(E.Cause(err, "RSD connection closed"))
				return
			}
			if message.Body["MessageType"] == "StartTls" {
				if message.Body["YesNo"] == true {
					d.logger.Warn("the device asks for TLS on the RSD connection, which is not supported: ", fmt.Sprint(message.Body))
					continue
				}
				err = rsd.DeclineTLS(d.rsdConn)
				if err != nil {
					d.fail(err)
					return
				}
				continue
			}
			d.logger.Debug("RSD message, flags ", message.Flags, ": ", fmt.Sprint(message.Body))
		}
	}()
	select {
	case <-d.tunnel.Done():
		d.fail(E.Cause(d.tunnel.Err(), "tunnel closed"))
	case <-d.done:
	}
}

func (d *Device) fail(err error) {
	d.closeOnce.Do(func() {
		d.logger.Debug("device connection closed: ", err)
		d.err = err
		close(d.done)
		if d.rsdConn != nil {
			d.rsdConn.Close()
		}
		d.session.Close()
		d.tunnel.Close()
	})
}

func (d *Device) TransportAddr() (local netip.AddrPort, remote netip.AddrPort) {
	return M.AddrPortFromNet(d.tunnel.LocalAddr()), M.AddrPortFromNet(d.tunnel.RemoteAddr())
}

func (d *Device) Info() DeviceInfo {
	return d.info
}

func (d *Device) HasService(name string) bool {
	_, found := d.services[name]
	return found
}

func (d *Device) DialService(ctx context.Context, name string) (net.Conn, error) {
	port, found := d.services[name]
	if !found {
		return nil, E.New("coredevice: the device does not offer ", name)
	}
	conn, err := d.tunnel.DialTCP(ctx, port)
	if err != nil {
		return nil, E.Cause(err, "connect to ", name)
	}
	return conn, nil
}

func (d *Device) DialXPC(ctx context.Context, name string) (*xpc.Conn, error) {
	conn, err := d.DialService(ctx, name)
	if err != nil {
		return nil, err
	}
	xpcConn, err := xpc.NewConn(ctx, conn, d.logger)
	if err != nil {
		return nil, E.Cause(err, "connect to ", name)
	}
	return xpcConn, nil
}

func (d *Device) DialShim(ctx context.Context, name string) (*rsd.PlistConn, error) {
	conn, err := d.dialShim(ctx, name)
	if err != nil {
		return nil, err
	}
	return rsd.NewPlistConn(conn), nil
}

// pymobiledevice3 reaches a lockdown service in a tunnel through NAME.shim.remote
// (pymobiledevice3 9537c0a, pymobiledevice3/services/installation_proxy.py:78,
// pymobiledevice3/services/afc.py:336).
func (d *Device) DialLockdownService(ctx context.Context, name string) (net.Conn, error) {
	return d.dialShim(ctx, name+".shim.remote")
}

func (d *Device) dialShim(ctx context.Context, name string) (net.Conn, error) {
	conn, err := d.DialService(ctx, name)
	if err != nil {
		return nil, err
	}
	err = rsd.NewPlistConn(conn).Checkin(ctx, checkinLabel)
	if err != nil {
		conn.Close()
		return nil, E.Cause(err, "connect to ", name)
	}
	return conn, nil
}

func (d *Device) Close() error {
	d.fail(net.ErrClosed)
	return nil
}

func (d *Device) Done() <-chan struct{} {
	return d.done
}

func (d *Device) Closed() bool {
	select {
	case <-d.done:
		return true
	case <-d.tunnel.Done():
		return true
	default:
		return false
	}
}

func (d *Device) Err() error {
	select {
	case <-d.done:
		return d.err
	default:
		return nil
	}
}
