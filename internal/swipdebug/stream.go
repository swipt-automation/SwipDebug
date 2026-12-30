package swipdebug

import (
	"context"
	"crypto/rand"
	"net"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/libcoredevice"

	"github.com/google/uuid"
)

type stream struct {
	bundleID    string
	attachedCtx context.Context
	result      connectResult
	relay       func(ctx context.Context, client net.Conn, serviceUsed func(name string)) error
	close       func()
	claimed     chan struct{}
}

func (s *Server) connect(ctx context.Context, peer *session, conn *clientConn, req request) error {
	opened, err := s.open(ctx, peer.bundleID, req)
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
	opened.result.Ticket = ticket
	err = conn.succeed(opened.result)
	if err != nil {
		return err
	}
	select {
	case <-opened.claimed:
		return conn.succeed(struct{}{})
	case <-opened.attachedCtx.Done():
		return context.Cause(opened.attachedCtx)
	case <-time.After(requestTimeout):
		return E.New(peer.bundleID, " did not claim its connection")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) open(ctx context.Context, bundleID string, req request) (*stream, error) {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	services, attachedCtx, release, err := s.options.Connection.OpenDevice(ctx)
	if err != nil {
		return nil, err
	}
	opened := &stream{bundleID: bundleID, attachedCtx: attachedCtx, claimed: make(chan struct{}), close: release}
	switch req.Method {
	case "device":
		opened.attachedCtx = services.Context()
		opened.relay = services.Serve
	case "connect":
		conn, err := services.Device.DialService(ctx, req.Service)
		if err != nil {
			release()
			return nil, err
		}
		opened.relay = func(ctx context.Context, client net.Conn, used func(string)) error {
			used(req.Service)
			return coredevice.RelayService(ctx, client, conn)
		}
		opened.close = func() { conn.Close(); release() }
	}
	return opened, nil
}

func (s *Server) serveStream(ctx context.Context, cancel context.CancelFunc, conn net.Conn, ticket string) error {
	s.access.Lock()
	claimed := s.streams[ticket]
	if claimed == nil || !s.grants[claimed.bundleID] {
		s.access.Unlock()
		return E.New("unknown ticket")
	}
	delete(s.streams, ticket)
	peer := &session{bundleID: claimed.bundleID, granted: true, cancel: cancel}
	s.sessions[peer] = struct{}{}
	s.access.Unlock()
	close(claimed.claimed)
	defer claimed.close()
	relayCtx, stopRelay := context.WithCancelCause(ctx)
	defer stopRelay(nil)
	stopAttach := context.AfterFunc(claimed.attachedCtx, func() { stopRelay(context.Cause(claimed.attachedCtx)) })
	defer stopAttach()
	s.logger.Info("connected ", peer.bundleID)
	id := uuid.NewString()
	err := claimed.relay(relayCtx, conn, func(name string) { s.options.ServiceUsed(id, peer.bundleID, name) })
	s.logger.Info("disconnected ", peer.bundleID)
	s.access.Lock()
	delete(s.sessions, peer)
	s.access.Unlock()
	return err
}
