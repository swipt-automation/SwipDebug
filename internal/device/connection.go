package device

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	"github.com/swipt-automation/SwipDebug/internal/netwatch"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/display"
	"github.com/swipt-automation/libcoredevice/imagemounter"
)

var (
	errNotPaired       = E.New("the device is not paired")
	errRerouted        = E.New("a new connection to the device would take a different route; reconnecting")
	errRetarget        = E.New("the pairing changed; reconnecting")
	errServicesChanged = E.New("the device reset its service list")
)

var retryDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second}

const (
	stableConnection   = 30 * time.Second
	idleTimeout        = 30 * time.Second
	failureRetry       = 10 * time.Second
	connectPatience    = 10 * time.Second
	routeCheckInterval = 5 * time.Second
	remountGrace       = 15 * time.Second
	prepareTimeout     = 90 * time.Second
)

type state int

const (
	stateStopped state = iota
	stateConnecting
	statePreparing
	stateConnected
	stateFailed
)

func (s state) String() string {
	switch s {
	case stateStopped:
		return "stopped"
	case stateConnecting:
		return "connecting"
	case statePreparing:
		return "preparing"
	case stateConnected:
		return "connected"
	case stateFailed:
		return "failed"
	}
	return "state(" + strconv.Itoa(int(s)) + ")"
}

type Status struct {
	Attached       bool
	Direct         bool
	Problem        Problem
	ProblemMessage string
}

type Options struct {
	DiskImageDirectory string
	HostName           string
	UseRemoted         bool
	StatusChanged      func(status Status)
	SavePairingRecord  func(ctx context.Context, record *PairingRecord) error
	Logger             logger.ContextLogger
}

type Connection struct {
	options    Options
	logger     logger.ContextLogger
	images     *imagemounter.Manager
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
	retry      chan struct{}
	demand     chan struct{}
	routeCheck chan struct{}

	access            sync.Mutex
	record            *PairingRecord
	remotePairingPort uint16
	unavailable       *UnavailableError
	holds             int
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
	ctx      context.Context
	device   *coredevice.Device
	services *Services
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
	s.images = imagemounter.NewManager(imagemounter.ManagerOptions{
		Directory: options.DiskImageDirectory, RequiredService: display.Service,
		Immutable: true, Logger: options.Logger,
	})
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
	if s.options.UseRemoted || s.record == record {
		return
	}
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
	if s.options.UseRemoted || s.remotePairingPort == port {
		return
	}
	s.remotePairingPort = port
	if s.record != nil && s.record.Remote != nil {
		s.retargetLocked()
	}
}

func (s *Connection) ClearFailure() {
	s.access.Lock()
	s.failure = nil
	s.attemptErr = nil
	s.notifyLocked()
	s.access.Unlock()
	signal(s.retry)
	signal(s.demand)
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

func (s *Connection) SetUnavailable(reason string) {
	s.access.Lock()
	var current string
	if s.unavailable != nil {
		current = s.unavailable.Reason
	}
	if current == reason {
		s.access.Unlock()
		return
	}
	if reason == "" {
		s.unavailable = nil
	} else {
		s.unavailable = &UnavailableError{Reason: reason}
		if s.endSession != nil {
			s.endSession()
		}
		if s.endAttempt != nil {
			s.endAttempt(s.unavailable)
		}
	}
	s.notifyLocked()
	s.access.Unlock()
	if reason == "" {
		signal(s.demand)
	}
}

func (s *Connection) UnavailableReason() string {
	s.access.Lock()
	defer s.access.Unlock()
	if s.unavailable == nil {
		return ""
	}
	return s.unavailable.Reason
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

func (s *Connection) OpenDevice(ctx context.Context) (*Services, context.Context, func(), error) {
	release := s.Hold()
	attached, err := s.wait(ctx)
	if err != nil {
		release()
		return nil, nil, nil, err
	}
	return attached.services, attached.ctx, release, nil
}

func (s *Connection) Use(ctx context.Context, use func(ctx context.Context, device *coredevice.Device) error) error {
	defer s.Hold()()
	attached, err := s.wait(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop := context.AfterFunc(attached.ctx, func() { cancel(context.Cause(attached.ctx)) })
	defer stop()
	err = use(ctx, attached.device)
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
		usable := err == nil && attached != nil && !attached.device.Closed()
		s.access.Unlock()
		if usable {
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
	case !s.options.UseRemoted && s.record == nil:
		return errNotPaired
	}
	return s.failure
}

func (s *Connection) notifyLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Connection) setStatus(current state, route Route, err error) {
	if err != nil {
		s.logger.Info("state: ", current, ", ", problemOf(err), ": ", err)
	} else {
		s.logger.Debug("state: ", current)
	}
	var problem Problem
	var message string
	if current == stateFailed && err != nil {
		problem = problemOf(err)
		message = err.Error()
	}
	s.options.StatusChanged(Status{
		Attached:       current == statePreparing || current == stateConnected,
		Direct:         route.Direct,
		Problem:        problem,
		ProblemMessage: message,
	})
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
		s.setStatus(stateConnecting, Route{}, lastErr)
		connected, err := s.serveAttempt(session)
		if session.Err() != nil {
			break
		}
		if errors.Is(err, errServicesChanged) {
			s.logger.Debug(err)
			break
		}
		if E.IsMulti(err, errRerouted, errRetarget) {
			s.logger.Debug(err)
			lastErr = nil
			failures = 0
			continue
		}
		if problemOf(err).stopsConnecting() {
			s.access.Lock()
			s.failure = err
			s.failedAt = time.Now()
			s.notifyLocked()
			s.access.Unlock()
			s.setStatus(stateFailed, Route{}, err)
			return
		}
		lastErr = err
		s.access.Lock()
		s.attemptErr = err
		s.failedAttempts++
		s.notifyLocked()
		s.access.Unlock()
		s.setStatus(stateConnecting, Route{}, err)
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
		s.setStatus(stateStopped, Route{}, nil)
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
	if cause := device.Err(); cause != nil && !E.IsMulti(err, errServicesChanged, errRerouted, errRetarget) {
		err = &deviceError{problem: ProblemNoTunnel, err: E.Cause(cause, "device connection lost")}
	}
	return time.Since(start), err
}

func (s *Connection) serveDevice(ctx context.Context, device *coredevice.Device, through path) error {
	info := device.Info()
	s.logger.Info("device connected: ", info.ProductType, ", ", info.OSVersion, " (", info.BuildVersion, ")")
	services := NewServices(device)
	defer func() {
		if err := services.Close(); err != nil {
			s.logger.Warn(E.Cause(err, "close device services"))
		}
	}()
	var retriedMissingService bool
	for servicesChanged := false; ; servicesChanged = true {
		s.setStatus(statePreparing, through.Route, nil)
		if servicesChanged {
			if err := waitRemount(ctx, device); err != nil {
				return err
			}
		}
		prePrepareGen := device.ResetGen()
		prepareCtx, cancelPrepare := context.WithTimeout(ctx, prepareTimeout)
		err := s.images.Prepare(prepareCtx, device)
		cancelPrepare()
		if err != nil {
			if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
				return E.Cause(err, "prepare the Developer Disk Image")
			}
			return err
		}
		if err = device.Err(); err != nil {
			return err
		}
		readyGen := device.ResetGen()
		if !device.HasService(display.Service) {
			if device.ResetGen() != readyGen || (!retriedMissingService && readyGen != prePrepareGen) {
				retriedMissingService = true
				continue
			}
			return &deviceError{problem: ProblemUnsupported, err: E.New("the device does not offer ", display.Service, " although its disk image is mounted")}
		}
		retriedMissingService = false
		attachedCtx, detach := context.WithCancelCause(ctx)
		s.access.Lock()
		s.attached = &attachment{attachedCtx, device, services}
		s.attemptErr = nil
		s.notifyLocked()
		s.access.Unlock()
		s.setStatus(stateConnected, through.Route, nil)
		err = s.watch(ctx, device, through, readyGen)
		s.access.Lock()
		s.attached = nil
		detach(err)
		s.notifyLocked()
		s.access.Unlock()
		if !errors.Is(err, errServicesChanged) {
			return err
		}
		s.access.Lock()
		idle := s.holds == 0
		s.access.Unlock()
		if idle {
			return errServicesChanged
		}
		s.logger.Debug(err)
	}
}

// remoted resets RSD twice when another client replaces the DDI, once after
// unmounting it and again after mounting its replacement (iOS 17.3.1 21D61;
// iOS 27.3 24C5037i).
func waitRemount(ctx context.Context, device *coredevice.Device) error {
	graceCtx, cancel := context.WithTimeout(ctx, remountGrace)
	defer cancel()
	for !device.HasService(display.Service) {
		gen := device.ResetGen()
		if device.HasService(display.Service) {
			return nil
		}
		if _, err := device.WaitReset(graceCtx, gen); err != nil {
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			if cause := device.Err(); cause != nil {
				return cause
			}
			return nil
		}
	}
	return nil
}

func (s *Connection) watch(ctx context.Context, device *coredevice.Device, through path, readyGen uint64) error {
	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	reset := make(chan struct{})
	go func() {
		if _, err := device.WaitReset(watchCtx, readyGen); err == nil {
			close(reset)
		}
	}()
	if s.options.UseRemoted {
		select {
		case <-reset:
			return errServicesChanged
		case <-device.Done():
			return E.Cause(device.Err(), "device connection lost")
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	local, remote := device.TransportAddr()
	routed := local.IsValid() && remote.IsValid()
	var (
		changes <-chan struct{}
		ticker  *time.Ticker
		tick    <-chan time.Time
	)
	defer func() {
		if ticker != nil {
			ticker.Stop()
		}
	}()
	startTicker := func() {
		if ticker == nil {
			ticker = time.NewTicker(routeCheckInterval)
			tick = ticker.C
		}
	}
	if routed {
		var err error
		changes, err = netwatch.Watch(watchCtx)
		if err != nil {
			s.logger.Warn(E.Cause(err, "watch the routes"))
			startTicker()
		}
		if s.routeChanged(local, remote) {
			return errRerouted
		}
	}
	for {
		var requested bool
		select {
		case <-reset:
			return errServicesChanged
		case <-device.Done():
			return E.Cause(device.Err(), "device connection lost")
		case <-ctx.Done():
			return context.Cause(ctx)
		case _, open := <-changes:
			if !open {
				changes = nil
				startTicker()
				continue
			}
		case <-tick:
		case <-s.routeCheck:
			requested = true
		}
		if routed && s.routeChanged(local, remote) {
			return errRerouted
		}
		if requested && through.reachable != nil {
			if err := through.reachable(watchCtx); err != nil {
				if ctx.Err() != nil {
					return context.Cause(ctx)
				}
				s.logger.Debug(E.Cause(err, "device route lost"))
				return errRerouted
			}
		}
	}
}

func (s *Connection) routeChanged(local, remote netip.AddrPort) bool {
	conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(remote))
	if err != nil {
		s.logger.Debug(E.Cause(err, "check device route to ", remote))
		return true
	}
	current := conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
	_ = conn.Close()
	expected := local.Addr().Unmap()
	if expected.Zone() == "" {
		current = current.WithZone("")
	}
	if current == expected {
		return false
	}
	s.logger.Debug("device route changed from ", local.Addr(), " to ", current)
	return true
}
