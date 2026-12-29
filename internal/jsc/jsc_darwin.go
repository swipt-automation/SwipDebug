//go:build darwin && cgo

package jsc

/*
#cgo darwin CFLAGS: -fmodules
#cgo darwin LDFLAGS: -framework Foundation -framework JavaScriptCore

#include <stdlib.h>
#include "jsc_darwin.h"
*/
import "C"

import (
	"context"
	"runtime/cgo"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
)

var ErrTerminated = E.New("jsc: the script was terminated")

type Exception struct {
	Name    string
	Message string
}

func (e *Exception) Error() string {
	switch {
	case e.Name == "":
		return e.Message
	case e.Message == "":
		return e.Name
	default:
		return e.Name + ": " + e.Message
	}
}

type Function func(arguments []Value) (any, error)

// JavaScriptCore's collector copies the stack of every thread that ever took
// its lock, from the thread's stack pointer to the origin of the thread's
// stack, into a buffer of the summed size from fastMalloc (WebKit 21bb1f66,
// Source/JavaScriptCore/runtime/JSLock.cpp:144; WebKit 21bb1f66,
// Source/JavaScriptCore/heap/MachineStackMarker.cpp:76, 204).
type Context struct {
	runtime *C.jsc_runtime
	handles []cgo.Handle
}

type Value struct {
	context *Context
	ref     C.JSValueRef
}

func New() *Context {
	c := &Context{runtime: C.jsc_runtime_new()}
	cmd := command(C.JSC_CREATE)
	defer C.free(unsafe.Pointer(cmd))
	c.submit(cmd)
	return c
}

func command(kind C.jsc_kind) *C.jsc_command {
	cmd := (*C.jsc_command)(C.calloc(1, C.size_t(unsafe.Sizeof(C.jsc_command{}))))
	cmd.kind = kind
	return cmd
}

func (c *Context) submit(cmd *C.jsc_command) {
	C.jsc_post(c.runtime, cmd)
	for request := C.jsc_wait(c.runtime, cmd); request != nil; request = C.jsc_wait(c.runtime, cmd) {
		c.serve(request)
	}
}

func (c *Context) serve(request *C.jsc_host_request) {
	function := cgo.Handle(request.handle).Value().(Function)
	arguments := common.Map(unsafe.Slice(request.arguments, int(request.count)), func(ref C.JSValueRef) Value {
		return Value{c, ref}
	})
	result, err := function(arguments)
	if err == nil {
		switch value := result.(type) {
		case nil:
			request.result_kind = C.JSC_RESULT_UNDEFINED
		case bool:
			request.result_kind = C.JSC_RESULT_BOOL
			request.flag = C.bool(value)
		case int:
			request.result_kind = C.JSC_RESULT_NUMBER
			request.number = C.double(value)
		case uint64:
			request.result_kind = C.JSC_RESULT_NUMBER
			request.number = C.double(value)
		case float64:
			request.result_kind = C.JSC_RESULT_NUMBER
			request.number = C.double(value)
		case string:
			request.result_kind = C.JSC_RESULT_STRING
			request.text = cString(value)
		default:
			err = E.New("unsupported return value")
		}
	}
	if err != nil {
		request.error = cString(err.Error())
	}
	C.jsc_answer(c.runtime, request)
}

func outcome(cmd *C.jsc_command) (string, error) {
	out := goString(cmd.out)
	name := goString(cmd.exception_name)
	if cmd.terminated {
		return "", ErrTerminated
	}
	if cmd.exception {
		return "", &Exception{Name: name, Message: out}
	}
	return out, nil
}

func (c *Context) TerminateOn(ctx context.Context) (stop func() bool) {
	cmd := command(C.JSC_BEGIN)
	defer C.free(unsafe.Pointer(cmd))
	c.submit(cmd)
	run := cmd.run
	cancelled := make(chan struct{})
	stopCancel := context.AfterFunc(ctx, func() {
		C.jsc_cancel(c.runtime, run)
		close(cancelled)
	})
	return func() bool {
		if stopCancel() {
			return true
		}
		<-cancelled
		return false
	}
}

func (c *Context) SetFunction(name string, function Function) {
	handle := cgo.NewHandle(function)
	c.handles = append(c.handles, handle)
	cmd := command(C.JSC_SET_FUNCTION)
	defer C.free(unsafe.Pointer(cmd))
	cmd.name = cString(name)
	cmd.handle = C.uintptr_t(handle)
	c.submit(cmd)
}

func (c *Context) Evaluate(source, url string) error {
	cmd := command(C.JSC_EVALUATE)
	defer C.free(unsafe.Pointer(cmd))
	cmd.text = cString(source)
	cmd.name = cString(url)
	c.submit(cmd)
	_, err := outcome(cmd)
	return err
}

func (c *Context) Close() {
	cmd := command(C.JSC_DESTROY)
	defer C.free(unsafe.Pointer(cmd))
	c.submit(cmd)
	C.jsc_runtime_free(c.runtime)
	for _, handle := range c.handles {
		handle.Delete()
	}
	c.handles = nil
}

func (v Value) IsNullOrUndefined() bool {
	cmd := command(C.JSC_IS_NULL_OR_UNDEFINED)
	defer C.free(unsafe.Pointer(cmd))
	cmd.value = v.ref
	v.context.submit(cmd)
	return bool(cmd.flag)
}

func (v Value) ToString() (string, error) {
	cmd := command(C.JSC_TO_STRING)
	defer C.free(unsafe.Pointer(cmd))
	cmd.value = v.ref
	v.context.submit(cmd)
	return outcome(cmd)
}

func (v Value) Uint64() (uint64, error) {
	cmd := command(C.JSC_IS_NUMERIC)
	defer C.free(unsafe.Pointer(cmd))
	cmd.value = v.ref
	v.context.submit(cmd)
	if !cmd.flag {
		return 0, E.New("expected a number or BigInt")
	}
	text, err := v.ToString()
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, E.Cause(err, "invalid uint64 value ", text)
	}
	return value, nil
}

// JavaScriptCore keeps an all-ASCII string in 8 bits, and makes an empty
// string of invalid UTF-8 (WebKit 21bb1f66,
// Source/JavaScriptCore/API/JSStringRef.cpp:44; WebKit 21bb1f66,
// Source/WTF/wtf/text/StringImpl.cpp:267).
func cString(value string) C.jsc_text {
	if utf8.ValidString(value) && !strings.ContainsRune(value, 0) {
		return C.jsc_text{data: unsafe.Pointer(C.CString(value)), length: C.size_t(len(value))}
	}
	units := make([]uint16, 0, len(value))
	for _, r := range value {
		units = utf16.AppendRune(units, r)
	}
	buffer := C.malloc(C.size_t(max(len(units), 1)) * C.size_t(unsafe.Sizeof(C.JSChar(0))))
	if len(units) > 0 {
		copy(unsafe.Slice((*uint16)(buffer), len(units)), units)
	}
	return C.jsc_text{data: buffer, length: C.size_t(len(units)), wide: true}
}

func goString(text C.jsc_text) string {
	if text.data == nil {
		return ""
	}
	defer C.free(text.data)
	if !text.wide {
		return string(unsafe.Slice((*byte)(text.data), int(text.length)))
	}
	return string(utf16.Decode(unsafe.Slice((*uint16)(text.data), int(text.length))))
}
