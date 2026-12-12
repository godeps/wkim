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

	"github.com/godeps/wkim/internal/runtime/online"
	authority "github.com/godeps/wkim/internal/runtime/presence"
	"github.com/godeps/wkim/internal/usecase/presence"
	"github.com/godeps/wkim/pkg/cluster"
	"github.com/godeps/wkim/pkg/dataformat"
	"github.com/godeps/wkim/pkg/gateway"
	"github.com/godeps/wkim/pkg/protocol/codec"
	"github.com/godeps/wkim/pkg/protocol/frame"
	"github.com/godeps/wkim/pkg/protocol/wkprotoenc"
	"golang.org/x/net/websocket"
)

func TestNativeSameUIDIdleSiblingDoesNotBlockDelivery(t *testing.T) {
	testNativeSameUIDPresence(t, false)
}

func TestNativeIdleCleanupAllowsSameUIDReconnect(t *testing.T) {
	testNativeSameUIDPresence(t, true)
}

func testNativeSameUIDPresence(t *testing.T, observeRealExpiry bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	const uid = "fixture-native-user"
	ttl := 90 * time.Second
	if observeRealExpiry {
		ttl = 6 * time.Second
	}
	cfg := Config{
		NodeID: 1, DataDir: filepath.Join(t.TempDir(), "data"),
		Cluster:  cluster.Config{ListenAddr: addr, Control: cluster.ControlConfig{ClusterID: "fixture-presence", Role: cluster.ControlRoleVoter, Voters: []cluster.ControlVoter{{NodeID: 1, Addr: addr}}, AllowBootstrap: true}, Slots: cluster.SlotConfig{InitialSlotCount: 4, HashSlotCount: 256, ReplicaCount: 1}, Channel: cluster.ChannelConfig{ReplicaCount: 1}, Timeouts: cluster.TimeoutConfig{Start: 25 * time.Second, Stop: 10 * time.Second}},
		Gateway:  GatewayConfig{TokenAuthOn: true, Listeners: []gateway.ListenerOptions{{Name: "test-ws", Network: "websocket", Address: "127.0.0.1:0", Transport: "gnet", Protocol: "wkproto"}}},
		Presence: PresenceConfig{RouteTTL: ttl, TouchFlushInterval: 100 * time.Millisecond},
		Delivery: DeliveryConfig{Enabled: true}, Log: LogConfig{Level: "warn"},
	}
	cfg.Plugin.SetEnableExplicit(true)
	a, err := NewWithContext(ctx, cfg, WithBuildIdentity(dataformat.Build{Program: "wukongim", Version: "v3.1.0", Commit: "4b68a2092ee347ab24a0df7ba5557e2e7d78dd7f", BuildSource: "source"}), WithAssistantGateway(AssistantGateway{PrivateAPI: true}))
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
	dial := func(device, token string) (*websocket.Conn, [32]byte, *frame.ConnackPacket) {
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
		send(ws, &frame.ConnectPacket{Version: 5, ClientKey: wkprotoenc.EncodePublicKey(pub), DeviceFlag: frame.WEB, DeviceID: device, UID: uid, Token: token, ClientTimestamp: time.Now().UnixMilli()})
		ack, ok := read(ws).(*frame.ConnackPacket)
		if !ok {
			t.Fatal("missing CONNACK")
		}
		return ws, priv, ack
	}
	connect := func(device string) (*websocket.Conn, wkprotoenc.SessionKeys) {
		t.Helper()
		ws, priv, ack := dial(device, "fixture-token")
		if ack.ReasonCode != frame.ReasonSuccess {
			t.Fatalf("connect: %+v", ack)
		}
		keys, e := wkprotoenc.DeriveClientSession(priv, ack.ServerKey, ack.Salt)
		if e != nil {
			t.Fatal(e)
		}
		return ws, keys
	}
	old, _ := connect("old-device")
	defer old.Close()
	time.Sleep(1200 * time.Millisecond)
	fresh, keys := connect("fresh-device")
	defer fresh.Close()
	send(fresh, &frame.PingPacket{})
	if _, ok := read(fresh).(*frame.PongPacket); !ok {
		t.Fatal("fresh heartbeat lost")
	}
	target, err := a.presenceAuthorityClient.ResolveRouteTarget(uid)
	if err != nil {
		t.Fatal(err)
	}
	groups := []presence.EndpointLookupGroup{{Target: target, UIDs: []string{uid}}}
	lookup := func() presence.EndpointLookupResult {
		return a.presenceAuthorityClient.EndpointsByTargetsOnce(ctx, groups, false)[0]
	}
	got := lookup()
	if got.Err != nil || len(got.Routes) != 2 {
		t.Fatalf("two routes required: %+v", got)
	}
	var oldRoute, freshRoute presence.Route
	for _, r := range got.Routes {
		switch r.DeviceID {
		case "old-device":
			oldRoute = r
		case "fresh-device":
			freshRoute = r
		}
	}
	if oldRoute.SessionID == 0 || freshRoute.SessionID == 0 || freshRoute.LastSeenUnix <= oldRoute.LastSeenUnix {
		t.Fatalf("distinct activity required: %+v", got.Routes)
	}
	if observeRealExpiry {
		// Keep a sibling healthy and let the authority's actual expiry worker
		// cross the old socket's TTL. An idle old socket must be removed at its
		// owner, so registration never needs to declare a suspect offline.
		until := time.Unix(oldRoute.LastSeenUnix, 0).Add(ttl + 500*time.Millisecond)
		for time.Now().Before(until) {
			send(fresh, &frame.PingPacket{})
			if _, ok := read(fresh).(*frame.PongPacket); !ok {
				t.Fatal("fresh socket did not survive heartbeats")
			}
			time.Sleep(200 * time.Millisecond)
		}
		reconnected, _ := connect("after-idle-device")
		defer reconnected.Close()
		if _, ok := a.online.LocalSession(oldRoute.SessionID); ok {
			t.Fatal("idle socket still has an owner registration")
		}
		if got := lookup(); got.Err != nil || len(got.Routes) != 2 {
			t.Fatalf("two live routes after reconnect: %+v", got)
		}
		for i := 0; i < 32; i++ {
			peer, _ := connect(fmt.Sprintf("reconnect-%d", i))
			peer.Close()
		}

		return
	}
	// Advance only the directory expiry clock to the exact historical 91s
	// boundary. Both authenticated sockets remain real and open.
	if n := a.presenceDirectory.ExpireRoutes(time.Unix(oldRoute.LastSeenUnix+91, 0), 90*time.Second); n != 1 {
		t.Fatalf("expired=%d want 1", n)
	}
	if s, ok := a.online.LocalSession(oldRoute.SessionID); !ok || s.State != online.RouteStateActive {
		t.Fatal("old socket must still be active at gateway")
	}
	got = lookup()
	if !authority.IsConfirmedPartial(got.Err) || len(got.Routes) != 1 || got.Routes[0].SessionID != freshRoute.SessionID {
		t.Fatalf("unexpected partial proof: %+v", got)
	}
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("same-uid-fixture-%d", i)
		w := post("/message/send", map[string]any{"from_uid": "fixture-bot", "channel_id": uid, "channel_type": 1, "client_msg_no": id, "payload": []byte(id)})
		var receipt struct {
			Reason    uint8  `json:"reason"`
			MessageID int64  `json:"message_id"`
			Seq       uint64 `json:"message_seq"`
		}
		if e := json.Unmarshal(w.Body.Bytes(), &receipt); e != nil || receipt.Reason != 1 || receipt.Seq == 0 {
			t.Fatalf("commit: %s %v", w.Body.String(), e)
		}
		f := read(fresh)
		r, ok := f.(*frame.RecvPacket)
		if !ok || r.MessageSeq != receipt.Seq || r.MessageID != receipt.MessageID || r.ClientMsgNo != id {
			t.Fatalf("wrong or duplicate RECV: %+v", f)
		}
		plain, e := wkprotoenc.DecryptPayload(r.Payload, keys)
		if e != nil || string(plain) != id {
			t.Fatalf("decrypt: %v", e)
		}
		send(fresh, &frame.RecvackPacket{MessageID: r.MessageID, MessageSeq: r.MessageSeq})
	}
	t.Log("3 durable commits received exact native RECV on healthy socket while old same-UID socket remained suspect")
	rejected, _, ack := dial("blocked-device", "fixture-token")
	rejected.Close()
	if ack.ReasonCode != frame.ReasonSystemError {
		t.Fatalf("strict registration did not reject unresolved sibling: reason %d", ack.ReasonCode)
	}
	old.Close()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got = lookup()
		if got.Err == nil && len(got.Routes) == 1 && got.Routes[0].SessionID == freshRoute.SessionID {
			invalid, _, ack := dial("invalid-device", "wrong-token")
			invalid.Close()
			if ack.ReasonCode == frame.ReasonSuccess {
				t.Fatal("invalid credentials registered after recovery")
			}
			reconnected, _ := connect("reconnected-device")
			defer reconnected.Close()
			send(reconnected, &frame.PingPacket{})
			if _, ok := read(reconnected).(*frame.PongPacket); !ok {
				t.Fatal("reconnected socket did not become active")
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("strict proof did not recover after actual old socket close: %+v", got)
}
