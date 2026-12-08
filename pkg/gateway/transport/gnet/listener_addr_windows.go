package gnet

import (
	"fmt"
	"net"
	"strconv"

	"golang.org/x/sys/windows"
)

// gnet returns a DuplicateHandle of its listening socket. Query its address
// directly so the Go runtime does not attach a second poller to that handle.
func duplicatedListenerAddr(fd int, _, address string) (string, error) {
	handle := windows.Handle(fd)
	defer windows.CloseHandle(handle)
	bound, err := windows.Getsockname(handle)
	if err != nil {
		return "", fmt.Errorf("gateway/transport/gnet: resolve listener %q: %w", address, err)
	}
	switch a := bound.(type) {
	case *windows.SockaddrInet4:
		return (&net.TCPAddr{IP: a.Addr[:], Port: a.Port}).String(), nil
	case *windows.SockaddrInet6:
		zone := ""
		if a.ZoneId != 0 {
			zone = strconv.FormatUint(uint64(a.ZoneId), 10)
			if iface, err := net.InterfaceByIndex(int(a.ZoneId)); err == nil {
				zone = iface.Name
			}
		}
		return (&net.TCPAddr{IP: a.Addr[:], Port: a.Port, Zone: zone}).String(), nil
	default:
		return "", fmt.Errorf("gateway/transport/gnet: listener %q returned unsupported socket address %T", address, bound)
	}
}
