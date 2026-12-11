// Hobby extension to the pinned embedded server.
package gateway

import (
	"context"

	"github.com/godeps/wkim/internal/usecase/message"
	coregateway "github.com/godeps/wkim/pkg/gateway"
	"github.com/godeps/wkim/pkg/protocol/channelid"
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

	// Channel-aware policy receives canonical channel identity, never the
	// peer-facing alias supplied by a client. Thread SEND is opt-in and
	// requires both scoped checks and authenticated session acquisition.
	AllowChannel          func(ctx context.Context, uid, channel string, channelType uint8, clientMsgNo string, payload []byte) bool
	AcquireChannelSession func(ctx context.Context, uid, credential, channel string, channelType uint8, clientMsgNo string, payload []byte) (release func(), allowed bool)
	// Legacy user-only commit callbacks apply to Person channels only.
	// Thread sequences are independent, so reporting them to those hooks
	// would corrupt the embedder's account-wide checkpoint.
	CommittedChannel func(uid, channel string, channelType uint8, sequence uint64)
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

// canonicalAssistantChannel validates exactly the identity that the normal
// message usecase will address. Native authorization never trusts aliases.
func canonicalAssistantChannel(uid, channel string, channelType uint8) (string, error) {
	switch channelType {
	case frame.ChannelTypePerson:
		return channelid.NormalizePersonChannel(uid, channel)
	case frame.ChannelTypeThread:
		canonical, _, err := channelid.NormalizeThreadChannelForUser(uid, channel)
		return canonical, err
	default:
		return "", ErrUnauthenticatedSession
	}
}

func (h *Handler) mapClientSend(ctx *coregateway.Context, pkt *frame.SendPacket, node uint64, trace TraceIDGenerator) (message.SendCommand, error) {
	c, err := mapSendCommandWithPayload(ctx, pkt, node, trace)
	p := h.assistant
	if err != nil || (p.Allow == nil && p.AuthorizeSession == nil && p.AllowChannel == nil && p.AcquireChannelSession == nil) {
		return c, err
	}
	if c.NoPersist || c.SyncOnce || c.Expire != 0 || c.Setting & ^uint8(frame.SettingNoEncrypt|frame.SettingReceiptEnabled) != 0 {
		return message.SendCommand{}, ErrUnauthenticatedSession
	}
	switch c.ChannelType {
	case frame.ChannelTypePerson:
		if p.Allow != nil && !p.Allow(c.FromUID, c.ChannelID, c.ClientMsgNo, c.Payload) {
			return message.SendCommand{}, ErrUnauthenticatedSession
		}
	case frame.ChannelTypeThread:
		if p.AllowChannel == nil || p.AcquireChannelSession == nil || p.AuthorizeSession == nil {
			return message.SendCommand{}, ErrUnauthenticatedSession
		}
	default:
		return message.SendCommand{}, ErrUnauthenticatedSession
	}
	if p.AllowChannel != nil {
		canonical, e := canonicalAssistantChannel(c.FromUID, c.ChannelID, c.ChannelType)
		if e != nil || !p.AllowChannel(requestContextFromContext(ctx), c.FromUID, canonical, c.ChannelType, c.ClientMsgNo, c.Payload) {
			return message.SendCommand{}, ErrUnauthenticatedSession
		}
	}
	if p.AuthorizeSession != nil {
		credential, _ := ctx.Session.Value(assistantCredential).(string)
		if !p.AuthorizeSession(requestContextFromContext(ctx), c.FromUID, credential) {
			return message.SendCommand{}, ErrUnauthenticatedSession
		}
	}
	return c, nil
}

// acquireAssistantSend keeps a recovery permit live until the acknowledged
// append finishes. Both the individual and batch gateway paths use it.
func (h *Handler) acquireAssistantSend(ctx *coregateway.Context, cmd message.SendCommand) (func(), bool) {
	if h.assistant.AcquireChannelSession != nil {
		canonical, err := canonicalAssistantChannel(cmd.FromUID, cmd.ChannelID, cmd.ChannelType)
		if err != nil {
			return nil, false
		}
		credential, _ := ctx.Session.Value(assistantCredential).(string)
		return h.assistant.AcquireChannelSession(requestContextFromContext(ctx), cmd.FromUID, credential, canonical, cmd.ChannelType, cmd.ClientMsgNo, cmd.Payload)
	}
	if cmd.ChannelType == frame.ChannelTypeThread && (h.assistant.AllowChannel != nil || h.assistant.AuthorizeSession != nil || h.assistant.Allow != nil) {
		return nil, false
	}
	if h.assistant.AcquireSession != nil {
		credential, _ := ctx.Session.Value(assistantCredential).(string)
		return h.assistant.AcquireSession(requestContextFromContext(ctx), cmd.FromUID, credential, cmd.Payload)
	}
	if h.assistant.Acquire != nil {
		return h.assistant.Acquire(cmd.FromUID)
	}
	return nil, true
}

func (h *Handler) notifyAssistantCommit(ctx *coregateway.Context, pkt *frame.SendPacket, result message.SendResult) {
	if result.Reason != message.ReasonSuccess || result.MessageSeq == 0 || ctx == nil || ctx.Session == nil || pkt == nil {
		return
	}
	uid, _ := ctx.Session.Value(coregateway.SessionValueUID).(string)
	if uid == "" {
		return
	}
	if h.assistant.CommittedChannel != nil {
		if canonical, err := canonicalAssistantChannel(uid, pkt.ChannelID, pkt.ChannelType); err == nil {
			h.assistant.CommittedChannel(uid, canonical, pkt.ChannelType, result.MessageSeq)
		}
	}
	if pkt.ChannelType != frame.ChannelTypePerson {
		return
	}
	if h.assistant.Committed != nil {
		h.assistant.Committed(uid)
	}
	if h.assistant.CommittedSequence != nil {
		h.assistant.CommittedSequence(uid, result.MessageSeq)
	}
}
