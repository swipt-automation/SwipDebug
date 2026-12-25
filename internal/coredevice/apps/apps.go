package apps

import (
	"context"
	"fmt"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/xpc"

	"github.com/google/uuid"
	"howett.net/plist"
)

const (
	serviceName   = "com.apple.coredevice.appservice"
	streamFeature = "com.apple.coredevice.feature.streamapplist"
	launchFeature = "com.apple.coredevice.feature.launchapplication"
)

type App struct {
	BundleID string
	Name     string
}

// DDI 27B48 advertises both listapps and streamapplist on appservice (DDI
// 27B48 /Library/LaunchDaemons/com.apple.coredevice.dtappserviced.plist), and
// a DDI that offers streamapplist does not answer a non-streaming listapps
// request (pymobiledevice3 90b8d44,
// pymobiledevice3/remote/core_device/app_service.py:36-39). The input and the
// streaming side channel follow pymobiledevice3 90b8d44,
// pymobiledevice3/remote/core_device/app_service.py:41-54 and
// pymobiledevice3/remote/core_device/core_device_service.py:46-63, 95-135.
func List(ctx context.Context, device *coredevice.Device) ([]App, error) {
	conn, err := device.DialXPC(ctx, serviceName)
	if err != nil {
		return nil, E.Cause(err, "apps: list applications")
	}
	defer conn.Close()
	values, err := stream(ctx, conn, map[string]any{
		"includeAppClips":            false,
		"includeRemovableApps":       true,
		"includeHiddenApps":          false,
		"includeInternalApps":        false,
		"includeDefaultApps":         true,
		"requireContainerAccess":     false,
		"includeAppGroupIdentifiers": false,
		"includeContainerPaths":      false,
	})
	if err != nil {
		return nil, E.Cause(err, "apps: list applications")
	}
	result := make([]App, 0, len(values))
	for _, value := range values {
		entry, _ := value.(map[string]any)
		bundleID, hasBundleID := entry["bundleIdentifier"].(string)
		name, hasName := entry["name"].(string)
		if !hasBundleID || !hasName {
			return nil, E.New("apps: unexpected application entry: ", fmt.Sprint(value))
		}
		result = append(result, App{BundleID: bundleID, Name: name})
	}
	return result, nil
}

func stream(ctx context.Context, conn *xpc.Conn, input map[string]any) ([]any, error) {
	err := conn.SendContext(ctx, coredevice.FeatureRequest(uuid.NewString(), streamFeature, "", map[string]any{
		"actualInput": input,
		"streamProxy": map[string]any{"sideChannel": uuid.New()},
	}), true)
	if err != nil {
		return nil, err
	}
	var result []any
	for {
		message, err := conn.ReceiveMessage(ctx)
		if err != nil {
			return nil, err
		}
		if len(message.Body) == 0 {
			continue
		}
		status, ok := message.Body["CoreDevice.XPCMessageKey.sideChannelStatus"].(map[string]any)
		if !ok {
			if _, err = coredevice.FeatureOutput(streamFeature, message.Body); err != nil {
				return nil, err
			}
			return nil, E.New("missing stream status")
		}
		if failure, failed := status["receivedError"]; failed {
			return nil, E.New("stream failed: ", fmt.Sprint(failure))
		}
		if _, finished := status["finishStreaming"]; finished {
			return result, nil
		}
		pushing, _ := status["pushing"].(map[string]any)
		elements, ok := pushing["elements"].([]any)
		if !ok {
			return nil, E.New("unexpected stream status: ", fmt.Sprint(status))
		}
		result = append(result, elements...)
	}
}

// The request follows pymobiledevice3 90b8d44,
// pymobiledevice3/remote/core_device/app_service.py:57-84.
func Launch(ctx context.Context, device *coredevice.Device, bundleID string, animated bool) error {
	open := map[string]any{}
	if !animated {
		// dtappserviced reads platformSpecificOptions before it opens the app with
		// FBSOpenApplicationService (DDI 27B48 dtappserviced 0x10003c5c4,
		// 0x10003c628), and SpringBoardServices names this key
		// SBSOpenApplicationOptionKeyLaunchWithoutAnimation (iOS 27.0.1 24A446).
		open["__LaunchWithoutAnimation"] = true
	}
	platformOptions, _ := plist.Marshal(open, plist.XMLFormat)
	options := map[string]any{
		"arguments":                     []any{},
		"environmentVariables":          map[string]any{},
		"standardIOUsesPseudoterminals": true,
		"startStopped":                  false,
		"terminateExisting":             false,
		"user":                          map[string]any{"shortName": "mobile"},
		"platformSpecificOptions":       platformOptions,
	}
	conn, err := device.DialXPC(ctx, serviceName)
	if err != nil {
		return E.Cause(err, "apps: launch ", bundleID)
	}
	defer conn.Close()
	input := map[string]any{
		"applicationSpecifier": map[string]any{
			"bundleIdentifier": map[string]any{"_0": bundleID},
		},
		"options":               options,
		"standardIOIdentifiers": map[string]any{},
	}
	_, err = coredevice.InvokeFeature(ctx, conn, uuid.NewString(), launchFeature, "", input)
	if err != nil {
		return E.Cause(err, "apps: launch ", bundleID)
	}
	return nil
}
