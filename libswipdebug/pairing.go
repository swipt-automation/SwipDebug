package libswipdebug

import (
	"context"

	"github.com/swipt-automation/SwipDebug/internal/device"
	"github.com/swipt-automation/SwipDebug/internal/log"
	"github.com/swipt-automation/SwipDebug/internal/macpair"
	"github.com/swipt-automation/libcoredevice/pairing"
)

type PairingRecord struct {
	data   []byte
	record *device.PairingRecord
}

func ParsePairingRecord(data []byte) (*PairingRecord, error) {
	record, err := device.ParsePairingRecord(data)
	if err != nil {
		return nil, err
	}
	return &PairingRecord{data, record}, nil
}

func ProbeLocalLockdown(ctx context.Context) (bool, error) {
	return macpair.ProbeLocal(ctx)
}

func TryEnableMacUSBPairing(ctx context.Context, host string, port uint16, username string, password string, deviceUDID string) ([]byte, error) {
	return macpair.TryEnableAndFetchUSB(ctx, macpair.Options{
		Host:       host,
		Port:       port,
		Username:   username,
		Password:   password,
		DeviceUDID: deviceUDID,
		Logger:     log.New("pairing"),
	})
}

func FetchMacPairingRecord(ctx context.Context, host string, port uint16, username string, password string, deviceUDID string) ([]byte, error) {
	return macpair.Fetch(ctx, macpair.Options{
		Host:       host,
		Port:       port,
		Username:   username,
		Password:   password,
		DeviceUDID: deviceUDID,
		Logger:     log.New("pairing"),
	})
}

func EnableMacUSBPairing(ctx context.Context, host string, port uint16, username string, password string, deviceUDID string, pairingRecord []byte) ([]byte, error) {
	return macpair.EnableAndFetchUSB(ctx, macpair.Options{
		Host:          host,
		Port:          port,
		Username:      username,
		Password:      password,
		DeviceUDID:    deviceUDID,
		PairingRecord: pairingRecord,
		Logger:        log.New("pairing"),
	})
}

func (r *PairingRecord) Encoded() []byte {
	return r.data
}

func (r *PairingRecord) IsLockdown() bool {
	return r.record.Lockdown != nil
}

func (r *PairingRecord) DeviceUDID() string {
	if r.record.Lockdown != nil {
		return r.record.Lockdown.UDID
	}
	if r.record.Remote != nil {
		return r.record.Remote.DeviceUDID
	}
	return ""
}

func (r *PairingRecord) MatchesService(identifier, authTag string) bool {
	return r.record.Remote != nil && r.record.Remote.MatchesService(identifier, authTag)
}

type PairingResponder struct {
	responder *pairing.Responder
}

func NewPairingResponder(hostName string) (*PairingResponder, error) {
	responder, err := pairing.NewResponder(pairing.ResponderOptions{HostName: hostName, Logger: log.New("pairing")})
	if err != nil {
		return nil, err
	}
	return &PairingResponder{responder}, nil
}

func (r *PairingResponder) Service() BonjourService {
	return BonjourService{
		Type: pairing.ServiceType, Name: r.responder.ServiceName(), Port: r.responder.Port(), TXTRecord: r.responder.TXTRecord(),
	}
}

func (r *PairingResponder) Accept(ctx context.Context) (*PairingRecord, error) {
	record, err := r.responder.Accept(ctx)
	if err != nil {
		return nil, err
	}
	data, err := record.Marshal()
	if err != nil {
		return nil, err
	}
	return &PairingRecord{data, &device.PairingRecord{Remote: record}}, nil
}

func (r *PairingResponder) Close() {
	_ = r.responder.Close()
}
