package mobilev4

import (
	"errors"
	"net"
	"time"

	"github.com/godeps/wkim/pkg/protocol/codec"
	"github.com/godeps/wkim/pkg/protocol/frame"
)

// NativePeer retains the first packet and all bytes previously buffered by
// the TCP reader, so the trusted admission boundary can inspect CONNECT and
// then hand the very same stream to the permission-checking bridge.
type NativePeer struct {
	*nativeWire
	first []byte
}

func InspectNativePeer(conn net.Conn) (*NativePeer, *frame.ConnectPacket, error) {
	if conn == nil {
		return nil, nil, errors.New("native connection required")
	}
	peer := &NativePeer{nativeWire: newNativeWire(conn)}
	_ = peer.SetReadDeadline(time.Now().Add(10 * time.Second))
	raw, err := peer.receive()
	if err != nil {
		return nil, nil, err
	}
	packet, n, err := codec.New().DecodeFrame(raw, 4)
	connect, ok := packet.(*frame.ConnectPacket)
	if err != nil || !ok || n != len(raw) || connect.DeviceFlag != frame.APP || connect.Version != 4 || connect.UID == "" || connect.Token == "" || connect.DeviceID == "" {
		return nil, nil, errors.New("invalid native CONNECT")
	}
	peer.first = raw
	return peer, connect, nil
}

func (p *NativePeer) ReceiveInto(raw *[]byte) error {
	if p.first != nil {
		*raw, p.first = p.first, nil
		return nil
	}
	data, err := p.receive()
	*raw = data
	return err
}

func (p *NativePeer) Send(raw []byte) error {
	out, err := mobileV4Receive(raw)
	if err != nil {
		return err
	}
	return p.nativeWire.send(out)
}
