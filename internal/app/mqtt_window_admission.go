// Modified for wkim: relocated pinned WuKongIM Go imports.
package app

import (
	runtime "github.com/godeps/wkim/internal/runtime/mqttsession"
	sessioncase "github.com/godeps/wkim/internal/usecase/mqttsession"
	"github.com/godeps/wkim/pkg/cluster"
	"github.com/godeps/wkim/pkg/cluster/channels"
)

// newMQTTWindowAdmission binds original-content preparation and atomic window
// admission to foreground Node authority and the exact local execution owner.
func newMQTTWindowAdmission(node *cluster.Node, owners *runtime.Owners, authorization sessioncase.SubscriptionAuthorizer) (*sessioncase.WindowAdmission, error) {
	if node == nil {
		return nil, sessioncase.ErrInvalid
	}
	return sessioncase.NewWindowAdmission(sessioncase.WindowAdmissionOptions{Store: node, Owners: owners, Metadata: channels.NewSlotMetaSource(node), Channels: node, Authorization: authorization})
}
