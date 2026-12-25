package tunnel

import (
	"bytes"
	"encoding/binary"
	"sync"

	"github.com/sagernet/sing-tun/gtcpip/header"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/rsd"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/xpc"
)

// Observer finds out which services a client uses over a relayed tunnel, from
// the services that the device lists and the ports that the client connects to.
type Observer struct {
	serviceUsed func(name string)
	logger      logger.ContextLogger
	sent        packetReader
	received    packetReader

	access   sync.Mutex
	rsdPort  uint16
	rsd      *rsdStream
	services map[uint16]string
	used     map[string]bool
}

type rsdStream struct {
	clientPort uint16
	next       uint32
	decoder    xpc.Decoder
}

func NewObserver(serviceUsed func(name string), logger logger.ContextLogger) *Observer {
	return &Observer{serviceUsed: serviceUsed, logger: logger, used: make(map[string]bool)}
}

func (o *Observer) Sent(data []byte) {
	o.read(&o.sent, data, o.handleSent)
}

func (o *Observer) Received(data []byte) {
	o.read(&o.received, data, o.handleReceived)
}

func (o *Observer) read(reader *packetReader, data []byte, handle func(packet []byte) (done bool, err error)) {
	if reader.done {
		return
	}
	done, err := reader.read(data, handle)
	if err != nil {
		o.logger.Debug(E.Cause(err, "observe the tunnel"))
	}
	if done || err != nil {
		*reader = packetReader{done: true}
	}
}

func (o *Observer) handleSent(packet []byte) (done bool, err error) {
	segment := segmentOf(packet)
	if segment == nil || segment.Flags()&(header.TCPFlagSyn|header.TCPFlagAck) != header.TCPFlagSyn {
		return false, nil
	}
	port := segment.DestinationPort()
	o.access.Lock()
	if port == o.rsdPort && o.services == nil {
		o.rsd = &rsdStream{clientPort: segment.SourcePort()}
	}
	name := o.services[port]
	isNew := name != "" && !o.used[name]
	if isNew {
		o.used[name] = true
	}
	o.access.Unlock()
	if isNew {
		o.serviceUsed(name)
	}
	return false, nil
}

func (o *Observer) handleReceived(packet []byte) (done bool, err error) {
	o.access.Lock()
	defer o.access.Unlock()
	if bytes.HasPrefix(packet, []byte(magic)) {
		parameters, err := parseResponse(packet[len(magic)+2:])
		if err != nil {
			return false, err
		}
		o.rsdPort = parameters.ServerRSDPort
		if o.rsdPort == 0 {
			o.rsdPort = rsd.Port
		}
		return false, nil
	}
	segment := segmentOf(packet)
	if segment == nil || o.rsd == nil || segment.SourcePort() != o.rsdPort || segment.DestinationPort() != o.rsd.clientPort {
		return false, nil
	}
	if segment.Flags()&header.TCPFlagSyn != 0 {
		o.rsd.next = segment.SequenceNumber() + 1
		return false, nil
	}
	payload := segment.Payload()
	repeated := o.rsd.next - segment.SequenceNumber()
	if int64(repeated) >= int64(len(payload)) {
		return false, nil
	}
	o.rsd.next += uint32(len(payload)) - repeated
	messages, err := o.rsd.decoder.Decode(payload[repeated:])
	if err != nil {
		return false, err
	}
	for _, message := range messages {
		if message.Body["MessageType"] != "Handshake" {
			continue
		}
		peer, err := rsd.ParsePeer(message.Body)
		if err != nil {
			return false, err
		}
		o.rsd = nil
		o.services = make(map[uint16]string, len(peer.Services))
		for name, port := range peer.Services {
			o.services[port] = name
		}
		return true, nil
	}
	return false, nil
}

func segmentOf(packet []byte) header.TCP {
	if len(packet) < ipv6HeaderLength+header.TCPMinimumSize || packet[0]>>4 != 6 || packet[6] != uint8(header.TCPProtocolNumber) {
		return nil
	}
	segment := header.TCP(packet[ipv6HeaderLength:])
	if int(segment.DataOffset()) < header.TCPMinimumSize || int(segment.DataOffset()) > len(segment) {
		return nil
	}
	return segment
}

type packetReader struct {
	rest []byte
	done bool
}

func (r *packetReader) read(data []byte, handle func(packet []byte) (done bool, err error)) (done bool, err error) {
	if len(r.rest) > 0 {
		r.rest = append(r.rest, data...)
		data = r.rest
	}
	for len(data) >= len(magic)+2 {
		var length int
		switch {
		case data[0]>>4 == 6:
			length = ipv6HeaderLength + int(binary.BigEndian.Uint16(data[4:]))
		case bytes.HasPrefix(data, []byte(magic)):
			length = len(magic) + 2 + int(binary.BigEndian.Uint16(data[len(magic):]))
		default:
			return false, E.New("not an IPv6 packet (version ", data[0]>>4, ")")
		}
		if len(data) < length {
			break
		}
		done, err = handle(data[:length])
		if done || err != nil {
			return
		}
		data = data[length:]
	}
	r.rest = append(r.rest[:0], data...)
	return false, nil
}
