package gateway

import (
	"context"
	"testing"

	"github.com/godeps/wkim/internal/usecase/message"
	coregateway "github.com/godeps/wkim/pkg/gateway"
	"github.com/godeps/wkim/pkg/gateway/session"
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
