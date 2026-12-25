package instruments

import (
	"context"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/dtx"
)

const (
	serviceName       = "com.apple.instruments.dtservicehub"
	deviceInfoService = "com.apple.instruments.server.services.deviceinfo"
	// pymobiledevice3 requests channels with codes counting up from 1
	// (pymobiledevice3 cae0191, pymobiledevice3/dtx/connection.py:84, 274-285).
	deviceInfoChannel = 1
)

// A process holds foregroundRunning when its task is running and scheduled
// and its endowment namespaces hold the one tested (DVTInstrumentsFoundation
// 24B5110a 0x262bdb224, 0x262bdab28..0x262bdab80). SpringBoard held it
// throughout; an app held it in the app switcher and under Control Center, but
// not under Notification Center, and both apps held it while one replaced the
// other (iOS 27.3 24C5037i).
func ForegroundApps(ctx context.Context, device *coredevice.Device) ([]string, error) {
	raw, err := device.DialService(ctx, serviceName)
	if err != nil {
		return nil, E.Cause(err, "instruments: connect")
	}
	conn, err := dtx.NewConn(ctx, raw, func(dtx.Event) (any, bool) { return nil, true })
	if err != nil {
		raw.Close()
		return nil, E.Cause(err, "instruments: initialize DTX")
	}
	defer conn.Close()
	err = conn.Notify(ctx, 0, "_notifyOfPublishedCapabilities:", map[string]any{
		"com.apple.private.DTXBlockCompression": int64(0), "com.apple.private.DTXConnection": int64(1),
	})
	if err != nil {
		return nil, E.Cause(err, "instruments: announce capabilities")
	}
	_, err = conn.Invoke(ctx, 0, "_requestChannelWithCode:identifier:", dtx.Int32(deviceInfoChannel), deviceInfoService)
	if err != nil {
		return nil, E.Cause(err, "instruments: open ", deviceInfoService)
	}
	value, err := conn.Invoke(ctx, deviceInfoChannel, "runningProcesses")
	if err != nil {
		return nil, E.Cause(err, "instruments: list processes")
	}
	processes, _ := value.([]any)
	var bundleIDs []string
	for _, item := range processes {
		process, _ := item.(map[string]any)
		bundleID, _ := process["bundleIdentifier"].(string)
		foreground, _ := process["foregroundRunning"].(bool)
		if foreground && bundleID != "" {
			bundleIDs = append(bundleIDs, bundleID)
		}
	}
	return bundleIDs, nil
}
