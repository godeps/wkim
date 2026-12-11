package cluster

import (
	"context"
	"errors"
	"testing"
	"time"

	accessnode "github.com/godeps/wkim/internal/access/node"
	"github.com/godeps/wkim/internal/contracts/authority"
	"github.com/godeps/wkim/internal/contracts/channelappend"
	"github.com/godeps/wkim/internal/contracts/onlinedelivery"
	deliveryinfra "github.com/godeps/wkim/internal/infra/delivery"
	authoritypresence "github.com/godeps/wkim/internal/runtime/presence"
	"github.com/godeps/wkim/internal/usecase/presence"
)

type deliveryBudgetNode struct{ PresenceNode }

func (deliveryBudgetNode) NodeID() uint64 { return 1 }

type deliveryBudgetAuthority struct {
	accessnode.PresenceAuthority
	calls int
}

func (a *deliveryBudgetAuthority) EndpointsByTargets(_ context.Context, groups []presence.EndpointLookupGroup) []presence.EndpointLookupResult {
	a.calls++
	out := make([]presence.EndpointLookupResult, len(groups))
	for i, g := range groups {
		if g.UIDs[0] == "online" {
			out[i].Routes = []presence.Route{{UID: "online", OwnerNodeID: 1, OwnerBootID: 1, OwnerSeq: 1, SessionID: 1}}
		} else {
			out[i].Err = authoritypresence.ErrRouteNotReady
		}
	}
	return out
}
func TestDeliveryLookupReturnsHealthySiblingBeforeRetry(t *testing.T) {
	a := &deliveryBudgetAuthority{}
	c := NewPresenceAuthorityClient(deliveryBudgetNode{}, a)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sleeps := 0
	c.routeRetrySleep = func(ctx context.Context, _ time.Duration) error { sleeps++; cancel(); return ctx.Err() }
	r := deliveryinfra.NewPresenceResolver(presence.New(presence.Options{Authority: c}))
	batches := []onlinedelivery.RecipientTargetBatch{
		{Target: authority.Target{HashSlot: 1, SlotID: 1, LeaderNodeID: 1, LeaderTerm: 3, ConfigEpoch: 4}, Recipients: []channelappend.Recipient{{UID: "online"}}},
		{Target: authority.Target{HashSlot: 2, SlotID: 2, LeaderNodeID: 1, LeaderTerm: 3, ConfigEpoch: 4}, Recipients: []channelappend.Recipient{{UID: "recovering"}}},
	}
	got := r.EndpointsByTargetsOnce(ctx, batches)
	if sleeps != 0 || a.calls != 1 || ctx.Err() != nil || len(got) != 2 || len(got[0].Routes) != 1 || got[0].Err != nil || !errors.Is(got[1].Err, authoritypresence.ErrRouteNotReady) {
		t.Fatalf("delivery lookup hid partial result: sleeps=%d calls=%d context=%v result=%+v", sleeps, a.calls, ctx.Err(), got)
	}
}

func TestOrdinaryLookupRetainsRetryContract(t *testing.T) {
	a := &deliveryBudgetAuthority{}
	c := NewPresenceAuthorityClient(deliveryBudgetNode{}, a)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sleeps := 0
	c.routeRetrySleep = func(ctx context.Context, _ time.Duration) error { sleeps++; cancel(); return ctx.Err() }
	r := deliveryinfra.NewPresenceResolver(presence.New(presence.Options{Authority: c}))
	got := r.EndpointsByTargets(ctx, []onlinedelivery.RecipientTargetBatch{{Target: authority.Target{HashSlot: 1, SlotID: 1, LeaderNodeID: 1, LeaderTerm: 3, ConfigEpoch: 4}, Recipients: []channelappend.Recipient{{UID: "recovering"}}}})
	if sleeps != 1 || a.calls != 1 || !errors.Is(got[0].Err, context.Canceled) {
		t.Fatalf("ordinary lookup changed: %d %d %+v", sleeps, a.calls, got)
	}
}
