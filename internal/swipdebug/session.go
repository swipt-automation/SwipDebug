package swipdebug

import (
	"context"
	"crypto/rand"
	"net"
	"time"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
	N "github.com/sagernet/sing/common/network"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/apps"
	"github.com/swipt-automation/libcoredevice/debugserver"
	"github.com/swipt-automation/libcoredevice/tlspsk"

	"github.com/google/uuid"
)

type session struct {
	bundleID string
	granted  bool
	cancel   context.CancelFunc
}

func (s *Server) serveSession(ctx context.Context, cancel context.CancelFunc, raw net.Conn) error {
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
	case !peer.granted && (request.Method == "session" || request.Method == "authorize"):
		if request.Method == "authorize" {
			err = s.authorize(ctx, peer, conn, request.Purpose)
			if err != nil {
				s.logger.Info(E.Cause(err, "authorize ", peer.bundleID))
				return conn.refuse(err)
			}
		}
		key, err := s.openSession(peer.bundleID)
		if err != nil {
			return conn.refuse(err)
		}
		return conn.succeed(key)
	case peer.granted && (request.Method == "device" || request.Method == "connect"):
		return s.connect(ctx, peer, conn, request)
	case peer.granted && request.Method == "bindUDP":
		return s.bindUDP(ctx, peer, conn, request.Port)
	case peer.granted && (request.Method == "enableJIT" || request.Method == "enableJITScript") && request.Process == 0:
		return conn.refuse(E.New("process must not be zero"))
	case peer.granted && (request.Method == "enableJITScript" || request.Method == "relaunchWithJIT"):
		return s.startJIT(ctx, peer, conn, request)
	case peer.granted && (request.Method == "processes" || request.Method == "enableJIT"):
		return s.perform(ctx, peer, conn, request)
	}
	return conn.refuse(E.New("unexpected method ", request.Method))
}

func (s *Server) perform(ctx context.Context, peer *session, conn *clientConn, req request) error {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	var result any = struct{}{}
	err := s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		id := uuid.NewString()
		if req.Method == "processes" {
			s.options.ServiceUsed(id, peer.bundleID, apps.Service)
			var err error
			result, err = apps.Processes(ctx, device)
			return err
		}
		s.options.ServiceUsed(id, peer.bundleID, debugserver.Service)
		return debugserver.EnableJIT(ctx, device, req.Process, common.Map(req.Memory, func(it [2]uint64) debugserver.MemoryRange {
			return debugserver.MemoryRange{Start: it[0], End: it[1]}
		}))
	})
	if err != nil {
		if req.Method == "enableJIT" {
			s.logger.Info(E.Cause(err, "enable JIT for ", peer.bundleID))
		}
		return conn.refuse(err)
	}
	return conn.succeed(result)
}

func (s *Server) bindUDP(ctx context.Context, peer *session, conn *clientConn, port uint16) error {
	openCtx, cancelOpen := context.WithTimeout(ctx, deviceTimeout)
	services, attachedCtx, release, err := s.options.Connection.OpenDevice(openCtx)
	if err != nil {
		cancelOpen()
		s.logger.Info(E.Cause(err, "bindUDP ", peer.bundleID))
		return conn.refuse(err)
	}
	defer release()
	udp, err := services.Device.ListenUDP(openCtx, port, N.ReadWaitOptions{})
	cancelOpen()
	if err != nil {
		s.logger.Info(E.Cause(err, "bindUDP ", peer.bundleID))
		return conn.refuse(err)
	}
	defer udp.Close()
	err = conn.succeed(connectResult{
		Address:       services.Device.LocalAddress().String(),
		Port:          udp.Port(),
		DeviceAddress: services.Device.Address().String(),
	})
	if err != nil {
		return err
	}
	relayCtx, stopRelay := context.WithCancelCause(ctx)
	defer stopRelay(nil)
	stopAttach := context.AfterFunc(attachedCtx, func() { stopRelay(context.Cause(attachedCtx)) })
	defer stopAttach()
	s.logger.Info("connected ", peer.bundleID)
	s.options.ServiceUsed(uuid.NewString(), peer.bundleID, "udp.bind")
	err = udp.Relay(relayCtx, conn.unwrap())
	s.logger.Info("disconnected ", peer.bundleID)
	return err
}

func (s *Server) identify(peer *session, identity string) []byte {
	s.access.Lock()
	defer s.access.Unlock()
	for bundleID, key := range s.sessionKeys {
		if key.Identity == identity {
			peer.bundleID, peer.granted = bundleID, true
			s.sessions[peer] = struct{}{}
			return key.Key
		}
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
	return s.ask(ctx, peer.bundleID, purpose)
}

func (s *Server) openSession(bundleID string) (sessionKey, error) {
	s.access.Lock()
	defer s.access.Unlock()
	allowed, answered := s.grants[bundleID]
	if !answered {
		return sessionKey{}, &requestError{codeNotDetermined, E.New("no answer for ", bundleID)}
	}
	if !allowed {
		return sessionKey{}, &requestError{codeDenied, E.New("access is off for ", bundleID)}
	}
	key := sessionKey{Identity: uuid.NewString(), Key: make([]byte, keyLength)}
	rand.Read(key.Key)
	s.sessionKeys[bundleID] = key
	return key, nil
}
