package swipdebug

import (
	"context"
	"slices"
	"time"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/debugserver"
	"github.com/swipt-automation/libcoredevice/tlspsk"

	"github.com/google/uuid"
)

type session struct {
	bundleID  string
	granted   bool
	streaming bool
	cancel    context.CancelFunc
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
	switch {
	case request.Method == "authorize" && !peer.granted:
		return s.authorize(ctx, peer, conn, request.Purpose)
	case request.Method == "verify" && peer.granted:
		s.returnToOpener(peer.bundleID)
		return conn.succeed(struct{}{})
	case request.Method == "connect" && peer.granted:
		return s.connect(ctx, peer, conn, request.Service)
	case request.Method == "enableJIT" && peer.granted:
		return s.enableJIT(ctx, peer, conn, request.Process, request.Memory)
	}
	return conn.refuse(E.New("unexpected method ", request.Method))
}

func (s *Server) enableJIT(ctx context.Context, peer *session, conn *clientConn, pid uint64, memory [][2]uint64) error {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	err := s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		id := uuid.NewString()
		s.options.Connected(id, peer.bundleID)
		defer s.options.Disconnected(id)
		s.options.ServiceUsed(id, debugserver.Service)
		return debugserver.EnableJIT(ctx, device, pid, common.Map(memory, func(it [2]uint64) debugserver.MemoryRange {
			return debugserver.MemoryRange{Start: it[0], End: it[1]}
		}))
	})
	s.returnToOpener(peer.bundleID)
	if err != nil {
		s.logger.Info(E.Cause(err, "enable JIT for ", peer.bundleID))
		return conn.refuse(err)
	}
	return conn.succeed(struct{}{})
}

func (s *Server) identify(peer *session, identity string) []byte {
	s.access.Lock()
	defer s.access.Unlock()
	index := slices.IndexFunc(s.grants, func(it Grant) bool { return it.Allowed && len(it.Key) > 0 && it.Identity == identity })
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

func (s *Server) authorize(ctx context.Context, peer *session, conn *clientConn, purpose string) error {
	ctx, withdraw := context.WithCancel(ctx)
	defer withdraw()
	go func() {
		_, _ = conn.reader.Peek(1)
		withdraw()
	}()
	app, err := s.ask(ctx, peer.bundleID, purpose)
	if err != nil {
		s.logger.Info(E.Cause(err, "authorize ", peer.bundleID))
		return conn.refuse(err)
	}
	granted, err := s.grant(app)
	if err != nil {
		s.logger.Error(err)
		return conn.refuse(err)
	}
	s.logger.Info("authorized ", peer.bundleID)
	return conn.succeed(granted)
}
