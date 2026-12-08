// Modified for wkim: relocated pinned WuKongIM Go imports.
package replication

import ch "github.com/godeps/wkim/pkg/channel"

// AckPlan describes follower progress reported to a leader.
type AckPlan struct {
	Follower ch.NodeID
	Match    uint64
}
