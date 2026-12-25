package libswipdebug

import (
	"context"

	"github.com/swipt-automation/SwipDebug/internal/coredevice/pairing"
	"github.com/swipt-automation/SwipDebug/internal/device"
	"github.com/swipt-automation/SwipDebug/internal/log"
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

func (r *PairingRecord) DeviceName() string {
	if r.record.Remote == nil {
		return ""
	}
	return r.record.Remote.DeviceName
}

func (r *PairingRecord) Encoded() []byte {
	return r.data
}

func (r *PairingRecord) MatchesService(identifier, authTag string) bool {
	return r.record.Remote != nil && r.record.Remote.MatchesService(identifier, authTag)
}

type PairingResponder struct {
	responder *pairing.Responder
}

func NewPairingResponder(hostName string, previous *PairingRecord) (*PairingResponder, error) {
	options := pairing.ResponderOptions{HostName: hostName, Logger: log.New("pairing")}
	if previous != nil {
		options.Previous = previous.record.Remote
	}
	responder, err := pairing.NewResponder(options)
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
