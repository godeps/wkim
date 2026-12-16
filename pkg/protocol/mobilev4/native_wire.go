package mobilev4

import (
	"bufio"
	"errors"
	"io"
	"net"
)

// Native clients use a byte stream, unlike the existing WebSocket client.
// One non-heartbeat frame starts with a fixed header and a base-128
// remaining-length field (at most four bytes). PING/PONG are single bytes.
const maxNativeInboundFrame = 64 << 10

var errNativeFrameLength = errors.New("invalid native IM frame length")

type nativeWire struct {
	net.Conn
	reader *bufio.Reader
}

func newNativeWire(conn net.Conn) *nativeWire {
	return &nativeWire{Conn: conn, reader: bufio.NewReader(conn)}
}

// receive reads one complete native packet without losing bytes belonging to
// subsequent packets. It rejects invalid lengths before allocating a body.
func (w *nativeWire) receive() ([]byte, error) {
	return readNativeFrame(w.reader, maxNativeInboundFrame)
}

func readNativeFrame(r *bufio.Reader, limit int) ([]byte, error) {
	header, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	typ := header >> 4
	if typ == 7 || typ == 8 {
		return []byte{header}, nil
	}
	if typ == 0 || limit < 2 {
		return nil, errNativeFrameLength
	}
	var prefix [5]byte
	prefix[0] = header
	var length uint32
	for i := 0; i < 4; i++ {
		b, e := r.ReadByte()
		if e != nil {
			return nil, e
		}
		prefix[i+1] = b
		length |= uint32(b&0x7f) << (7 * i)
		if b&0x80 != 0 {
			continue
		}
		// Reject overlong encodings and enforce the limit on the whole frame.
		if (i > 0 && b == 0) || uint64(length)+uint64(i+2) > uint64(limit) {
			return nil, errNativeFrameLength
		}
		raw := make([]byte, i+2+int(length))
		copy(raw, prefix[:i+2])
		if _, err := io.ReadFull(r, raw[i+2:]); err != nil {
			return nil, err
		}
		return raw, nil
	}
	return nil, errNativeFrameLength
}

func (w *nativeWire) send(raw []byte) error {
	for len(raw) != 0 {
		n, err := w.Write(raw)
		if err != nil {
			return err
		}
		if n <= 0 || n > len(raw) {
			return io.ErrShortWrite
		}
		raw = raw[n:]
	}
	return nil
}
