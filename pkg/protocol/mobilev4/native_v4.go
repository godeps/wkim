package mobilev4

import (
	"encoding/binary"
	"errors"
	"github.com/godeps/wkim/pkg/protocol/codec"
	"github.com/godeps/wkim/pkg/protocol/frame"
	"math"
)

var errUnsupportedMobileFrame = errors.New("unsupported mobile V4 frame")

// SDK V4 RECV stream sequence is a uint32 and precedes the stream flag.
// Current WKim's legacy wire layout uses flag, stream number, then uint64.
func mobileV4Receive(raw []byte) ([]byte, error) {
	if len(raw) == 0 || raw[0]>>4 != byte(frame.RECV) {
		return raw, nil
	}
	p, n, err := codec.New().DecodeFrame(raw, 4)
	r, ok := p.(*frame.RecvPacket)
	if err != nil || !ok || n != len(raw) {
		return nil, errUnsupportedMobileFrame
	}
	if !r.Setting.IsSet(frame.SettingStream) {
		return raw, nil
	}
	if r.StreamId > math.MaxUint32 || r.MessageSeq > math.MaxUint32 {
		return nil, errors.New("V4 sequence overflow")
	}
	body := []byte{byte(r.Setting)}
	for _, s := range []string{r.MsgKey, r.FromUID, r.ChannelID} {
		body = appendV4String(body, s)
	}
	body = append(body, r.ChannelType)
	body = binary.BigEndian.AppendUint32(body, r.Expire)
	body = appendV4String(body, r.ClientMsgNo)
	body = appendV4String(body, r.StreamNo)
	body = binary.BigEndian.AppendUint32(body, uint32(r.StreamId))
	body = append(body, byte(r.StreamFlag))
	body = binary.BigEndian.AppendUint64(body, uint64(r.MessageID))
	body = binary.BigEndian.AppendUint32(body, uint32(r.MessageSeq))
	body = binary.BigEndian.AppendUint32(body, uint32(r.Timestamp))
	if r.Setting.IsSet(frame.SettingTopic) {
		body = appendV4String(body, r.Topic)
	}
	body = append(body, r.Payload...)
	out := []byte{raw[0]}
	length := len(body)
	for {
		b := byte(length & 127)
		length >>= 7
		if length != 0 {
			b |= 128
		}
		out = append(out, b)
		if length == 0 {
			break
		}
	}
	return append(out, body...), nil
}
func appendV4String(b []byte, s string) []byte {
	return append(binary.BigEndian.AppendUint16(b, uint16(len(s))), s...)
}
