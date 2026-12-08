// Modified for wkim: relocated pinned WuKongIM Go imports.
package app

import (
	"context"

	"github.com/godeps/wkim/internal/usecase/message"
	"github.com/godeps/wkim/internal/usecase/mqttsession"
)

// mqttWillAuthorizer translates sibling DTOs only. Message owns publish policy;
// this setup check neither sends a message nor grants future Will execution.
type mqttWillAuthorizer struct{ messages *message.App }

var _ mqttsession.WillAuthorizer = mqttWillAuthorizer{}

func (a mqttWillAuthorizer) AuthorizeWill(ctx context.Context, uid string, target mqttsession.WillTarget) error {
	reason, err := a.messages.CheckPublishPermission(ctx, message.PublishPermissionQuery{FromUID: uid, TargetID: target.TargetID, TargetType: target.TargetType})
	if err != nil {
		return err
	}
	if reason != message.ReasonSuccess {
		return mqttsession.ErrWillDenied
	}
	return nil
}
