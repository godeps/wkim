//go:build !windows

package gnet

import (
	"fmt"
	"net"
	"os"
)

func duplicatedListenerAddr(fd int, name, address string) (string, error) {
	file := os.NewFile(uintptr(fd), name)
	if file == nil {
		return "", fmt.Errorf("gateway/transport/gnet: dup listener %q returned nil file", address)
	}
	defer file.Close()

	ln, err := net.FileListener(file)
	if err != nil {
		return "", fmt.Errorf("gateway/transport/gnet: resolve listener %q: %w", address, err)
	}
	defer ln.Close()

	if ln.Addr() == nil {
		return "", fmt.Errorf("gateway/transport/gnet: listener %q has no bound address", address)
	}
	return ln.Addr().String(), nil
}
