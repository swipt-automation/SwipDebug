package screencapture

import (
	"context"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice"

	"github.com/google/uuid"
)

// pymobiledevice3 sends getdisplayinfo to deviceinfo with no action
// identifier (pymobiledevice3 1146717,
// pymobiledevice3/remote/core_device/device_info.py:12, 23-27).
const (
	deviceInfoServiceName = "com.apple.coredevice.deviceinfo"
	featureDisplayInfo    = "com.apple.coredevice.feature.getdisplayinfo"

	// pymobiledevice3 streams display ID 1 by default (pymobiledevice3 1146717,
	// pymobiledevice3/remote/core_device/display_service.py:79).
	defaultDisplayID = 1
)

type display struct {
	id            int
	uniqueID      string
	primary       bool
	integrated    bool
	lit           bool
	width, height int
	orientation   string
}

// An iPhone Duo lists its cover display as primary and its inner display as a
// second integrated one. Folded, the cover's backlightState is activeOn and the
// inner display's is off; unfolded, the cover's is off and the inner display's
// is activeOn (iOS 27.2 24B91020).
func activeDisplay(ctx context.Context, device *coredevice.Device) (display, error) {
	conn, err := device.DialXPC(ctx, deviceInfoServiceName)
	if err != nil {
		return display{}, err
	}
	defer conn.Close()
	output, err := coredevice.InvokeFeature(ctx, conn, uuid.NewString(), featureDisplayInfo, "", map[string]any{})
	if err != nil {
		return display{}, err
	}
	listed, _ := output["displays"].([]any)
	usable := common.Filter(common.Map(listed, parseDisplay), func(it display) bool { return it.width > 0 && it.height > 0 })
	primary := common.Find(usable, func(it display) bool { return it.primary })
	if primary.width == 0 {
		primary = common.Find(usable, func(it display) bool { return it.id == defaultDisplayID })
	}
	if primary.lit {
		return primary, nil
	}
	lit := common.Find(usable, func(it display) bool { return it.integrated && it.lit })
	if lit.lit {
		return lit, nil
	}
	if primary.width == 0 {
		return display{}, E.New("the device lists no usable screen among its ", len(listed), " displays")
	}
	return primary, nil
}

func parseDisplay(value any) display {
	fields, _ := value.(map[string]any)
	parsed := display{id: number(fields["displayId"]), primary: truth(fields["primary"])}
	parsed.uniqueID, _ = fields["uniqueId"].(string)
	parsed.orientation, _ = fields["currentOrientation"].(string)
	switch fields["backlightState"] {
	case "inactiveOn", "activeOn", "activeDimmed":
		parsed.lit = true
	}
	kind, _ := fields["type"].(map[string]any)
	_, integrated := kind["integrated"]
	parsed.integrated = integrated && !truth(fields["external"])
	mode, _ := fields["currentMode"].(map[string]any)
	if size, _ := mode["size"].([]any); len(size) == 2 {
		parsed.width, parsed.height = number(size[0]), number(size[1])
	}
	return parsed
}

func truth(value any) bool {
	switch value := value.(type) {
	case bool:
		return value
	case int64:
		return value != 0
	case uint64:
		return value != 0
	}
	return false
}

func number(value any) int {
	switch value := value.(type) {
	case float64:
		return int(value)
	case int64:
		return int(value)
	case uint64:
		return int(value)
	}
	return 0
}
