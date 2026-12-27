package libswipdebug

import (
	"context"

	"github.com/swipt-automation/SwipDebug/internal/device"
	"github.com/swipt-automation/SwipDebug/internal/log"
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
	var identity *pairing.Record
	if previous != nil {
		identity = previous.record.Remote
	}
	responder, err := pairing.NewResponder(pairing.ResponderOptions{
		HostName: hostName,
		Previous: identity,
		Logger:   log.New("pairing"),
	})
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
