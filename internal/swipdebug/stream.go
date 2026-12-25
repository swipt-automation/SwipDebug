package swipdebug

import (
	"context"
	"crypto/rand"
	"net"
	"slices"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/libcoredevice"

	"github.com/google/uuid"
)

type stream struct {
	bundleID string
	relay    func(ctx context.Context, client net.Conn, serviceUsed func(name string)) error
	close    func()
	claimed  chan struct{}
}

func (s *Server) connect(ctx context.Context, peer *session, conn *clientConn, service string) error {
	opened, err := s.open(ctx, peer.bundleID, service)
	if err != nil {
		s.logger.Info(E.Cause(err, "connect ", peer.bundleID))
		return conn.refuse(err)
	}
	ticket := rand.Text()
	s.access.Lock()
	s.streams[ticket] = opened
	s.access.Unlock()
	defer func() {
		s.access.Lock()
		unclaimed := s.streams[ticket] != nil
		delete(s.streams, ticket)
		s.access.Unlock()
		if unclaimed {
			opened.close()
		}
	}()
	err = conn.succeed(connectResult{Ticket: ticket})
	if err != nil {
		return err
	}
	select {
	case <-opened.claimed:
		return conn.succeed(struct{}{})
	case <-time.After(requestTimeout):
		return E.New(peer.bundleID, " did not claim its connection")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) open(ctx context.Context, bundleID, service string) (*stream, error) {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	opened := &stream{bundleID: bundleID, claimed: make(chan struct{})}
	if service == "" {
		transport, release, err := s.options.Connection.OpenTunnel(ctx)
		if err != nil {
			return nil, err
		}
		opened.relay = transport.Relay
		opened.close = func() {
			transport.Close()
			release()
		}
		return opened, nil
	}
	conn, release, err := s.options.Connection.OpenService(ctx, service)
	if err != nil {
		return nil, err
	}
	opened.relay = func(ctx context.Context, client net.Conn, serviceUsed func(name string)) error {
		serviceUsed(service)
		return coredevice.RelayService(ctx, client, conn)
	}
	opened.close = func() {
		conn.Close()
		release()
	}
	return opened, nil
}

func (s *Server) serveStream(ctx context.Context, cancel context.CancelFunc, conn net.Conn, ticket string) error {
	s.access.Lock()
	claimed := s.streams[ticket]
	if claimed == nil || !slices.ContainsFunc(s.grants, func(it Grant) bool { return it.BundleID == claimed.bundleID }) {
		s.access.Unlock()
		return E.New("unknown ticket")
	}
	delete(s.streams, ticket)
	peer := &session{bundleID: claimed.bundleID, granted: true, streaming: true, cancel: cancel}
	s.sessions[peer] = struct{}{}
	s.access.Unlock()
	close(claimed.claimed)
	defer claimed.close()
	s.logger.Info("connected ", peer.bundleID)
	id := uuid.NewString()
	s.options.Connected(id, peer.bundleID)
	s.returnToOpener(peer.bundleID)
	err := claimed.relay(ctx, conn, func(name string) { s.options.ServiceUsed(id, name) })
	s.logger.Info("disconnected ", peer.bundleID)
	s.access.Lock()
	delete(s.sessions, peer)
	s.access.Unlock()
	s.options.Disconnected(id)
	return err
}
