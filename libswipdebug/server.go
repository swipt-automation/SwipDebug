package libswipdebug

import (
	"context"

	"github.com/sagernet/sing/common"
	"github.com/swipt-automation/SwipDebug/internal/device"
	"github.com/swipt-automation/SwipDebug/internal/log"
	"github.com/swipt-automation/SwipDebug/internal/swipdebug"

	"github.com/google/uuid"
)

const (
	SceneBackground = int32(swipdebug.SceneBackground)
	SceneInactive   = int32(swipdebug.SceneInactive)
	SceneActive     = int32(swipdebug.SceneActive)
)

const (
	DeviceProblemNone             = int32(device.ProblemNone)
	DeviceProblemPairingRejected  = int32(device.ProblemPairingRejected)
	DeviceProblemDeveloperModeOff = int32(device.ProblemDeveloperModeOff)
	DeviceProblemNoDiskImage      = int32(device.ProblemNoDiskImage)
	DeviceProblemDiskImage        = int32(device.ProblemDiskImage)
	DeviceProblemUnsupported      = int32(device.ProblemUnsupported)
	DeviceProblemLoopbackAddress  = int32(device.ProblemLoopbackAddress)
)

func UnavailableTXTRecord() []byte {
	return swipdebug.UnavailableTXTRecord
}

type ServerOptions struct {
	DiskImageDirectory string
	AppBundleID        string
	HostName           string
	UseRemoted         bool
	HasTXM             bool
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
}

type Route struct {
	Direct bool
}

type DeviceStatus struct {
	Attached       bool
	Direct         bool
	Problem        int32
	ProblemMessage string
}

type ServerHandler interface {
	Authorize(ctx context.Context, app ClientApp, purpose string) (bool, error)
	ShowBackdrop(ctx context.Context, image []byte) error
	StatusChanged(status DeviceStatus)
	SaveGrant(app ClientApp, grant Grant) error
	SavePairingRecord(ctx context.Context, record *PairingRecord) error
	ServiceUsed(id string, bundleID string, name string)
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
		HostName:           options.HostName,
		UseRemoted:         options.UseRemoted,
		StatusChanged: func(status device.Status) {
			handler.StatusChanged(DeviceStatus{
				Attached:       status.Attached,
				Direct:         status.Direct,
				Problem:        int32(status.Problem),
				ProblemMessage: status.ProblemMessage,
			})
		},
		SavePairingRecord: func(ctx context.Context, record *device.PairingRecord) error {
			data, err := record.Remote.Marshal()
			if err != nil {
				return err
			}
			return handler.SavePairingRecord(ctx, &PairingRecord{data: data, record: record})
		},
		Logger: log.New("device"),
	})
	return &Server{
		connection: connection,
		server: swipdebug.New(swipdebug.Options{
			Connection:  connection,
			AppBundleID: options.AppBundleID,
			HasTXM:      options.HasTXM,
			Grants:      common.Map(options.Grants, func(it Grant) swipdebug.Grant { return swipdebug.Grant(it) }),
			Ask: func(ctx context.Context, app swipdebug.App, purpose string) (bool, error) {
				return handler.Authorize(ctx, ClientApp(app), purpose)
			},
			ShowBackdrop: handler.ShowBackdrop,
			SaveGrant: func(app swipdebug.App, grant swipdebug.Grant) error {
				return handler.SaveGrant(ClientApp(app), Grant(grant))
			},
			ServiceUsed:  handler.ServiceUsed,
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
	var txtRecord []byte
	if s.connection.UnavailableReason() != "" {
		txtRecord = swipdebug.UnavailableTXTRecord
	}
	return BonjourService{Type: swipdebug.ServiceType, Name: s.name, Port: port, TXTRecord: txtRecord}, nil
}

func (s *Server) SetScenePhase(phase int32) {
	s.server.SetScenePhase(swipdebug.ScenePhase(phase))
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

func (s *Server) SetUnavailable(reason string) {
	s.connection.SetUnavailable(reason)
}

func (s *Server) SetRemotePairingPort(port uint16) {
	s.connection.SetRemotePairingPort(port)
}

func (s *Server) CheckRoute() {
	s.connection.CheckRoute()
}

func (s *Server) ClearFailure() {
	s.connection.ClearFailure()
}

func (s *Server) FindRoute(ctx context.Context) (Route, error) {
	route, err := s.connection.FindRoute(ctx)
	return Route(route), err
}
