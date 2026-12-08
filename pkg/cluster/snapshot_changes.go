// Modified for wkim: relocated pinned WuKongIM Go imports.
package cluster

import (
	"reflect"

	"github.com/godeps/wkim/pkg/cluster/control"
)

type controlSnapshotChanges struct {
	nodes     bool
	slots     bool
	tasks     bool
	hashSlots bool
}

func snapshotChanges(previous, next control.Snapshot) controlSnapshotChanges {
	previous = previous.Clone()
	next = next.Clone()
	return controlSnapshotChanges{
		nodes:     !reflect.DeepEqual(previous.Nodes, next.Nodes),
		slots:     !reflect.DeepEqual(previous.Slots, next.Slots),
		tasks:     !reflect.DeepEqual(previous.Tasks, next.Tasks),
		hashSlots: !reflect.DeepEqual(previous.HashSlots, next.HashSlots),
	}
}
