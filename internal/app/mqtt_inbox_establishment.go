// Modified for wkim: relocated pinned WuKongIM Go imports.
package app

import (
	runtime "github.com/godeps/wkim/internal/runtime/mqttsession"
	sessioncase "github.com/godeps/wkim/internal/usecase/mqttsession"
	"github.com/godeps/wkim/pkg/cluster"
)

// newMQTTInboxEstablishment composes initial UID discovery with authoritative
// source preparation and all-replica replay confirmation. Product composition
// uses mqttInboxProjection for removal and also needs automatic person append
// admission, maintenance and restore fencing.
func newMQTTInboxEstablishment(node *cluster.Node, owners *runtime.Owners, authorization sessioncase.SubscriptionAuthorizer, ids interface{ Next() uint64 }) (*sessioncase.InboxEstablishment, error) {
	sources, err := newMQTTInboxSources(node, ids)
	if err != nil {
		return nil, err
	}
	replay, err := newMQTTReplayCoordinator(node, ids)
	if err != nil {
		return nil, err
	}
	return sessioncase.NewInboxEstablishment(sessioncase.InboxEstablishmentOptions{Store: node, Owners: owners, Authorization: authorization, Sources: sources, Replay: replay})
}
