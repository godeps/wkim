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
	clusterapi "github.com/godeps/wkim/pkg/cluster"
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
	got := r.EndpointsByTargetsOnce(ctx, batches, false)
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

type freshDeliveryNode struct {
	PresenceNode
	calls int
}

func (n *freshDeliveryNode) NodeID() uint64 { return 1 }
func (n *freshDeliveryNode) RouteKeysPartial(uids []string) ([]clusterapi.RouteKeyResult, error) {
	n.calls++
	out := make([]clusterapi.RouteKeyResult, len(uids))
	for i := range out {
		out[i].Route = clusterapi.Route{HashSlot: 2, SlotID: 2, Leader: 1, LeaderTerm: 9, ConfigEpoch: 5}
	}
	return out, nil
}

type freshDeliveryAuthority struct {
	accessnode.PresenceAuthority
	calls int
}

func (a *freshDeliveryAuthority) EndpointsByTargets(_ context.Context, g []presence.EndpointLookupGroup) []presence.EndpointLookupResult {
	a.calls++
	out := make([]presence.EndpointLookupResult, len(g))
	for i, x := range g {
		if x.Target.LeaderTerm != 9 || x.Target.ConfigEpoch != 5 {
			out[i].Err = authoritypresence.ErrStaleGeneration
			continue
		}
		out[i].Routes = []presence.Route{{UID: x.UIDs[0], OwnerNodeID: 1, OwnerBootID: 1, OwnerSeq: 1, SessionID: 1}}
	}
	return out
}
func TestDeliveryHandoffRefreshesExactFenceOnce(t *testing.T) {
	n := &freshDeliveryNode{}
	a := &freshDeliveryAuthority{}
	c := NewPresenceAuthorityClient(n, a)
	c.routeRetrySleep = func(context.Context, time.Duration) error { t.Fatal("nested retry"); return nil }
	r := deliveryinfra.NewPresenceResolver(presence.New(presence.Options{Authority: c}))
	b := []onlinedelivery.RecipientTargetBatch{{Target: authority.Target{HashSlot: 2, SlotID: 2, LeaderNodeID: 1, LeaderTerm: 3, ConfigEpoch: 4}, Recipients: []channelappend.Recipient{{UID: "online"}}}}
	first := r.EndpointsByTargetsOnce(t.Context(), b, false)
	if !errors.Is(first[0].Err, authoritypresence.ErrStaleGeneration) || n.calls != 0 || a.calls != 1 {
		t.Fatalf("initial stale target accepted: %+v", first)
	}
	got := r.EndpointsByTargetsOnce(t.Context(), b, true)
	if n.calls != 1 || a.calls != 2 || len(got[0].Routes) != 1 || got[0].Err != nil {
		t.Fatalf("fresh fence was not resolved exactly once: %+v route=%d lookup=%d", got, n.calls, a.calls)
	}
}
