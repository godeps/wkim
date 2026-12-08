// Hobby extension to the pinned embedded server.
package gateway

import (
	"context"

	"github.com/godeps/wkim/internal/usecase/message"
	coregateway "github.com/godeps/wkim/pkg/gateway"
	"github.com/godeps/wkim/pkg/protocol/frame"
)

// AssistantGateway applies the embedding application’s native and API message policy.
type AssistantGateway struct {
	Allow             func(uid, channel, clientMsgNo string, payload []byte) bool
	AuthorizeSession  func(ctx context.Context, uid, credential string) bool
	AcquireSession    func(ctx context.Context, uid, credential string, payload []byte) (release func(), allowed bool)
	Acquire           func(uid string) (release func(), allowed bool)
	Committed         func(uid string)
	CommittedSequence func(uid string, sequence uint64)
	PrivateAPI        bool
	MaskPayload       func(sender, operation string, payload []byte) ([]byte, bool)
}

const assistantCredential = "hobby.session.credential"

// Authenticate wraps native WKProto negotiation with Hobby's session authority.
func (p AssistantGateway) Authenticate(auth coregateway.Authenticator) coregateway.Authenticator {
	return coregateway.AuthenticatorFunc(func(ctx *coregateway.Context, connect *frame.ConnectPacket) (*coregateway.AuthResult, error) {
		if connect == nil || connect.DeviceFlag != frame.WEB || !p.AuthorizeSession(requestContextFromContext(ctx), connect.UID, connect.Token) {
			return &coregateway.AuthResult{Connack: &frame.ConnackPacket{ReasonCode: frame.ReasonAuthFail}}, nil
		}
		result, err := auth.Authenticate(ctx, connect)
		if err == nil && result != nil && result.Connack != nil && result.Connack.ReasonCode == frame.ReasonSuccess {
			if result.SessionValues == nil {
				result.SessionValues = make(map[string]any)
			}
			result.SessionValues[assistantCredential] = connect.Token
		}
		return result, err
	})
}

func (h *Handler) mapClientSend(ctx *coregateway.Context, pkt *frame.SendPacket, node uint64, trace TraceIDGenerator) (message.SendCommand, error) {
	c, err := mapSendCommandWithPayload(ctx, pkt, node, trace)
	if err != nil || (h.assistant.Allow == nil && h.assistant.AuthorizeSession == nil) {
		return c, err
	}
	if c.ChannelType != frame.ChannelTypePerson || c.NoPersist || c.SyncOnce || c.Expire != 0 || c.Setting & ^uint8(frame.SettingNoEncrypt|frame.SettingReceiptEnabled) != 0 || (h.assistant.Allow != nil && !h.assistant.Allow(c.FromUID, c.ChannelID, c.ClientMsgNo, c.Payload)) {
		return message.SendCommand{}, ErrUnauthenticatedSession
	}
	if h.assistant.AuthorizeSession != nil {
		credential, _ := ctx.Session.Value(assistantCredential).(string)
		if !h.assistant.AuthorizeSession(requestContextFromContext(ctx), c.FromUID, credential) {
			return message.SendCommand{}, ErrUnauthenticatedSession
		}
	}
	return c, nil
}

// acquireAssistantSend keeps a recovery permit live until the acknowledged
// append finishes. Both the individual and batch gateway paths use it.
func (h *Handler) acquireAssistantSend(ctx *coregateway.Context, cmd message.SendCommand) (func(), bool) {
	if h.assistant.AcquireSession != nil {
		credential, _ := ctx.Session.Value(assistantCredential).(string)
		return h.assistant.AcquireSession(requestContextFromContext(ctx), cmd.FromUID, credential, cmd.Payload)
	}
	if h.assistant.Acquire != nil {
		return h.assistant.Acquire(cmd.FromUID)
	}
	return nil, true
}

func (h *Handler) notifyAssistantCommit(ctx *coregateway.Context, result message.SendResult) {
	if result.Reason == message.ReasonSuccess && result.MessageSeq != 0 && ctx.Session != nil {
		uid, _ := ctx.Session.Value(coregateway.SessionValueUID).(string)
		if uid == "" {
			return
		}
		if h.assistant.Committed != nil {
			h.assistant.Committed(uid)
		}
		if h.assistant.CommittedSequence != nil {
			h.assistant.CommittedSequence(uid, result.MessageSeq)
		}
	}
}
