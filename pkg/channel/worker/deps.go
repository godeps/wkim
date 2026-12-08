// Modified for wkim: relocated pinned WuKongIM Go imports.
package worker

import (
	ch "github.com/godeps/wkim/pkg/channel"
	"github.com/godeps/wkim/pkg/channel/replication"
	"github.com/godeps/wkim/pkg/channel/store"
	"github.com/godeps/wkim/pkg/channel/transport"
)

// Deps are blocking dependencies used by worker tasks.
type Deps struct {
	// LocalNode is the node executing this worker task.
	LocalNode ch.NodeID
	// Stores opens channel-scoped storage from inside workers.
	Stores store.Factory
	// Transport sends replication RPCs from inside workers.
	Transport transport.Client
	// MetaResolver loads authoritative channel metadata from inside dedicated workers.
	MetaResolver ch.MetaResolver
	// QuorumLog owns authority recovery and quorum-durable leader commits.
	QuorumLog replication.DurableQuorumLog
}
