package swipdebug

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/libcoredevice"
)

const (
	codeDenied          = "denied"
	codeCanceled        = "canceled"
	codeNotInForeground = "notInForeground"
	codeUnverifiable    = "unverifiable"
	codeServiceNotFound = "serviceNotFound"
	codeUnavailable     = "unavailable"
)

const maxRequestSize = 64 << 10

type request struct {
	Method   string      `json:"method"`
	BundleID string      `json:"bundleID"`
	Purpose  string      `json:"purpose"`
	Service  string      `json:"service"`
	Process  uint64      `json:"process"`
	Memory   [][2]uint64 `json:"memory"`
	Ticket   string      `json:"ticket"`
}

type response struct {
	Result any            `json:"result,omitempty"`
	Error  *responseError `json:"error,omitempty"`
}

type responseError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type challengeResult struct {
	Identity string `json:"identity"`
}

type grantResult struct {
	Identity string `json:"identity"`
	Key      []byte `json:"key"`
}

type connectResult struct {
	Ticket string `json:"ticket"`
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
	return &clientConn{Conn: conn, reader: bufio.NewReaderSize(conn, maxRequestSize)}
}

func (c *clientConn) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}

func (c *clientConn) readRequest() (request, error) {
	line, err := c.reader.ReadSlice('\n')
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
	requestFailure, coded := errors.AsType[*requestError](failure)
	if coded {
		code = requestFailure.code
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
