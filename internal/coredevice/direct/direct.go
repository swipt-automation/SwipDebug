package direct

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	E "github.com/sagernet/sing/common/exceptions"

	"golang.org/x/sys/unix"
)

const attemptTimeout = 600 * time.Millisecond

// Dialer reaches TCP services on the same device through a local IPv4
// interface instead of a loopback VPN.
type Dialer struct {
	access sync.Mutex
	source netip.Addr
}

func (d *Dialer) preferred() netip.Addr {
	d.access.Lock()
	defer d.access.Unlock()
	return d.source
}

func (d *Dialer) setPreferred(source netip.Addr) {
	d.access.Lock()
	d.source = source
	d.access.Unlock()
}

// candidates returns the locally deliverable IPv4 interface addresses that
// lockdownd accepts as peers. It follows zhosix/ldprobe 8516a4e,
// poc/LDProbe/ProbeApp.swift: non-loopback, non-point-to-point, non-tunnel
// and non-cellular interfaces.
func candidates() []netip.Addr {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	type candidate struct {
		address netip.Addr
		name    string
		rank    int
	}
	var found []candidate
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		name := iface.Name
		if strings.HasPrefix(name, "pdp") || strings.HasPrefix(name, "utun") || strings.HasPrefix(name, "ipsec") {
			continue
		}
		rank := 2
		switch {
		case name == "en0":
			rank = 0
		case strings.HasPrefix(name, "bridge"):
			rank = 1
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, raw := range addresses {
			var address netip.Addr
			switch value := raw.(type) {
			case *net.IPNet:
				address, _ = netip.AddrFromSlice(value.IP)
			case *net.IPAddr:
				address, _ = netip.AddrFromSlice(value.IP)
			}
			address = address.Unmap()
			if !address.IsValid() || !address.Is4() || address.IsLoopback() || address.IsLinkLocalUnicast() ||
				address.IsMulticast() || address.IsUnspecified() {
				continue
			}
			if address == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
				continue
			}
			found = append(found, candidate{address: address, name: name, rank: rank})
		}
	}
	slices.SortStableFunc(found, func(left, right candidate) int {
		if result := cmp.Compare(left.rank, right.rank); result != 0 {
			return result
		}
		if result := strings.Compare(left.name, right.name); result != 0 {
			return result
		}
		return left.address.Compare(right.address)
	})
	var result []netip.Addr
	for _, item := range found {
		if slices.Contains(result, item.address) {
			continue
		}
		result = append(result, item.address)
	}
	return result
}

func (d *Dialer) orderedCandidates() []netip.Addr {
	ordered := candidates()
	preferred := d.preferred()
	if !preferred.IsValid() {
		return ordered
	}
	if index := slices.Index(ordered, preferred); index > 0 {
		ordered = slices.Insert(slices.Delete(ordered, index, index+1), 0, preferred)
	}
	return ordered
}

// Dial connects to a lockdownd service. The socket is a dual-stack IPv6
// socket delivering to an IPv4-mapped local interface address, bound to lo0,
// which bypasses the sandbox's local port-62078 rule while lockdownd sees the
// local interface address as the peer.
func (d *Dialer) Dial(ctx context.Context, port uint16) (net.Conn, error) {
	sources := d.orderedCandidates()
	if len(sources) == 0 {
		return nil, E.New("direct: no locally deliverable IPv4 interface")
	}
	lo0, err := loopbackIndex()
	if err != nil {
		return nil, err
	}
	var failures []error
	for _, source := range sources {
		attemptCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		conn, err := dialMapped(attemptCtx, lo0, source, port)
		cancel()
		if err == nil {
			d.setPreferred(source)
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		failures = append(failures, E.Cause(err, "direct: ", source, ":", port))
	}
	return nil, E.Errors(failures...)
}

// Reachable checks whether the interface chosen for the active connection is
// still present.
func (d *Dialer) Reachable(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	source := d.preferred()
	if !source.IsValid() {
		return E.New("direct: no active local interface")
	}
	if !slices.Contains(candidates(), source) {
		return E.New("direct: the interface with ", source, " is gone")
	}
	return nil
}

func dialMapped(ctx context.Context, lo0 int, source netip.Addr, port uint16) (net.Conn, error) {
	fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_STREAM, 0)
	if err != nil {
		return nil, os.NewSyscallError("socket", err)
	}
	open := true
	defer func() {
		if open {
			unix.Close(fd)
		}
	}()
	if err = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_NOSIGPIPE, 1); err != nil {
		return nil, os.NewSyscallError("setsockopt", err)
	}
	if err = unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 0); err != nil {
		return nil, os.NewSyscallError("setsockopt", err)
	}
	if err = unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF, lo0); err != nil {
		return nil, os.NewSyscallError("setsockopt", err)
	}
	if err = unix.SetNonblock(fd, true); err != nil {
		return nil, os.NewSyscallError("setnonblock", err)
	}
	address := &unix.SockaddrInet6{Port: int(port)}
	address.Addr[10] = 0xff
	address.Addr[11] = 0xff
	copy(address.Addr[12:], source.AsSlice())
	err = unix.Connect(fd, address)
	if err != nil && !errors.Is(err, unix.EINPROGRESS) {
		return nil, os.NewSyscallError("connect", err)
	}
	if errors.Is(err, unix.EINPROGRESS) {
		if err = waitConnect(ctx, fd); err != nil {
			return nil, err
		}
	}
	socketErr, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR)
	if err != nil {
		return nil, os.NewSyscallError("getsockopt", err)
	}
	if socketErr != 0 {
		return nil, os.NewSyscallError("connect", unix.Errno(socketErr))
	}
	file := os.NewFile(uintptr(fd), "direct-socket")
	open = false
	conn, err := net.FileConn(file)
	_ = file.Close()
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func waitConnect(ctx context.Context, fd int) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		wait := 100 * time.Millisecond
		if deadline, ok := ctx.Deadline(); ok {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return context.DeadlineExceeded
			}
			if remaining < wait {
				wait = remaining
			}
		}
		polled := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
		count, err := unix.Poll(polled, int(wait/time.Millisecond))
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return os.NewSyscallError("poll", err)
		}
		if count > 0 && polled[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLOUT) != 0 {
			return nil
		}
	}
}

func loopbackIndex() (int, error) {
	iface, err := net.InterfaceByName("lo0")
	if err != nil {
		return 0, E.Cause(err, "direct: find lo0")
	}
	return iface.Index, nil
}
