package coredevice

import (
	"context"
	"net"
	"time"

	"github.com/sagernet/sing/common/bufio"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/tunnel"

	"github.com/google/uuid"
)

// The device leaves a TLS record of more than about 8 KB of data unprocessed
// until a smaller record arrives (iOS 27.3 24C5037i, CoreDeviceProxy over
// USB).
const maxRecord = 8192

type Transport struct {
	net.Conn
	session  controlSession
	mtu      int
	identity uuid.UUID
	logger   logger.ContextLogger
}

func Connect(ctx context.Context, transport *Transport) (*Device, error) {
	tun, err := tunnel.Open(ctx, transport, transport.mtu, transport.logger)
	if err != nil {
		return nil, err
	}
	return newDevice(ctx, tun, transport.session, transport.identity, transport.logger)
}

func (t *Transport) Write(data []byte) (int, error) {
	var written int
	for written < len(data) {
		n, err := t.Conn.Write(data[written:min(len(data), written+maxRecord)])
		written += n
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

func (t *Transport) Close() error {
	return E.Errors(t.Conn.Close(), t.session.Close())
}

func (t *Transport) Relay(ctx context.Context, conn net.Conn, serviceUsed func(name string)) error {
	stop := context.AfterFunc(ctx, func() {
		t.Close()
		conn.Close()
	})
	defer stop()
	defer t.Close()
	go func() {
		_ = t.session.Wait()
		t.Close()
	}()
	return bufio.CopyConn(ctx, &relayedConn{conn, tunnel.NewObserver(serviceUsed, t.logger)}, t)
}

// os_trace_relay writes to all of its clients from one serial queue, so a
// client that stops reading holds up the others.
const stallTimeout = 5 * time.Second

type relayedConn struct {
	net.Conn
	observer *tunnel.Observer
}

func (c *relayedConn) Read(data []byte) (int, error) {
	n, err := c.Conn.Read(data)
	c.observer.Sent(data[:n])
	return n, err
}

func (c *relayedConn) Write(data []byte) (int, error) {
	c.observer.Received(data)
	err := c.SetWriteDeadline(time.Now().Add(stallTimeout))
	if err != nil {
		return 0, err
	}
	return c.Conn.Write(data)
}
