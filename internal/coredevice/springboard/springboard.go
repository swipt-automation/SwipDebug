package springboard

import (
	"context"
	"fmt"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice"
)

// pymobiledevice3 reaches SpringBoard services over RSD through this shim and
// reads the icon from pngData of the getIconPNGData reply (pymobiledevice3
// 9537c0a, pymobiledevice3/services/springboard.py:25, 51-61). An unknown or
// empty bundle ID gets the generic app icon instead of an error (iOS 27.2
// 24B115).
const serviceName = "com.apple.springboardservices.shim.remote"

func IconPNG(ctx context.Context, device *coredevice.Device, bundleID string) ([]byte, error) {
	conn, err := device.DialShim(ctx, serviceName)
	if err != nil {
		return nil, E.Cause(err, "springboard: read the icon of ", bundleID)
	}
	defer conn.Close()
	reply, err := conn.Request(ctx, map[string]any{"command": "getIconPNGData", "bundleId": bundleID})
	if err != nil {
		return nil, E.Cause(err, "springboard: read the icon of ", bundleID)
	}
	if message, failed := reply["Error"]; failed {
		return nil, E.New("springboard: read the icon of ", bundleID, ": ", fmt.Sprint(message))
	}
	data, _ := reply["pngData"].([]byte)
	if len(data) == 0 {
		return nil, E.New("springboard: no icon for ", bundleID)
	}
	return data, nil
}

// AppNames answers the names on the Home Screen, in the language of the
// device. An app that is only in the App Library has none (iOS 27.4).
//
// getIconState answers an array of pages. The apps in a folder or a widget
// stack are nested in its entry.
func AppNames(ctx context.Context, device *coredevice.Device) (map[string]string, error) {
	conn, err := device.DialShim(ctx, serviceName)
	if err != nil {
		return nil, E.Cause(err, "springboard: read the Home Screen")
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	var pages any
	err = conn.Send(map[string]any{"command": "getIconState", "formatVersion": "2"})
	if err == nil {
		err = conn.ReceiveValue(&pages)
	}
	if err != nil {
		return nil, E.Cause(err, "springboard: read the Home Screen")
	}
	if _, listed := pages.([]any); !listed {
		return nil, E.New("springboard: read the Home Screen: ", fmt.Sprint(pages))
	}
	names := make(map[string]string)
	collectNames(pages, names)
	return names, nil
}

func collectNames(value any, names map[string]string) {
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			collectNames(item, names)
		}
	case map[string]any:
		bundleID, _ := value["bundleIdentifier"].(string)
		name, _ := value["displayName"].(string)
		if bundleID != "" && name != "" {
			names[bundleID] = name
		}
		for _, item := range value {
			collectNames(item, names)
		}
	}
}
