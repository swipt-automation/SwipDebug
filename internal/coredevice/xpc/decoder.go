package xpc

import (
	"encoding/binary"
	"errors"
)

// Decoder reads what a service sends over a connection that others hold.
type Decoder struct {
	frames  []byte
	streams map[uint32][]byte
}

func (d *Decoder) Decode(data []byte) (messages []Message, err error) {
	if d.streams == nil {
		d.streams = make(map[uint32][]byte)
	}
	d.frames = append(d.frames, data...)
	frames := d.frames
	for len(frames) >= frameHeaderLength {
		length := frameHeaderLength + (int(frames[0])<<16 | int(frames[1])<<8 | int(frames[2]))
		if len(frames) < length {
			break
		}
		kind, flags := frames[3], frames[4]
		id := binary.BigEndian.Uint32(frames[5:]) & 0x7fffffff
		payload := frames[frameHeaderLength:length]
		frames = frames[length:]
		if kind != frameData {
			continue
		}
		payload, err = unpad(flags, payload)
		if err != nil {
			return
		}
		pending := append(d.streams[id], payload...)
		for {
			message, used, err := Unmarshal(pending)
			if errors.Is(err, errShort) {
				break
			}
			if err != nil {
				return messages, err
			}
			pending = pending[used:]
			messages = append(messages, message)
		}
		d.streams[id] = pending
	}
	d.frames = append(d.frames[:0], frames...)
	return
}
