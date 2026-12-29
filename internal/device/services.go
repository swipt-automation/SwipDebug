package device

import (
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/accessibility"
	"github.com/swipt-automation/libcoredevice/apps"
	"github.com/swipt-automation/libcoredevice/debugserver"
	"github.com/swipt-automation/libcoredevice/display"
	"github.com/swipt-automation/libcoredevice/hid"
	"github.com/swipt-automation/libcoredevice/housearrest"
	"github.com/swipt-automation/libcoredevice/instproxy"
	"github.com/swipt-automation/libcoredevice/instruments"
	"github.com/swipt-automation/libcoredevice/pasteboard"
	"github.com/swipt-automation/libcoredevice/proxy"
	"github.com/swipt-automation/libcoredevice/screencapture"
)

type Services struct {
	*proxy.Server
	Device *coredevice.Device
}

func NewServices(device *coredevice.Device) *Services {
	server := proxy.NewServer()
	coredevice.RegisterDevice(server, device)
	coredevice.RegisterUDP(server, device)
	accessibility.RegisterProxy(server, device)
	apps.RegisterProxy(server, device)
	display.RegisterProxy(server, device)
	hid.RegisterProxy(server, device)
	housearrest.RegisterProxy(server, device)
	instproxy.RegisterProxy(server, device)
	instruments.RegisterProxy(server, device)
	pasteboard.RegisterProxy(server, device)
	screencapture.RegisterProxy(server, device)
	debugserver.RegisterProxy(server, device)
	return &Services{Server: server, Device: device}
}
