package swipdebug

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"net"

	E "github.com/sagernet/sing/common/exceptions"
	N "github.com/sagernet/sing/common/network"
	"github.com/swipt-automation/SwipDebug/internal/device"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/proxy"
)

const (
	codeBusy            = "busy"
	codeDenied          = "denied"
	codeNotDetermined   = "notDetermined"
	codeCanceled        = "canceled"
	codeUnverifiable    = "unverifiable"
	codeServiceNotFound = "serviceNotFound"
	codeNotReady        = "notReady"
	codeUnavailable     = "unavailable"
	codeScriptFailed    = "scriptFailed"
)

type request struct {
	Method      string            `json:"method"`
	BundleID    string            `json:"bundleID"`
	Purpose     string            `json:"purpose"`
	Service     string            `json:"service"`
	Port        uint16            `json:"port"`
	Process     uint64            `json:"process"`
	Memory      [][2]uint64       `json:"memory"`
	Script      *string           `json:"script"`
	Arguments   []string          `json:"arguments"`
	Environment map[string]string `json:"environment"`
	Ticket      string            `json:"ticket"`
}

type response struct {
	Result any            `json:"result,omitempty"`
	Error  *responseError `json:"error,omitempty"`
}

type responseError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type statusResult struct {
	Reason string `json:"reason"`
}

type challengeResult struct {
	Identity string `json:"identity"`
}

type sessionKey struct {
	Identity string `json:"identity"`
	Key      []byte `json:"key"`
}

type connectResult struct {
	Port          uint16 `json:"port,omitempty"`
	Address       string `json:"address,omitempty"`
	DeviceAddress string `json:"deviceAddress,omitempty"`
	Ticket        string `json:"ticket,omitempty"`
}

type jitScriptReadyResult struct {
	Finished bool `json:"finished"`
}

type requestError struct {
	code string
	err  error
}

func (e *requestError) Error() string {
	return e.err.Error()
}

func (e *requestError) Unwrap() error {
	return e.err
}

type clientConn struct {
	net.Conn
	reader *bufio.Reader
}

func newClientConn(conn net.Conn) *clientConn {
	return &clientConn{Conn: conn, reader: bufio.NewReader(conn)}
}

func (c *clientConn) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}

func (c *clientConn) CloseWrite() error {
	return N.CloseWrite(c.Conn)
}

func (c *clientConn) unwrap() net.Conn {
	base := c.Conn
	if peek, ok := base.(*peekConn); ok && !peek.unread {
		base = peek.Conn
	}
	if c.reader.Buffered() == 0 {
		return base
	}
	buffered, _ := c.reader.Peek(c.reader.Buffered())
	return &bufferedConn{Conn: base, buffered: bytes.Clone(buffered)}
}

type peekConn struct {
	net.Conn
	first  byte
	unread bool
}

func (c *peekConn) Read(p []byte) (int, error) {
	if c.unread && len(p) > 0 {
		p[0] = c.first
		c.unread = false
		return 1, nil
	}
	return c.Conn.Read(p)
}

func (c *peekConn) CloseWrite() error {
	return N.CloseWrite(c.Conn)
}

type bufferedConn struct {
	net.Conn
	buffered []byte
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	if len(c.buffered) > 0 {
		n := copy(p, c.buffered)
		c.buffered = c.buffered[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

func (c *bufferedConn) CloseWrite() error {
	return N.CloseWrite(c.Conn)
}

func (c *clientConn) readRequest() (request, error) {
	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return request{}, E.Cause(err, "read the request")
	}
	var parsed request
	err = json.Unmarshal(line, &parsed)
	if err != nil {
		return request{}, E.Cause(err, "decode the request")
	}
	return parsed, nil
}

func (c *clientConn) succeed(result any) error {
	return c.respond(response{Result: result})
}

func (c *clientConn) refuse(failure error) error {
	code := codeUnavailable
	if requestFailure, coded := errors.AsType[*requestError](failure); coded {
		code = requestFailure.code
	} else if _, unready := errors.AsType[*device.UnavailableError](failure); unready {
		code = codeNotReady
	} else if errors.Is(failure, proxy.ErrBusy) {
		code = codeBusy
	} else if errors.Is(failure, coredevice.ErrServiceNotFound) {
		code = codeServiceNotFound
	}
	return c.respond(response{Error: &responseError{Code: code, Message: failure.Error()}})
}

func (c *clientConn) respond(reply response) error {
	line, err := json.Marshal(reply)
	if err != nil {
		return err
	}
	_, err = c.Write(append(line, '\n'))
	return err
}
