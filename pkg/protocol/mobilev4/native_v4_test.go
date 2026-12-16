package mobilev4

import (
	"bytes"
	"encoding/hex"
	"math"
	"testing"

	"github.com/godeps/wkim/pkg/protocol/codec"
	"github.com/godeps/wkim/pkg/protocol/frame"
)

func TestNativeV4StreamFixture(t *testing.T) {
	p := &frame.RecvPacket{Setting: frame.SettingStream, MsgKey: "m", FromUID: "a", ChannelID: "c", ChannelType: 13, Expire: 1, ClientMsgNo: "n", StreamNo: "s", StreamId: 0x01020304, StreamFlag: 2, MessageID: 8, MessageSeq: 9, Timestamp: 10, Payload: []byte("x")}
	legacy, err := codec.New().EncodeFrame(p, 4)
	if err != nil {
		t.Fatal(err)
	}
	got, err := mobileV4Receive(legacy)
	if err != nil {
		t.Fatal(err)
	}
	// Android WKProto.deReceivedMsg and iOS V4 both read the string,
	// 32-bit sequence, and flag in that order. This independent literal
	// also checks all fields following stream data remain aligned.
	want, err := hex.DecodeString("502b0200016d0001610001630d0000000100016e00017301020304020000000000000008000000090000000a78")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("got %x, want %x, err %v", got, want, err)
	}
	p.StreamId = math.MaxUint32 + 1
	legacy, err = codec.New().EncodeFrame(p, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = mobileV4Receive(legacy); err == nil {
		t.Fatal("64-bit sequence truncated")
	}
	p.Setting = 0
	legacy, err = codec.New().EncodeFrame(p, 4)
	if err != nil {
		t.Fatal(err)
	}
	got, err = mobileV4Receive(legacy)
	if err != nil || !bytes.Equal(got, legacy) {
		t.Fatal("ordinary V4 RECV modified")
	}
}
