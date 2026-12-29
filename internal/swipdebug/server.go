package swipdebug

import (
	"context"
	"io"
	"net"
	"sync"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	"github.com/swipt-automation/SwipDebug/internal/device"
	"github.com/swipt-automation/libcoredevice/tlspsk"
)

const ServiceType = "_swipdebug._tcp"

var UnavailableTXTRecord = []byte("\x0bavailable=0")

const (
	keyLength         = 32
	challengeLifetime = 30 * time.Second
	requestTimeout    = 10 * time.Second
	deviceTimeout     = 25 * time.Second
)

type ScenePhase int32

const (
	SceneBackground ScenePhase = iota
	SceneInactive
	SceneActive
)

type App struct {
	BundleID string
	Name     string
	Icon     []byte
}

type Options struct {
	Connection   *device.Connection
	AppBundleID  string
	HasTXM       bool
	Grants       []Grant
	Ask          func(ctx context.Context, app App, purpose string) (bool, error)
	ShowBackdrop func(ctx context.Context, image []byte) error
	SaveGrant    func(app App, grant Grant) error
	ServiceUsed  func(id string, bundleID string, name string)
	ListenFailed func(err error)
	Logger       logger.ContextLogger
}

type Server struct {
	options Options
	logger  logger.ContextLogger
	ctx     context.Context
	cancel  context.CancelFunc

	asking chan struct{}

	access            sync.Mutex
	listener          net.Listener
	challenges        map[string]*challenge
	streams           map[string]*stream
	grants            map[string]bool
	sessionKeys       map[string]sessionKey
	sessions          map[*session]struct{}
	scenePhase        ScenePhase
	scenePhaseChanged chan struct{}
}

func New(options Options) *Server {
	s := &Server{
		options:           options,
		logger:            options.Logger,
		asking:            make(chan struct{}, 1),
		challenges:        make(map[string]*challenge),
		streams:           make(map[string]*stream),
		grants:            make(map[string]bool, len(options.Grants)),
		sessionKeys:       make(map[string]sessionKey),
		sessions:          make(map[*session]struct{}),
		scenePhaseChanged: make(chan struct{}),
	}
	for _, grant := range options.Grants {
		s.grants[grant.BundleID] = grant.Allowed
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	return s
}

func (s *Server) Listen() (port uint16, err error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	s.access.Lock()
	previous := s.listener
	s.listener = listener
	s.access.Unlock()
	if previous != nil {
		previous.Close()
	}
	go s.accept(listener)
	return uint16(listener.Addr().(*net.TCPAddr).Port), nil
}

func (s *Server) Close() {
	s.cancel()
	s.access.Lock()
	listener := s.listener
	s.listener = nil
	s.access.Unlock()
	if listener != nil {
		listener.Close()
	}
}

func (s *Server) accept(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err == nil {
			go s.serve(conn)
			continue
		}
		listener.Close()
		s.access.Lock()
		failed := s.listener == listener
		if failed {
			s.listener = nil
		}
		s.access.Unlock()
		if failed {
			s.options.ListenFailed(err)
		}
		return
	}
}

func (s *Server) serve(raw net.Conn) {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	defer context.AfterFunc(ctx, func() { raw.Close() })()
	defer raw.Close()
	_ = raw.SetReadDeadline(time.Now().Add(requestTimeout))
	var first [1]byte
	if _, err := io.ReadFull(raw, first[:]); err != nil {
		return
	}
	peek := &peekConn{Conn: raw, first: first[0], unread: true}
	var err error
	if first[0] == tlspsk.RecordHandshake {
		err = s.serveSession(ctx, cancel, peek)
	} else {
		err = s.servePlain(ctx, cancel, newClientConn(peek))
	}
	if err != nil && !E.IsClosedOrCanceled(err) {
		s.logger.Debug(E.Cause(err, "serve ", raw.RemoteAddr()))
	}
}

func (s *Server) servePlain(ctx context.Context, cancel context.CancelFunc, conn *clientConn) error {
	request, err := conn.readRequest()
	if err != nil {
		return err
	}
	switch request.Method {
	case "status":
		return conn.succeed(statusResult{Reason: s.options.Connection.UnavailableReason()})
	case "challenge":
		result, err := s.challenge(ctx, request.BundleID)
		if err != nil {
			s.logger.Info(E.Cause(err, "challenge ", request.BundleID))
			return conn.refuse(err)
		}
		return conn.succeed(result)
	case "claim":
		_ = conn.SetReadDeadline(time.Time{})
		return s.serveStream(ctx, cancel, conn.unwrap(), request.Ticket)
	}
	return conn.refuse(E.New("unexpected method ", request.Method))
}
