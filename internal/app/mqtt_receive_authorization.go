// Modified for wkim: relocated pinned WuKongIM Go imports.
package app

import (
	sessioncase "github.com/godeps/wkim/internal/usecase/mqttsession"
	"github.com/godeps/wkim/pkg/cluster"
)

// newMQTTReceiveAuthorization shares current Slot receive authority across
// subscription, accounting, recovery and final send checks without caching grants.
func newMQTTReceiveAuthorization(node *cluster.Node) (*sessioncase.ReceiveAuthorization, error) {
	if node == nil {
		return nil, sessioncase.ErrInvalid
	}
	return sessioncase.NewReceiveAuthorization(sessioncase.ReceiveAuthorizationOptions{Store: node})
}
