package libswipdebug

import (
	"context"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/device"
	"github.com/swipt-automation/SwipDebug/internal/log"
	"github.com/swipt-automation/SwipDebug/internal/swipdebug"

	"github.com/google/uuid"
)

const (
	DeviceStopped    = int32(device.StateStopped)
	DeviceConnecting = int32(device.StateConnecting)
	DevicePreparing  = int32(device.StatePreparing)
	DeviceConnected  = int32(device.StateConnected)
	DeviceFailed     = int32(device.StateFailed)
)

const (
	ProblemNone             = int32(device.ProblemNone)
	ProblemNoTunnel         = int32(device.ProblemNoTunnel)
	ProblemPairingRejected  = int32(device.ProblemPairingRejected)
	ProblemDeveloperModeOff = int32(device.ProblemDeveloperModeOff)
	ProblemNoDiskImage      = int32(device.ProblemNoDiskImage)
	ProblemDiskImage        = int32(device.ProblemDiskImage)
	ProblemUnsupported      = int32(device.ProblemUnsupported)
	ProblemLoopbackAddress  = int32(device.ProblemLoopbackAddress)
	ProblemOther            = int32(device.ProblemOther)
)

const (
	SceneBackground = int32(swipdebug.SceneBackground)
	SceneInactive   = int32(swipdebug.SceneInactive)
	SceneActive     = int32(swipdebug.SceneActive)
)

type ServerOptions struct {
	DiskImageDirectory string
	AppBundleID        string
	Grants             []Grant
}

type BonjourService struct {
	Type      string
	Name      string
	Port      uint16
	TXTRecord []byte
}

type ClientApp struct {
	BundleID string
	Name     string
	Icon     []byte
}

type Grant struct {
	BundleID string
	Allowed  bool
	Identity string
	Key      []byte
}

type Route struct {
	Direct       bool
	LocalNetwork bool
}

type DeviceStatus struct {
	State   int32
	Problem int32
	Message string
	Route   Route
}

type ServerHandler interface {
	Authorize(ctx context.Context, app ClientApp, purpose string) (bool, error)
	ShowBackdrop(ctx context.Context, image []byte) error
	StatusChanged(status DeviceStatus)
	SaveGrant(app ClientApp, grant Grant) error
	Connected(id string, bundleID string)
	ServiceUsed(id string, name string)
	Disconnected(id string)
	ListenFailed(message string)
}

type Server struct {
	connection *device.Connection
	server     *swipdebug.Server
	name       string
}

func NewServer(options ServerOptions, handler ServerHandler) *Server {
	connection := device.New(device.Options{
		DiskImageDirectory: options.DiskImageDirectory,
		StatusChanged: func(status device.Status) {
			changed := DeviceStatus{State: int32(status.State), Problem: int32(device.ProblemOf(status.Err)), Route: Route(status.Route)}
			if status.Err != nil {
				changed.Message = status.Err.Error()
			}
			handler.StatusChanged(changed)
		},
		Logger: log.New("device"),
	})
	return &Server{
		connection: connection,
		server: swipdebug.New(swipdebug.Options{
			Connection:  connection,
			AppBundleID: options.AppBundleID,
			Grants:      common.Map(options.Grants, func(it Grant) swipdebug.Grant { return swipdebug.Grant(it) }),
			Ask: func(ctx context.Context, app swipdebug.App, purpose string) (bool, error) {
				return handler.Authorize(ctx, ClientApp(app), purpose)
			},
			ShowBackdrop: handler.ShowBackdrop,
			SaveGrant: func(app swipdebug.App, grant swipdebug.Grant) error {
				return handler.SaveGrant(ClientApp(app), Grant(grant))
			},
			Connected:    handler.Connected,
			ServiceUsed:  handler.ServiceUsed,
			Disconnected: handler.Disconnected,
			ListenFailed: func(err error) { handler.ListenFailed(err.Error()) },
			Logger:       log.New("server"),
		}),
		name: uuid.NewString(),
	}
}

func (s *Server) Listen() (BonjourService, error) {
	port, err := s.server.Listen()
	if err != nil {
		return BonjourService{}, err
	}
	return BonjourService{Type: swipdebug.ServiceType, Name: s.name, Port: port}, nil
}

func (s *Server) SetScenePhase(phase int32) {
	s.server.SetScenePhase(swipdebug.ScenePhase(phase))
}

func (s *Server) OpenedBy(bundleID string) {
	s.server.OpenedBy(bundleID)
}

func (s *Server) SetAllowed(bundleID string, allowed bool) {
	s.server.SetAllowed(bundleID, allowed)
}

func (s *Server) DeleteGrant(bundleID string) {
	s.server.DeleteGrant(bundleID)
}

func (s *Server) SetPairingRecord(record *PairingRecord) {
	if record == nil {
		s.connection.SetPairingRecord(nil)
		return
	}
	s.connection.SetPairingRecord(record.record)
}

func (s *Server) SetUnavailable(message string) {
	if message == "" {
		s.connection.SetUnavailable(nil)
		return
	}
	s.connection.SetUnavailable(E.New(message))
}

func (s *Server) SetRemotePairingPort(port uint16) {
	s.connection.SetRemotePairingPort(port)
}

func (s *Server) CheckRoute() {
	s.connection.CheckRoute()
}

func (s *Server) FindRoute(ctx context.Context) (Route, error) {
	route, err := s.connection.FindRoute(ctx)
	return Route(route), err
}

func (s *Server) Close() {
	s.server.Close()
	s.connection.Close()
}
