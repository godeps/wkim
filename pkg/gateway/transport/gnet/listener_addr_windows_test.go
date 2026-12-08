package gnet

import (
	"net"
	"testing"

	"golang.org/x/sys/windows"
)

// Match the handle returned by gnet's Windows DupListener implementation.
func TestWindowsDuplicatedListenerAddress(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	raw, err := listener.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var dup windows.Handle
	var dupErr error
	err = raw.Control(func(fd uintptr) {
		process := windows.CurrentProcess()
		dupErr = windows.DuplicateHandle(process, windows.Handle(fd), process, &dup, 0, true, windows.DUPLICATE_SAME_ACCESS)
	})
	if err != nil || dupErr != nil {
		t.Fatalf("duplicate listener: %v, %v", err, dupErr)
	}
	addr, err := duplicatedListenerAddr(int(dup), "assistant-ws", "127.0.0.1:0")
	if err != nil || addr != listener.Addr().String() {
		t.Fatalf("bound address = %q, want %v: %v", addr, listener.Addr(), err)
	}
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
