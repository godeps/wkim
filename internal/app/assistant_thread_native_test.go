package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/godeps/wkim/pkg/cluster"
	"github.com/godeps/wkim/pkg/dataformat"
	"github.com/godeps/wkim/pkg/gateway"
	"github.com/godeps/wkim/pkg/protocol/channelid"
	"github.com/godeps/wkim/pkg/protocol/codec"
	"github.com/godeps/wkim/pkg/protocol/frame"
	"github.com/godeps/wkim/pkg/protocol/wkprotoenc"
	"golang.org/x/net/websocket"
	"sync/atomic"
)

func TestNativeTypedThreadGateway(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	const uid = "fixture-native-user"
	const bot = "fixture-native-bot"
	allowed := map[string]bool{}
	var active atomic.Bool
	active.Store(true)
	var commits, legacy, acquires, releases atomic.Int64
	policy := AssistantGateway{PrivateAPI: true, AuthorizeSession: func(_ context.Context, u, token string) bool {
		return active.Load() && u == uid && token == "fixture-token"
	}, AllowChannel: func(_ context.Context, u, ch string, k uint8, n string, p []byte) bool {
		return u == uid && k == frame.ChannelTypeThread && allowed[ch]
	}, AcquireChannelSession: func(_ context.Context, u, token, ch string, k uint8, n string, p []byte) (func(), bool) {
		if !active.Load() || u != uid || token != "fixture-token" || k != frame.ChannelTypeThread || !allowed[ch] {
			return nil, false
		}
		acquires.Add(1)
		return func() { releases.Add(1) }, true
	}, Committed: func(string) { legacy.Add(1) }, CommittedSequence: func(string, uint64) { legacy.Add(1) }, CommittedChannel: func(u, ch string, k uint8, seq uint64) {
		if u != uid || k != frame.ChannelTypeThread || !allowed[ch] || seq != 1 {
			t.Error("wrong typed commit")
		}
		commits.Add(1)
	}}
	cfg := Config{
		NodeID: 1, DataDir: filepath.Join(t.TempDir(), "data"),
		Cluster:  cluster.Config{ListenAddr: addr, Control: cluster.ControlConfig{ClusterID: "fixture-presence", Role: cluster.ControlRoleVoter, Voters: []cluster.ControlVoter{{NodeID: 1, Addr: addr}}, AllowBootstrap: true}, Slots: cluster.SlotConfig{InitialSlotCount: 4, HashSlotCount: 256, ReplicaCount: 1}, Channel: cluster.ChannelConfig{ReplicaCount: 1}, Timeouts: cluster.TimeoutConfig{Start: 25 * time.Second, Stop: 10 * time.Second}},
		Gateway:  GatewayConfig{TokenAuthOn: true, Listeners: []gateway.ListenerOptions{{Name: "test-ws", Network: "websocket", Address: "127.0.0.1:0", Transport: "gnet", Protocol: "wkproto"}}},
		Presence: PresenceConfig{RouteTTL: 90 * time.Second, TouchFlushInterval: 100 * time.Millisecond},
		Delivery: DeliveryConfig{Enabled: true}, Log: LogConfig{Level: "warn"},
	}
	cfg.Plugin.SetEnableExplicit(true)
	a, err := NewWithContext(ctx, cfg, WithBuildIdentity(dataformat.Build{Program: "wukongim", Version: "v3.1.0", Commit: "4b68a2092ee347ab24a0df7ba5557e2e7d78dd7f", BuildSource: "source"}), WithAssistantGateway(policy))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop, c := context.WithTimeout(context.Background(), 15*time.Second)
		defer c()
		if e := a.Stop(stop); e != nil {
			t.Error(e)
		}
	}()
	if err = a.Start(ctx); err != nil {
		t.Fatal(err)
	}
	post := func(path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		b, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.PrivateAPIHandler().ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	var channels []string
	for i := range 3 {
		w := post("/message/send", map[string]any{"from_uid": bot, "channel_id": uid, "channel_type": 1, "client_msg_no": fmt.Sprintf("thread-root-%d", i), "payload": []byte("root")})
		var receipt struct {
			Reason uint8  `json:"reason"`
			ID     uint64 `json:"message_id"`
		}
		if e := json.Unmarshal(w.Body.Bytes(), &receipt); e != nil || receipt.Reason != 1 || receipt.ID == 0 {
			t.Fatalf("root: %s %v", w.Body.String(), e)
		}
		canonical, e := channelid.EncodeThreadChannel(channelid.ThreadChannel{ParentChannelID: channelid.EncodePersonChannel(uid, bot), ParentChannelType: frame.ChannelTypePerson, RootMessageID: receipt.ID})
		if e != nil {
			t.Fatal(e)
		}
		if i < 2 {
			allowed[canonical] = true
		}
		channels = append(channels, channelid.ProjectThreadChannelForUser(uid, canonical))
	}
	post("/user/token", map[string]any{"uid": uid, "token": "fixture-token", "device_flag": frame.WEB, "device_level": 0})
	wire := codec.New()
	send := func(ws *websocket.Conn, f frame.Frame) {
		t.Helper()
		b, e := wire.EncodeFrame(f, 5)
		if e != nil {
			t.Fatal(e)
		}
		if e = websocket.Message.Send(ws, b); e != nil {
			t.Fatal(e)
		}
	}
	read := func(ws *websocket.Conn) frame.Frame {
		t.Helper()
		_ = ws.SetReadDeadline(time.Now().Add(8 * time.Second))
		var b []byte
		if e := websocket.Message.Receive(ws, &b); e != nil {
			t.Fatal(e)
		}
		f, n, e := wire.DecodeFrame(b, 5)
		if e != nil || n != len(b) {
			t.Fatalf("decode: %v %d/%d", e, n, len(b))
		}
		return f
	}
	connect := func(device string) (*websocket.Conn, wkprotoenc.SessionKeys) {
		t.Helper()
		ws, e := websocket.Dial("ws://"+a.GatewayListenerAddr("test-ws")+"/", "", "http://127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { ws.Close() })
		priv, pub, e := wkprotoenc.GenerateKeyPair()
		if e != nil {
			t.Fatal(e)
		}
		send(ws, &frame.ConnectPacket{Version: 5, ClientKey: wkprotoenc.EncodePublicKey(pub), DeviceFlag: frame.WEB, DeviceID: device, UID: uid, Token: "fixture-token", ClientTimestamp: time.Now().UnixMilli()})
		ack, ok := read(ws).(*frame.ConnackPacket)
		if !ok || ack.ReasonCode != frame.ReasonSuccess {
			t.Fatalf("connect: %+v", ack)
		}
		keys, e := wkprotoenc.DeriveClientSession(priv, ack.ServerKey, ack.Salt)
		if e != nil {
			t.Fatal(e)
		}
		return ws, keys
	}
	ws, keys := connect("thread-device")
	defer ws.Close()
	for i, ch := range channels {
		pkt := &frame.SendPacket{ClientSeq: uint64(i + 1), ClientMsgNo: fmt.Sprintf("thread-input-%d", i), ChannelID: ch, ChannelType: frame.ChannelTypeThread}
		pkt.Payload, err = wkprotoenc.EncryptPayload([]byte("input"), keys)
		if err != nil {
			t.Fatal(err)
		}
		pkt.MsgKey, err = wkprotoenc.SendMsgKey(pkt, keys)
		if err != nil {
			t.Fatal(err)
		}
		send(ws, pkt)
		ack, ok := read(ws).(*frame.SendackPacket)
		if !ok {
			t.Fatal("expected sendack")
		}
		if i == 2 {
			if ack.ReasonCode == frame.ReasonSuccess || ack.MessageSeq != 0 {
				t.Fatal("unregistered thread accepted")
			}
			continue
		}
		if ack.ReasonCode != frame.ReasonSuccess || ack.MessageSeq != 1 {
			t.Fatalf("thread independent ack %+v", ack)
		}
		canonical, _, e := channelid.NormalizeThreadChannelForUser(uid, ch)
		if e != nil {
			t.Fatal(e)
		}
		w := post("/message/send", map[string]any{"from_uid": bot, "channel_id": channelid.ProjectThreadChannelForUser(bot, canonical), "channel_type": frame.ChannelTypeThread, "client_msg_no": fmt.Sprintf("thread-reply-%d", i), "payload": []byte("reply")})
		var receipt struct {
			Reason uint8  `json:"reason"`
			ID     int64  `json:"message_id"`
			Seq    uint64 `json:"message_seq"`
		}
		if e = json.Unmarshal(w.Body.Bytes(), &receipt); e != nil || receipt.Reason != 1 || receipt.Seq != 2 {
			t.Fatalf("reply: %s %v", w.Body.String(), e)
		}
		got, ok := read(ws).(*frame.RecvPacket)
		if !ok || got.ChannelID != ch || got.ChannelType != frame.ChannelTypeThread || got.MessageSeq != 2 || got.MessageID != receipt.ID {
			t.Fatalf("wrong thread recv %+v", got)
		}
		plain, e := wkprotoenc.DecryptPayload(got.Payload, keys)
		if e != nil || string(plain) != "reply" {
			t.Fatalf("invalid encrypted reply %v", e)
		}
		send(ws, &frame.RecvackPacket{MessageID: got.MessageID, MessageSeq: got.MessageSeq})
	}
	deadline := time.Now().Add(time.Second)
	for releases.Load() != 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if commits.Load() != 2 || legacy.Load() != 0 || acquires.Load() != 2 || releases.Load() != 2 {
		t.Fatalf("typed callback counts %d %d %d %d", commits.Load(), legacy.Load(), acquires.Load(), releases.Load())
	}
	active.Store(false)
	pkt := &frame.SendPacket{ClientSeq: 4, ClientMsgNo: "revoked", ChannelID: channels[0], ChannelType: frame.ChannelTypeThread}
	pkt.Payload, err = wkprotoenc.EncryptPayload([]byte("revoked"), keys)
	if err != nil {
		t.Fatal(err)
	}
	pkt.MsgKey, err = wkprotoenc.SendMsgKey(pkt, keys)
	if err != nil {
		t.Fatal(err)
	}
	send(ws, pkt)
	ack, ok := read(ws).(*frame.SendackPacket)
	if !ok || ack.ReasonCode == frame.ReasonSuccess || ack.MessageSeq != 0 {
		t.Fatal("revoked session appended")
	}
	t.Log("2 encrypted native SEND/ACK/RECV/RECVACK thread sequences; unregistered and revoked sends denied")
}
