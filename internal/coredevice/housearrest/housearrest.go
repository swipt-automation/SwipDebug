package housearrest

import (
	"fmt"
	"net"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/rsd"
)

const Service = "com.apple.mobile.house_arrest"

var ErrRefused = E.New("house_arrest refused to open the container")

// VendContainer answers InstallationLookupFailed for an app without a
// validated provisioning profile, and for one signed by an enterprise
// (iOS 27.3 24C5037i, mobile_house_arrest).
//
// go-ios speaks AFC on the connection once VendContainer answers Complete,
// and calls what it reaches the full app container (go-ios 63c0d57,
// ios/house_arrest/house_arrest.go:30, 42-44, 98-100).
func VendContainer(conn net.Conn, bundleID string) error {
	return vend(conn, "VendContainer", bundleID)
}

// VendDocuments opens only Documents, of an app with UIFileSharingEnabled
// (iOS 27.3 24C5037i, mobile_house_arrest).
func VendDocuments(conn net.Conn, bundleID string) error {
	return vend(conn, "VendDocuments", bundleID)
}

func vend(conn net.Conn, command, bundleID string) error {
	plist := rsd.NewPlistConn(conn)
	err := plist.Send(map[string]any{"Command": command, "Identifier": bundleID})
	if err != nil {
		return E.Cause(err, "house_arrest: ", command, " of ", bundleID)
	}
	reply, err := plist.Receive()
	if err != nil {
		return E.Cause(err, "house_arrest: ", command, " of ", bundleID)
	}
	if reply["Status"] != "Complete" {
		return E.Extend(ErrRefused, command, " of ", bundleID, ": ", fmt.Sprint(reply["Error"]))
	}
	return nil
}
