package swipdebug

import (
	"context"
	"slices"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/tlspsk"

	"github.com/google/uuid"
)

type session struct {
	bundleID string
	granted  bool
	relaying bool
	cancel   context.CancelFunc
}

func (s *Server) serveSession(ctx context.Context, cancel context.CancelFunc, raw *clientConn) error {
	peer := &session{cancel: cancel}
	defer func() {
		s.access.Lock()
		delete(s.sessions, peer)
		s.access.Unlock()
	}()
	handshakeCtx, handshakeDone := context.WithTimeout(ctx, requestTimeout)
	secure, err := tlspsk.Server(handshakeCtx, raw, func(identity string) []byte { return s.identify(peer, identity) })
	handshakeDone()
	if err != nil {
		return err
	}
	conn := newClientConn(secure)
	defer conn.Close()
	request, err := conn.readRequest()
	if err != nil {
		return err
	}
	_ = raw.SetReadDeadline(time.Time{})
	if request.Method == "authorize" && !peer.granted {
		granted, received, err := s.authorize(ctx, peer, conn, request.Purpose)
		if err != nil {
			s.logger.Info(E.Cause(err, "authorize ", peer.bundleID))
			return conn.refuse(err)
		}
		s.logger.Info("authorized ", peer.bundleID)
		err = conn.succeed(granted)
		if err != nil {
			return err
		}
		<-received
		request, err = conn.readRequest()
		if err != nil {
			return err
		}
	}
	if request.Method != "connect" {
		return conn.refuse(E.New("unexpected method ", request.Method))
	}
	if !peer.granted {
		return conn.refuse(&requestError{codeDenied, E.New(peer.bundleID, " is not authorized")})
	}
	return s.relay(ctx, peer, conn)
}

func (s *Server) identify(peer *session, identity string) []byte {
	s.access.Lock()
	defer s.access.Unlock()
	index := slices.IndexFunc(s.grants, func(it Grant) bool { return it.Identity == identity })
	if index >= 0 {
		peer.bundleID, peer.granted = s.grants[index].BundleID, true
		s.sessions[peer] = struct{}{}
		return s.grants[index].Key
	}
	taken := s.takeChallengeLocked(identity)
	if taken == nil {
		return nil
	}
	go s.removeKey(taken)
	peer.bundleID = taken.bundleID
	s.sessions[peer] = struct{}{}
	return taken.key
}

func (s *Server) authorize(ctx context.Context, peer *session, conn *clientConn, purpose string) (granted *grantResult, received <-chan struct{}, err error) {
	ctx, withdraw := context.WithCancel(ctx)
	defer withdraw()
	arrival := make(chan struct{})
	go func() {
		defer close(arrival)
		_, err := conn.reader.Peek(1)
		if err != nil {
			withdraw()
		}
	}()
	app, err := s.ask(ctx, peer.bundleID, purpose)
	if err != nil {
		return nil, nil, err
	}
	granted, err = s.grant(peer, app)
	if err != nil {
		return nil, nil, E.Cause(err, "save the grant")
	}
	return granted, arrival, nil
}

func (s *Server) relay(ctx context.Context, peer *session, conn *clientConn) error {
	dialCtx, dialed := context.WithTimeout(ctx, deviceTimeout)
	transport, release, err := s.options.Connection.OpenTunnel(dialCtx)
	dialed()
	if err != nil {
		s.logger.Info(E.Cause(err, "connect ", peer.bundleID))
		return conn.refuse(err)
	}
	defer release()
	err = conn.succeed(struct{}{})
	if err != nil {
		transport.Close()
		return err
	}
	s.logger.Info("connected ", peer.bundleID)
	s.access.Lock()
	peer.relaying = true
	opened := s.takeOpenerLocked(peer.bundleID)
	s.access.Unlock()
	id := uuid.NewString()
	s.options.Connected(id, peer.bundleID)
	if opened {
		go s.returnTo(peer.bundleID, true)
	}
	err = transport.Relay(ctx, conn, func(name string) { s.options.ServiceUsed(id, name) })
	s.logger.Info("disconnected ", peer.bundleID)
	s.access.Lock()
	peer.relaying = false
	s.access.Unlock()
	s.options.Disconnected(id)
	return err
}
