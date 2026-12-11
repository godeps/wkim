package gateway

import (
	"context"
	"testing"

	"github.com/godeps/wkim/internal/usecase/message"
	coregateway "github.com/godeps/wkim/pkg/gateway"
	"github.com/godeps/wkim/pkg/gateway/session"
	"github.com/godeps/wkim/pkg/protocol/channelid"
	"github.com/godeps/wkim/pkg/protocol/frame"
	"github.com/godeps/wkim/pkg/protocol/wkprotoenc"
)

func TestAssistantGatewayRechecksSessionBeforeSend(t *testing.T) {
	const uid, token = "u_owner", "credential"
	active := true
	policy := AssistantGateway{
		AuthorizeSession: func(_ context.Context, from, credential string) bool {
			return active && from == uid && credential == token
		},
	}
	_, public, err := wkprotoenc.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	var ack frame.ReasonCode
	s := session.New(session.Config{ID: 1, WriteFrameFn: func(pkt frame.Frame, _ session.OutboundMeta) error {
		ack = pkt.(*frame.SendackPacket).ReasonCode
		return nil
	}})
	ctx := coregateway.Context{Session: s, RequestContext: t.Context()}
	auth := policy.Authenticate(coregateway.NewWKProtoAuthenticator(coregateway.WKProtoAuthOptions{NodeID: 7}))
	connect := &frame.ConnectPacket{UID: uid, Token: token, DeviceFlag: frame.WEB, Version: 5, ClientKey: wkprotoenc.EncodePublicKey(public)}
	result, err := auth.Authenticate(&ctx, connect)
	if err != nil || result.Connack.ReasonCode != frame.ReasonSuccess || result.Connack.NodeId != 7 {
		t.Fatalf("native session negotiation: %+v, %v", result, err)
	}
	for k, v := range result.SessionValues {
		s.SetValue(k, v)
	}
	writes := 0
	handler := New(Options{Assistant: policy, Messages: testAssistantSender(func(items []message.SendBatchItem, emit func(int, message.SendBatchItemResult) error) error {
		writes += len(items)
		return emit(0, message.SendBatchItemResult{Result: message.SendResult{Reason: message.ReasonSuccess, MessageSeq: 1}})
	})})
	send := &frame.SendPacket{ChannelType: frame.ChannelTypePerson, ChannelID: "a_" + uid}
	if err := handler.handleSend(&ctx, send); err != nil || ack != frame.ReasonSuccess || writes != 1 {
		t.Fatalf("authorized send: writes=%d ack=%d err=%v", writes, ack, err)
	}
	active = false
	if err := handler.handleSend(&ctx, send); err != nil || ack != frame.ReasonAuthFail || writes != 1 {
		t.Fatalf("revoked send: writes=%d ack=%d err=%v", writes, ack, err)
	}
	result, err = auth.Authenticate(&ctx, connect)
	if err != nil || result.Connack.ReasonCode != frame.ReasonAuthFail {
		t.Fatalf("revoked reconnect: %+v %v", result, err)
	}
}

type testAssistantSender func([]message.SendBatchItem, func(int, message.SendBatchItemResult) error) error

func (s testAssistantSender) SendBatchEach(items []message.SendBatchItem, emit func(int, message.SendBatchItemResult) error) error {
	return s(items, emit)
}

// Scope-aware policy must receive identical canonical identity at the allow,
// fenced acquisition and commit boundaries. The Person-only commit hooks
// must never receive independent thread sequence values.
func TestAssistantGatewayTypedThreadPolicy(t *testing.T) {
	const uid = "u_owner"
	const cred = "credential"
	peer, err := channelid.EncodeThreadChannel(channelid.ThreadChannel{ParentChannelID: "a_" + uid, ParentChannelType: frame.ChannelTypePerson, RootMessageID: 42})
	if err != nil {
		t.Fatal(err)
	}
	canonical, _, err := channelid.NormalizeThreadChannelForUser(uid, peer)
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(session.Config{ID: 1, WriteFrameFn: func(pkt frame.Frame, _ session.OutboundMeta) error { return nil }})
	s.SetValue(coregateway.SessionValueUID, uid)
	s.SetValue(assistantCredential, cred)
	ctx := &coregateway.Context{Session: s, RequestContext: t.Context()}
	packet := &frame.SendPacket{ChannelType: frame.ChannelTypeThread, ChannelID: peer, ClientMsgNo: "test"}
	active := true
	allow := func(_ context.Context, u, c string, k uint8, n string, p []byte) bool {
		return active && u == uid && c == canonical && k == frame.ChannelTypeThread && n == "test"
	}
	policy := AssistantGateway{
		AuthorizeSession: func(_ context.Context, u, token string) bool { return active && u == uid && token == cred },
		AllowChannel:     allow,
	}
	h := New(Options{Assistant: policy})
	if _, e := h.mapClientSend(ctx, packet, 1, nil); e == nil {
		t.Fatal("thread accepted without scoped acquire")
	}
	acquired, released, commits, legacy := 0, 0, 0, 0
	policy.AcquireChannelSession = func(_ context.Context, u, token, c string, k uint8, n string, p []byte) (func(), bool) {
		if !active || token != cred || u != uid || c != canonical || k != frame.ChannelTypeThread || n != "test" {
			return nil, false
		}
		acquired++
		return func() { released++ }, true
	}
	policy.Committed = func(string) { legacy++ }
	policy.CommittedSequence = func(string, uint64) { legacy++ }
	policy.CommittedChannel = func(u, c string, k uint8, seq uint64) {
		if u != uid || c != canonical || k != frame.ChannelTypeThread || seq != 1 {
			t.Error("wrong channel commit")
		}
		commits++
	}
	h = New(Options{Assistant: policy, Messages: testAssistantSender(func(items []message.SendBatchItem, emit func(int, message.SendBatchItemResult) error) error {
		if acquired != 1 || released != 0 || len(items) != 1 {
			t.Fatal("fenced acquisition missing")
		}
		return emit(0, message.SendBatchItemResult{Result: message.SendResult{Reason: message.ReasonSuccess, MessageSeq: 1}})
	})})
	if err = h.handleSend(ctx, packet); err != nil {
		t.Fatal(err)
	}
	if acquired != 1 || released != 1 || commits != 1 || legacy != 0 {
		t.Fatalf("permit/commit mismatch: %d %d %d %d", acquired, released, commits, legacy)
	}
	active = false
	if _, e := h.mapClientSend(ctx, packet, 1, nil); e == nil {
		t.Fatal("revoked scope accepted")
	}
	active = true
	bad := *packet
	bad.ChannelType = frame.ChannelTypeGroup
	if _, e := h.mapClientSend(ctx, &bad, 1, nil); e == nil {
		t.Fatal("group admitted")
	}
	bad = *packet
	bad.Framer.NoPersist = true
	if _, e := h.mapClientSend(ctx, &bad, 1, nil); e == nil {
		t.Fatal("nonpersistent thread admitted")
	}
	bad = *packet
	bad.ChannelID = "not-a-thread"
	if _, e := h.mapClientSend(ctx, &bad, 1, nil); e == nil {
		t.Fatal("invalid thread admitted")
	}
}
