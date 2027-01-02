package macpair

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	"github.com/swipt-automation/libcoredevice/lockdown"
	"github.com/swipt-automation/libcoredevice/ondevice"
	"github.com/swipt-automation/libcoredevice/usbmuxd"

	"golang.org/x/crypto/ssh"
	"howett.net/plist"
)

const (
	sshDialTimeout      = 15 * time.Second
	sshCommandTimeout   = 15 * time.Second
	localProbeTimeout   = 3 * time.Second
	validateTimeout     = 5 * time.Second
	usbAttachTimeout    = 5 * time.Second
	usbSetTimeout       = 15 * time.Second
	fileScanLimit       = 64
	usbMuxSocketAddress = "/var/run/usbmuxd"
)

const plainScanScript = `for d in "$HOME/.pymobiledevice3" "$HOME/.local/share/pymobiledevice3" "$HOME/Documents/Pairings" "$HOME/Library/Containers/com.osy86.Jitterbug/Data/Documents/Pairings" "$HOME" "$HOME/Desktop" "$HOME/Downloads" "$HOME/Documents"; do for f in "$d"/*.plist "$d"/*.mobiledevicepairing; do [ -f "$f" ] || continue; set -- $(wc -c < "$f"); printf "%s\t%s\n" "$1" "$f"; /bin/cat "$f"; done; done`

type Options struct {
	Host          string
	Port          uint16
	Username      string
	Password      string
	DeviceUDID    string
	PairingRecord []byte
	Logger        logger.ContextLogger
}

type candidate struct {
	udid   string
	record *lockdown.PairRecord
	data   []byte
}

func ProbeLocal(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, localProbeTimeout)
	defer cancel()
	err := lockdown.NewClient(lockdown.Options{ClientName: "swipdebug", Dial: new(ondevice.InterfaceDialer).Dial}).Probe(ctx)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, io.EOF) {
		return false, nil
	}
	return false, err
}

func TryEnableAndFetchUSB(ctx context.Context, options Options) ([]byte, error) {
	mac, err := dialMac(ctx, options)
	if err != nil {
		return nil, err
	}
	defer mac.close()

	usbClient := usbmuxd.NewClient(usbmuxd.Options{ClientName: "swipdebug", Dial: mac.usbMuxDial})
	listCtx, cancelList := context.WithTimeout(ctx, 3*time.Second)
	devices, listErr := usbClient.ListDevices(listCtx)
	cancelList()
	if listErr != nil {
		return nil, nil
	}
	usbDevices := slices.DeleteFunc(devices, func(d usbmuxd.Device) bool {
		return d.ID == 0 || !strings.EqualFold(d.Connection, "USB")
	})
	if len(usbDevices) == 0 {
		return nil, nil
	}
	data, err := enableUSBDevices(ctx, mac, usbClient, usbDevices, options, nil)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, nil
	}
	return data, nil
}

func Fetch(ctx context.Context, options Options) ([]byte, error) {
	mac, err := dialMac(ctx, options)
	if err != nil {
		return nil, err
	}
	defer mac.close()

	usbClient := usbmuxd.NewClient(usbmuxd.Options{ClientName: "swipdebug", Dial: mac.usbMuxDial})

	var candidateUDIDs []string
	addUDID := func(udid string) {
		if udid != "" && !slices.Contains(candidateUDIDs, udid) {
			candidateUDIDs = append(candidateUDIDs, udid)
		}
	}
	addUDID(options.DeviceUDID)

	devices, listErr := usbClient.ListDevices(ctx)
	for _, device := range devices {
		addUDID(device.UDID)
	}

	var (
		candidates     []candidate
		seenHosts      = make(map[string]bool)
		lookupFailures = []error{listErr}
	)
	addCandidate := func(data []byte, udid string) {
		record, parseErr := lockdown.ParsePairRecord(data)
		if parseErr != nil || seenHosts[record.HostID] {
			return
		}
		seenHosts[record.HostID] = true
		if record.UDID != "" {
			udid = record.UDID
		}
		candidates = append(candidates, candidate{udid: udid, record: record, data: data})
		addUDID(record.UDID)
	}

	scanPlainRecords(ctx, mac, addCandidate)

	for _, udid := range candidateUDIDs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		data, readErr := usbClient.ReadPairRecord(ctx, udid)
		if readErr != nil {
			lookupFailures = append(lookupFailures, readErr)
			continue
		}
		addCandidate(data, udid)
	}

	if len(candidates) == 0 {
		return nil, E.Errors(append(lookupFailures, E.New("no lockdown pairing record found on the Mac"))...)
	}

	slices.SortStableFunc(candidates, func(a, b candidate) int {
		switch {
		case a.udid == options.DeviceUDID && b.udid != options.DeviceUDID:
			return -1
		case a.udid != options.DeviceUDID && b.udid == options.DeviceUDID:
			return 1
		default:
			return 0
		}
	})

	dialer := new(ondevice.InterfaceDialer)
	var failures []error
	seenFailures := make(map[string]bool)
	for _, item := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if data, err := validateCandidate(ctx, dialer, item, options.Logger); err == nil {
			return data, nil
		} else if message := err.Error(); !seenFailures[message] {
			seenFailures[message] = true
			failures = append(failures, err)
		}
	}
	return nil, E.Errors(failures...)
}

func validateCandidate(ctx context.Context, dialer *ondevice.InterfaceDialer, item candidate, log logger.ContextLogger) ([]byte, error) {
	vctx, vcancel := context.WithTimeout(ctx, validateTimeout)
	defer vcancel()
	hb, err := lockdown.NewClient(lockdown.Options{
		ClientName: "swipdebug",
		Dial:       dialer.Dial,
		Record:     item.record,
		Logger:     log,
	}).StartHeartbeat(vctx)
	if err != nil {
		return nil, err
	}
	_ = hb.Close()
	return finishRecord(item)
}

func finishRecord(item candidate) ([]byte, error) {
	var fields map[string]any
	if _, err := plist.Unmarshal(item.data, &fields); err != nil {
		return nil, E.Cause(err, "read pair record")
	}
	udid := cmp.Or(item.udid, item.record.UDID)
	if udid != "" {
		fields["UDID"] = udid
	}
	data, err := plist.Marshal(fields, plist.XMLFormat)
	if err != nil {
		return nil, E.Cause(err, "encode pair record")
	}
	return data, nil
}

func EnableAndFetchUSB(ctx context.Context, options Options) ([]byte, error) {
	var imported *lockdown.PairRecord
	if len(options.PairingRecord) > 0 {
		var err error
		imported, err = lockdown.ParsePairRecord(options.PairingRecord)
		if err != nil {
			return nil, err
		}
		if options.DeviceUDID == "" {
			options.DeviceUDID = imported.UDID
		}
	}

	mac, err := dialMac(ctx, options)
	if err != nil {
		return nil, err
	}
	defer mac.close()

	usbClient := usbmuxd.NewClient(usbmuxd.Options{ClientName: "swipdebug", Dial: mac.usbMuxDial})
	var usbDevices []usbmuxd.Device
	attachDeadline := time.Now().Add(usbAttachTimeout)
	for len(usbDevices) == 0 {
		listCtx, cancelList := context.WithTimeout(ctx, 3*time.Second)
		devices, listErr := usbClient.ListDevices(listCtx)
		cancelList()
		if listErr == nil {
			usbDevices = slices.DeleteFunc(devices, func(d usbmuxd.Device) bool {
				return d.ID == 0 || !strings.EqualFold(d.Connection, "USB")
			})
		}
		if len(usbDevices) > 0 {
			break
		}
		if time.Now().After(attachDeadline) || ctx.Err() != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, E.New("device was not connected to the Mac over USB")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}

	return enableUSBDevices(ctx, mac, usbClient, usbDevices, options, imported)
}

func enableUSBDevices(ctx context.Context, mac *remoteMac, usbClient *usbmuxd.Client, usbDevices []usbmuxd.Device, options Options, imported *lockdown.PairRecord) ([]byte, error) {
	slices.SortStableFunc(usbDevices, func(a, b usbmuxd.Device) int {
		switch {
		case a.UDID == options.DeviceUDID && b.UDID != options.DeviceUDID:
			return -1
		case a.UDID != options.DeviceUDID && b.UDID == options.DeviceUDID:
			return 1
		default:
			return 0
		}
	})

	var (
		failures     []error
		seenFailures = make(map[string]bool)
	)
	recordFailure := func(err error) {
		if message := err.Error(); !seenFailures[message] {
			seenFailures[message] = true
			failures = append(failures, err)
		}
	}

	var (
		scanned      bool
		plainRecords []candidate
	)
	dialer := new(ondevice.InterfaceDialer)
	for _, device := range usbDevices {
		var records []candidate
		if imported != nil {
			if imported.UDID != "" && imported.UDID != device.UDID {
				continue
			}
			records = append(records, candidate{udid: device.UDID, record: imported, data: options.PairingRecord})
		} else if data, readErr := usbClient.ReadPairRecord(ctx, device.UDID); readErr == nil && len(data) > 0 {
			if record, parseErr := lockdown.ParsePairRecord(data); parseErr == nil {
				records = append(records, candidate{udid: device.UDID, record: record, data: data})
			}
		} else {
			if !scanned {
				scanned = true
				scanPlainRecords(ctx, mac, func(data []byte, _ string) {
					if record, parseErr := lockdown.ParsePairRecord(data); parseErr == nil {
						plainRecords = append(plainRecords, candidate{udid: record.UDID, record: record, data: data})
					}
				})
			}
			for _, plain := range plainRecords {
				if plain.record.UDID == "" || plain.record.UDID == device.UDID {
					records = append(records, plain)
				}
			}
		}
		for _, item := range records {
			record := *item.record
			record.UDID = device.UDID
			item.record = &record

			setCtx, cancelSet := context.WithTimeout(ctx, usbSetTimeout)
			setErr := lockdown.NewClient(lockdown.Options{
				ClientName: "swipdebug",
				Dial: func(cctx context.Context, port uint16) (net.Conn, error) {
					return usbClient.Dial(cctx, device.ID, port)
				},
				Record: &record,
				Logger: options.Logger,
			}).SetValue(setCtx, "com.apple.mobile.wireless_lockdown", "EnableWifiConnections", true)
			cancelSet()
			if setErr != nil {
				recordFailure(setErr)
				continue
			}
			if data, vErr := validateCandidate(ctx, dialer, item, options.Logger); vErr == nil {
				return data, nil
			} else {
				recordFailure(vErr)
			}
		}
	}
	if len(failures) == 0 {
		if imported != nil {
			return nil, E.New("the pairing file does not match the USB-connected device")
		}
		return nil, E.New("no pairing record on the Mac matched the USB-connected device")
	}
	return nil, E.Errors(failures...)
}

func scanPlainRecords(ctx context.Context, mac *remoteMac, add func([]byte, string)) {
	out, err := mac.run(ctx, "/bin/sh -c '"+plainScanScript+"'", sshCommandTimeout)
	if err != nil || len(out) == 0 {
		return
	}
	reader := bufio.NewReader(bytes.NewReader(out))
	for count := 0; count < fileScanLimit && ctx.Err() == nil; count++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		sizeStr, name, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		if !ok {
			return
		}
		size, convErr := strconv.Atoi(strings.TrimSpace(sizeStr))
		if convErr != nil || size <= 0 || size > 16<<20 {
			return
		}
		data := make([]byte, size)
		if _, err = io.ReadFull(reader, data); err != nil {
			return
		}
		if strings.HasPrefix(path.Base(name), "remote_") {
			continue
		}
		add(data, "")
	}
}

type remoteMac struct {
	client *ssh.Client
	conn   net.Conn
}

func dialMac(ctx context.Context, options Options) (*remoteMac, error) {
	port := cmp.Or(options.Port, 22)
	address := net.JoinHostPort(strings.Trim(options.Host, "[]"), strconv.Itoa(int(port)))
	dialCtx, cancel := context.WithTimeout(ctx, sshDialTimeout)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(dialCtx, "tcp", address)
	if err != nil {
		return nil, E.Cause(err, "connect to Mac")
	}
	_ = conn.SetDeadline(time.Now().Add(sshDialTimeout))
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, address, &ssh.ClientConfig{
		User: options.Username,
		Auth: []ssh.AuthMethod{
			ssh.Password(options.Password),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = options.Password
				}
				return answers, nil
			}),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, E.Cause(err, "authenticate to Mac")
	}
	_ = conn.SetDeadline(time.Time{})
	return &remoteMac{client: ssh.NewClient(sshConn, chans, reqs), conn: conn}, nil
}

func (m *remoteMac) close() {
	_ = m.client.Close()
	_ = m.conn.Close()
}

func (m *remoteMac) run(ctx context.Context, command string, timeout time.Duration) ([]byte, error) {
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	session, err := m.client.NewSession()
	if err != nil {
		return nil, E.Cause(err, "open SSH session")
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err = session.Start(command); err != nil {
		return nil, E.Cause(err, "start remote command")
	}
	done := make(chan error, 1)
	go func() {
		done <- session.Wait()
	}()
	select {
	case err = <-done:
	case <-commandCtx.Done():
		_ = session.Close()
		<-done
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, context.DeadlineExceeded
	}
	if err != nil {
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return nil, E.Cause(err, message)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

func (m *remoteMac) usbMuxDial(ctx context.Context) (net.Conn, error) {
	return m.client.DialContext(ctx, "unix", usbMuxSocketAddress)
}
