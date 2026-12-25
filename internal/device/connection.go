package device

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/swipt-automation/SwipDebug/internal/netwatch"
	"github.com/swipt-automation/libcoredevice"
)

// The Developer Disk Image registers this RemoteService for /System/Developer/usr/libexec/dtremotedisplayd
// (DDI 27B5028f, Library/LaunchDaemons/com.apple.coredevice.dtremotedisplayd.plist).
const displayService = "com.apple.coredevice.displayservice"

var (
	errNotPaired = E.New("the device is not paired")
	errRerouted  = E.New("a new connection to the device would take a different route; reconnecting")
	errRetarget  = E.New("the pairing changed; reconnecting")
)

var retryDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second}

const (
	stableConnection = 30 * time.Second
	idleTimeout      = 30 * time.Second
	failureRetry     = 10 * time.Second
	connectPatience  = 10 * time.Second
)

type State int

const (
	StateStopped State = iota
	StateConnecting
	StatePreparing
	StateConnected
	StateFailed
)

func (s State) String() string {
	switch s {
	case StateStopped:
		return "stopped"
	case StateConnecting:
		return "connecting"
	case StatePreparing:
		return "preparing"
	case StateConnected:
		return "connected"
	case StateFailed:
		return "failed"
	}
	return "State(" + strconv.Itoa(int(s)) + ")"
}

type Status struct {
	State State
	Route Route
	Err   error
}

type Options struct {
	DiskImageDirectory string
	StatusChanged      func(status Status)
	Logger             logger.ContextLogger
}

type Connection struct {
	options    Options
	logger     logger.ContextLogger
	images     diskImages
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
	retry      chan struct{}
	demand     chan struct{}
	routeCheck chan struct{}

	access            sync.Mutex
	record            *PairingRecord
	remotePairingPort uint16
	unavailable       error
	holds             int
	clients           int
	idle              *time.Timer
	endSession        context.CancelFunc
	endAttempt        context.CancelCauseFunc
	failure           error
	failedAt          time.Time
	attemptErr        error
	failedAttempts    uint64
	attached          *attachment
	changed           chan struct{}
}

type attachment struct {
	ctx    context.Context
	device *coredevice.Device
	path   path
}

func New(options Options) *Connection {
	s := &Connection{
		options:           options,
		logger:            options.Logger,
		done:              make(chan struct{}),
		retry:             make(chan struct{}, 1),
		demand:            make(chan struct{}, 1),
		routeCheck:        make(chan struct{}, 1),
		remotePairingPort: defaultRemotePairingPort,
		changed:           make(chan struct{}),
	}
	s.images = diskImages{directory: options.DiskImageDirectory, inUse: s.hasClients, logger: options.Logger}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	go s.run()
	return s
}

func (s *Connection) Close() {
	s.cancel()
	<-s.done
}

func (s *Connection) SetPairingRecord(record *PairingRecord) {
	s.access.Lock()
	defer s.access.Unlock()
	s.record = record
	if record == nil && s.endSession != nil {
		s.endSession()
	}
	s.retargetLocked()
}

func (s *Connection) SetRemotePairingPort(port uint16) {
	if port == 0 {
		port = defaultRemotePairingPort
	}
	s.access.Lock()
	defer s.access.Unlock()
	if s.remotePairingPort == port {
		return
	}
	s.remotePairingPort = port
	if s.record != nil && s.record.Remote != nil {
		s.retargetLocked()
	}
}

func (s *Connection) retargetLocked() {
	s.failure = nil
	s.attemptErr = nil
	if s.endAttempt != nil {
		s.endAttempt(errRetarget)
	}
	s.notifyLocked()
	signal(s.retry)
	signal(s.demand)
}

func (s *Connection) SetUnavailable(err error) {
	s.access.Lock()
	s.unavailable = err
	s.notifyLocked()
	s.access.Unlock()
	signal(s.demand)
}

func (s *Connection) CheckRoute() {
	signal(s.routeCheck)
}

func signal(channel chan struct{}) {
	select {
	case channel <- struct{}{}:
	default:
	}
}

func (s *Connection) Use(ctx context.Context, use func(ctx context.Context, device *coredevice.Device) error) error {
	return s.use(ctx, func(ctx context.Context, attached *attachment) error { return use(ctx, attached.device) })
}

func (s *Connection) OpenTunnel(ctx context.Context) (transport *coredevice.Transport, release func(), err error) {
	err = s.addClient(ctx, func(ctx context.Context, attached *attachment) (err error) {
		transport, err = attached.path.dial(ctx)
		return
	})
	return transport, s.removeClient, err
}

func (s *Connection) OpenService(ctx context.Context, name string) (conn net.Conn, release func(), err error) {
	hold := s.Hold()
	err = s.addClient(ctx, func(ctx context.Context, attached *attachment) (err error) {
		conn, err = attached.device.DialService(ctx, name)
		return
	})
	if err != nil {
		hold()
		return nil, nil, err
	}
	return conn, func() {
		s.removeClient()
		hold()
	}, nil
}

func (s *Connection) addClient(ctx context.Context, open func(ctx context.Context, attached *attachment) error) error {
	return s.use(ctx, func(ctx context.Context, attached *attachment) error {
		s.access.Lock()
		current := s.attached == attached
		if current {
			s.clients++
		}
		s.access.Unlock()
		if !current {
			return context.Cause(attached.ctx)
		}
		err := open(ctx, attached)
		if err != nil {
			s.removeClient()
		}
		return err
	})
}

func (s *Connection) removeClient() {
	s.access.Lock()
	s.clients--
	s.access.Unlock()
}

func (s *Connection) hasClients() bool {
	s.access.Lock()
	defer s.access.Unlock()
	return s.clients > 0
}

func (s *Connection) use(ctx context.Context, use func(ctx context.Context, attached *attachment) error) error {
	defer s.Hold()()
	attached, err := s.wait(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop := context.AfterFunc(attached.ctx, func() { cancel(context.Cause(attached.ctx)) })
	defer stop()
	err = use(ctx, attached)
	if err != nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func (s *Connection) Hold() (release func()) {
	s.access.Lock()
	defer s.access.Unlock()
	s.holds++
	if s.failure != nil && time.Since(s.failedAt) >= failureRetry {
		s.failure = nil
	}
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	if s.attemptErr != nil {
		signal(s.retry)
	}
	signal(s.demand)
	return s.release
}

func (s *Connection) release() {
	s.access.Lock()
	defer s.access.Unlock()
	s.holds--
	if s.holds > 0 {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(idleTimeout, func() {
		s.access.Lock()
		defer s.access.Unlock()
		if s.idle != timer {
			return
		}
		s.idle = nil
		if s.endSession != nil {
			s.logger.Debug("nothing uses the device connection; disconnecting")
			s.endSession()
		}
	})
	s.idle = timer
}

func (s *Connection) wait(ctx context.Context) (*attachment, error) {
	s.access.Lock()
	attempts := s.failedAttempts
	s.access.Unlock()
	patience := time.NewTimer(connectPatience)
	defer patience.Stop()
	patient := true
	for {
		s.access.Lock()
		attached, changed, attemptErr := s.attached, s.changed, s.attemptErr
		err := s.unusableLocked()
		if err == nil && !patient && s.failedAttempts != attempts {
			err = attemptErr
		}
		s.access.Unlock()
		if attached != nil && !attached.device.Closed() {
			return attached, nil
		}
		if err != nil {
			return nil, err
		}
		select {
		case <-changed:
		case <-patience.C:
			patient = false
		case <-ctx.Done():
			return nil, E.Errors(E.Cause(ctx.Err(), "wait for the device"), attemptErr)
		case <-s.ctx.Done():
			return nil, E.New("the device connection is closed")
		}
	}
}

func (s *Connection) unusableLocked() error {
	switch {
	case s.unavailable != nil:
		return s.unavailable
	case s.record == nil:
		return errNotPaired
	}
	return s.failure
}

func (s *Connection) notifyLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Connection) setStatus(state State, route Route, err error) {
	if err != nil {
		s.logger.Info("state: ", state, ", ", ProblemOf(err), ": ", err)
	} else {
		s.logger.Debug("state: ", state)
	}
	s.options.StatusChanged(Status{state, route, err})
}

func (s *Connection) run() {
	defer close(s.done)
	for {
		s.access.Lock()
		var session context.Context
		if s.holds > 0 && s.unusableLocked() == nil {
			session, s.endSession = context.WithCancel(s.ctx)
		}
		s.access.Unlock()
		if session == nil {
			select {
			case <-s.ctx.Done():
				return
			case <-s.demand:
			}
			continue
		}
		s.serveSession(session)
		s.access.Lock()
		s.endSession()
		s.endSession = nil
		s.access.Unlock()
		if s.ctx.Err() != nil {
			return
		}
	}
}

func (s *Connection) serveSession(session context.Context) {
	var lastErr error
	failures := 0
	for session.Err() == nil {
		select {
		case <-s.retry:
		default:
		}
		s.setStatus(StateConnecting, Route{}, lastErr)
		connected, err := s.serveAttempt(session)
		if session.Err() != nil {
			break
		}
		if E.IsMulti(err, errRemounted, errRerouted, errRetarget) {
			s.logger.Debug(err)
			lastErr = nil
			failures = 0
			continue
		}
		if ProblemOf(err).stopsConnecting() {
			s.access.Lock()
			s.failure = err
			s.failedAt = time.Now()
			s.notifyLocked()
			s.access.Unlock()
			s.setStatus(StateFailed, Route{}, err)
			return
		}
		lastErr = err
		s.access.Lock()
		s.attemptErr = err
		s.failedAttempts++
		s.notifyLocked()
		s.access.Unlock()
		s.setStatus(StateConnecting, Route{}, err)
		if connected >= stableConnection {
			failures = 0
		}
		select {
		case <-session.Done():
		case <-s.retry:
		case <-time.After(retryDelays[min(failures, len(retryDelays)-1)]):
		}
		failures++
	}
	if s.ctx.Err() == nil {
		s.setStatus(StateStopped, Route{}, nil)
	}
}

func (s *Connection) serveAttempt(session context.Context) (connected time.Duration, err error) {
	ctx, cancel := context.WithCancelCause(session)
	defer cancel(nil)
	s.access.Lock()
	s.endAttempt = cancel
	s.access.Unlock()
	defer func() {
		s.access.Lock()
		s.endAttempt = nil
		s.access.Unlock()
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
	}()
	device, through, err := s.connect(ctx)
	if err != nil {
		return 0, err
	}
	defer device.Close()
	start := time.Now()
	err = s.serveDevice(ctx, device, through)
	select {
	case <-device.Done():
		err = &Error{Problem: ProblemNoTunnel, Err: E.Cause(device.Err(), "device connection lost")}
	default:
	}
	return time.Since(start), err
}

func (s *Connection) serveDevice(ctx context.Context, device *coredevice.Device, through path) error {
	info := device.Info()
	s.logger.Info("device connected: ", info.ProductType, ", ", info.OSVersion, " (", info.BuildVersion, ")")
	s.setStatus(StatePreparing, through.Route, nil)
	err := s.images.prepare(ctx, device)
	if err != nil {
		return err
	}
	if !device.HasService(displayService) {
		return newError(ProblemUnsupported, "the device does not offer ", displayService, " although its disk image is mounted")
	}
	attachedCtx, detach := context.WithCancelCause(ctx)
	s.access.Lock()
	s.attached = &attachment{attachedCtx, device, through}
	s.attemptErr = nil
	s.notifyLocked()
	s.access.Unlock()
	s.setStatus(StateConnected, through.Route, nil)
	err = s.watch(ctx, device, through)
	s.access.Lock()
	s.attached = nil
	detach(err)
	s.access.Unlock()
	return err
}

func (s *Connection) watch(ctx context.Context, device *coredevice.Device, through path) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	local, remote := device.TransportAddr()
	changes, err := netwatch.Watch(ctx)
	if err != nil {
		s.logger.Warn(E.Cause(err, "watch the routes"))
	}
	for {
		if s.routeChanged(local, remote) {
			return errRerouted
		}
		select {
		case <-device.Done():
			return E.Cause(device.Err(), "device connection lost")
		case <-ctx.Done():
			return context.Cause(ctx)
		case _, open := <-changes:
			if !open {
				changes = nil
			}
		case <-s.routeCheck:
			err = through.reachable(ctx)
			if err != nil {
				s.logger.Debug(E.Cause(err, "device route lost"))
				return errRerouted
			}
		}
	}
}

func (s *Connection) routeChanged(local, remote netip.AddrPort) bool {
	conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(remote))
	if err != nil {
		return false
	}
	current := M.AddrPortFromNet(conn.LocalAddr()).Addr().Unmap()
	_ = conn.Close()
	if current == local.Addr().Unmap() {
		return false
	}
	s.logger.Debug("device route changed from ", local.Addr(), " to ", current)
	return true
}
