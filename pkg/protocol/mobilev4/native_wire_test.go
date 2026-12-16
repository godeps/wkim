package mobilev4

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func TestNativeFrameBoundaries(t *testing.T) {
	// Wire-format fixtures independent of WKim's encoder.
	first := []byte{0x10, 3, 4, 0, 0}
	second := []byte{0x30, 0x80, 0x01}
	second = append(second, bytes.Repeat([]byte{0x5a}, 128)...)
	all := append(append(append([]byte{}, first...), 0x70), second...)
	r := bufio.NewReaderSize(bytes.NewReader(all), 16)
	for i, want := range [][]byte{first, {0x70}, second} {
		got, err := readNativeFrame(r, maxNativeInboundFrame)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("frame %d: got %x, err %v", i, got, err)
		}
	}
	if _, err := readNativeFrame(r, maxNativeInboundFrame); !errors.Is(err, io.EOF) {
		t.Fatalf("EOF: %v", err)
	}
}

func TestNativeFrameRejected(t *testing.T) {
	for _, tc := range []struct {
		name  string
		raw   []byte
		limit int
		want  error
	}{
		{"unknown", []byte{0, 0}, 16, errNativeFrameLength},
		{"overlong", []byte{0x10, 0x80, 0}, 16, errNativeFrameLength},
		{"continuation", []byte{0x10, 0x80, 0x80, 0x80, 0x80, 0}, 16, errNativeFrameLength},
		{"too large", []byte{0x30, 0x80, 0x01}, 64, errNativeFrameLength},
		{"truncated body", []byte{0x10, 2, 1}, 16, io.ErrUnexpectedEOF},
		{"truncated length", []byte{0x10, 0x80}, 16, io.EOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := readNativeFrame(bufio.NewReader(bytes.NewReader(tc.raw)), tc.limit); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNativeWireFragmentedTCP(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	_ = server.SetDeadline(time.Now().Add(time.Second))
	_ = client.SetDeadline(time.Now().Add(time.Second))
	wire := newNativeWire(server)
	done := make(chan error, 1)
	go func() {
		for _, part := range [][]byte{{0x10}, {3, 4}, {0, 0, 0x70}} {
			if _, err := client.Write(part); err != nil {
				done <- err
				return
			}
		}
		buf := make([]byte, 1)
		_, err := io.ReadFull(client, buf)
		if err == nil && !bytes.Equal(buf, []byte{0x80}) {
			err = errors.New("unexpected PONG")
		}
		done <- err
	}()
	for _, want := range [][]byte{{0x10, 3, 4, 0, 0}, {0x70}} {
		got, err := wire.receive()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("got %x, err %v", got, err)
		}
	}
	if err := wire.send([]byte{0x80}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
