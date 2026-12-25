package tlspsk

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"net"
	"slices"
	"strconv"

	E "github.com/sagernet/sing/common/exceptions"

	"golang.org/x/crypto/cryptobyte"
)

const (
	alertLevelFatal         byte = 2
	alertHandshakeFailure   byte = 40
	alertUnknownPSKIdentity byte = 115

	extensionRenegotiationInfo uint16 = 0xff01
	renegotiationInfoSuite     uint16 = 0x00ff
)

var ErrUnknownIdentity = E.New("unknown PSK identity")

func Server(ctx context.Context, conn net.Conn, lookup func(identity string) []byte) (*Conn, error) {
	return handshake(ctx, conn, func(c *Conn) error { return c.serverHandshake(lookup) })
}

func (c *Conn) serverHandshake(lookup func(identity string) []byte) error {
	messageType, body, err := c.readHandshake()
	if err != nil {
		return E.Cause(err, "read ClientHello")
	}
	if messageType != handshakeClientHello {
		return E.New("expected ClientHello, got handshake message ", messageType)
	}
	clientRandom, renegotiationInfo, err := c.parseClientHello(body)
	if err != nil {
		return err
	}
	if c.suite == nil {
		_ = c.writeRecord(recordAlert, []byte{alertLevelFatal, alertHandshakeFailure})
		return E.New("client offered no supported PSK cipher suite")
	}

	serverRandom := make([]byte, 32)
	rand.Read(serverRandom)
	hello := make([]byte, 0, 64)
	hello = binary.BigEndian.AppendUint16(hello, versionTLS12)
	hello = append(hello, serverRandom...)
	hello = append(hello, 0)
	hello = binary.BigEndian.AppendUint16(hello, c.suite.id)
	hello = append(hello, 0)
	if renegotiationInfo {
		hello = binary.BigEndian.AppendUint16(hello, 5)
		hello = binary.BigEndian.AppendUint16(hello, extensionRenegotiationInfo)
		hello = append(hello, 0, 1, 0)
	}
	err = c.writeHandshake(handshakeServerHello, hello)
	if err != nil {
		return E.Cause(err, "write ServerHello")
	}
	err = c.writeHandshake(handshakeServerHelloDone, nil)
	if err != nil {
		return E.Cause(err, "write ServerHelloDone")
	}

	messageType, body, err = c.readHandshake()
	if err != nil {
		return E.Cause(err, "read ClientKeyExchange")
	}
	if messageType != handshakeClientKeyExchange {
		return E.New("expected ClientKeyExchange, got handshake message ", messageType)
	}
	message := cryptobyte.String(body)
	var identity cryptobyte.String
	if !message.ReadUint16LengthPrefixed(&identity) || !message.Empty() {
		return E.New("malformed ClientKeyExchange")
	}
	key := lookup(string(identity))
	if key == nil {
		_ = c.writeRecord(recordAlert, []byte{alertLevelFatal, alertUnknownPSKIdentity})
		return E.Extend(ErrUnknownIdentity, strconv.Quote(string(identity)))
	}
	master, err := c.setupKeys(key, clientRandom, serverRandom, &c.readState, &c.writeState)
	if err != nil {
		return err
	}
	err = c.readFinished(master, "client finished")
	if err != nil {
		return err
	}
	err = c.writeRecord(recordChangeCipherSpec, []byte{1})
	if err != nil {
		return E.Cause(err, "write ChangeCipherSpec")
	}
	c.writeState.enabled = true
	err = c.writeHandshake(handshakeFinished, c.verifyData(master, "server finished"))
	if err != nil {
		return E.Cause(err, "write Finished")
	}
	return nil
}

func (c *Conn) parseClientHello(body []byte) (random []byte, renegotiationInfo bool, err error) {
	message := cryptobyte.String(body)
	var (
		version                       uint16
		session, suites, compressions cryptobyte.String
	)
	if !message.ReadUint16(&version) || !message.ReadBytes(&random, 32) ||
		!message.ReadUint8LengthPrefixed(&session) || !message.ReadUint16LengthPrefixed(&suites) ||
		!message.ReadUint8LengthPrefixed(&compressions) {
		return nil, false, E.New("malformed ClientHello")
	}
	if version != versionTLS12 {
		return nil, false, E.New("client offered version 0x", strconv.FormatUint(uint64(version), 16), " instead of TLS 1.2")
	}
	var offered []uint16
	for !suites.Empty() {
		var suite uint16
		if !suites.ReadUint16(&suite) {
			return nil, false, E.New("malformed ClientHello")
		}
		offered = append(offered, suite)
	}
	index := slices.IndexFunc(cipherSuites, func(suite cipherSuite) bool { return slices.Contains(offered, suite.id) })
	if index >= 0 {
		c.suite = &cipherSuites[index]
	}
	renegotiationInfo = slices.Contains(offered, renegotiationInfoSuite)
	if message.Empty() {
		return random, renegotiationInfo, nil
	}
	var extensions cryptobyte.String
	if !message.ReadUint16LengthPrefixed(&extensions) {
		return nil, false, E.New("malformed ClientHello")
	}
	for !extensions.Empty() {
		var (
			extension uint16
			content   cryptobyte.String
		)
		if !extensions.ReadUint16(&extension) || !extensions.ReadUint16LengthPrefixed(&content) {
			return nil, false, E.New("malformed ClientHello")
		}
		if extension == extensionRenegotiationInfo {
			renegotiationInfo = true
		}
	}
	return random, renegotiationInfo, nil
}
