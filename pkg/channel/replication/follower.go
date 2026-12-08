// Package replication owns Channel durable-quorum commit and bounded replica
// recovery. The existing pull planning helpers remain only during migration.
// Modified for wkim: relocated pinned WuKongIM Go imports.
package replication

import ch "github.com/godeps/wkim/pkg/channel"

// FollowerPlan describes the next follower pull request.
type FollowerPlan struct {
	ChannelKey ch.ChannelKey
	NextOffset uint64
}
