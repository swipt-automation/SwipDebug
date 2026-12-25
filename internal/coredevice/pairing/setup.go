package pairing

import (
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha512"
	"fmt"
	"slices"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/opack"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/tlv8"

	"golang.org/x/crypto/chacha20poly1305"
)

// pymobiledevice3 pairs with "000000" when the device shows no setup code
// (pymobiledevice3 9c33842, pymobiledevice3/remote/tunnel_service.py:911).
const pinlessSetupCode = "000000"

func readSetup(c *conn, state byte) (tlv8.Values, error) {
	data, err := c.readPairingData()
	if err != nil {
		return nil, err
	}
	values, err := tlv8.Decode(data)
	if err != nil {
		return nil, err
	}
	if code, failed := values.Error(); failed {
		return nil, E.New("pairing: the device reported ", tlv8.ErrorString(code))
	}
	if values.State() != state {
		return nil, E.New("pairing: expected state ", state, ", got ", values.State())
	}
	return values, nil
}

func setupCipher(key []byte) (cipher.AEAD, error) {
	// idevice uses these Pair-Setup HKDF labels for M5/M6
	// (idevice 3854a5d, idevice/src/remote_pairing/responder.rs:355-362).
	setupKey, err := hkdf.Key(sha512.New, key, []byte("Pair-Setup-Encrypt-Salt"), "Pair-Setup-Encrypt-Info", chacha20poly1305.KeySize)
	if err != nil {
		return nil, err
	}
	return chacha20poly1305.New(setupKey)
}

func identityTLV(record *Record, key []byte, hostName string) ([]byte, error) {
	signKey, err := hkdf.Key(sha512.New, key, []byte("Pair-Setup-Accessory-Sign-Salt"), "Pair-Setup-Accessory-Sign-Info", 32)
	if err != nil {
		return nil, err
	}
	signed := slices.Concat(signKey, []byte(record.Identifier), record.PublicKey)
	// Info keys and placeholder addresses match idevice PairableHost
	// (idevice 3854a5d, idevice/src/remote_pairing/responder.rs:438-447).
	// Settings lists the hosts that share a serial number as one and unpairs
	// them together (iOS 27.2 24B5110a, SecuritySettings
	// -[DeveloperModeViewController hostKeyForRecord:] and unpairDevice:).
	info, err := opack.Marshal(map[string]any{
		"altIRK":                      record.HostIRK,
		"btAddr":                      "11:22:33:44:55:66",
		"mac":                         []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66},
		"remotepairing_serial_number": record.Identifier,
		"accountID":                   record.Identifier,
		"remotepairing_udid":          "",
		"model":                       responderModel,
		"name":                        hostName,
	})
	if err != nil {
		return nil, err
	}
	return tlv8.Encode(
		tlv8.Item{Type: tlv8.TypeIdentifier, Value: []byte(record.Identifier)},
		tlv8.Item{Type: tlv8.TypePublicKey, Value: record.PublicKey},
		tlv8.Item{Type: tlv8.TypeSignature, Value: ed25519.Sign(record.PrivateKey, signed)},
		tlv8.Item{Type: tlv8.TypeInfo, Value: info},
	), nil
}

// idevice parses the decrypted identity without verifying its signature
// (idevice 3854a5d, idevice/src/remote_pairing/responder.rs:384-386;
// idevice/src/remote_pairing/peer_device.rs:115-120).
func parseDeviceIdentity(plaintext []byte, record *Record, logger logger.ContextLogger) error {
	values, err := tlv8.Decode(plaintext)
	if err != nil {
		return E.Cause(err, "decode identity")
	}
	record.DeviceIdentifier = string(values[tlv8.TypeIdentifier])
	if devicePublicKey := values[tlv8.TypePublicKey]; len(devicePublicKey) == ed25519.PublicKeySize {
		record.DevicePublicKey = devicePublicKey
	}
	if infoData := values[tlv8.TypeInfo]; len(infoData) > 0 {
		info, err := opack.Unmarshal(infoData)
		if err != nil {
			return E.Cause(err, "decode identity info")
		}
		logger.Debug("paired device info: ", fmt.Sprint(info))
		infoMap, _ := info.(map[string]any)
		record.AltIRK, _ = infoMap["altIRK"].([]byte)
		record.DeviceName, _ = infoMap["name"].(string)
		record.DeviceModel, _ = infoMap["model"].(string)
		record.DeviceUDID, _ = infoMap["remotepairing_udid"].(string)
	}
	// idevice rejects altIRK values whose length is not 16 bytes
	// (idevice 3854a5d, idevice/src/remote_pairing/peer_device.rs:47-54).
	if len(record.AltIRK) != 16 {
		return E.New("pairing: the device sent an altIRK of ", len(record.AltIRK), " bytes, expected 16")
	}
	return nil
}
