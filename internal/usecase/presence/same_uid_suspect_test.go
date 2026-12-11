package presence

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/godeps/wkim/internal/runtime/online"
	authority "github.com/godeps/wkim/internal/runtime/presence"
)

// Exercise the real owner registry, owner-cut projection, Directory and
// AuthorityRecovery scheduler. Time is advanced explicitly, not by sleeping.
type singleFixtureOwner struct{ *OwnerGeneration }

func (o singleFixtureOwner) BeginSlot(ctx context.Context, c GenerationClaim, node uint64) (OwnerCut, error) {
	if node != 1 {
		return OwnerCut{}, authority.ErrStaleGeneration
	}
	return o.OwnerGeneration.BeginSlot(ctx, c)
}

func TestSameUIDIdleSiblingHistoricalSignature(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	target := RouteTarget{HashSlot: 9, SlotID: 1, LeaderNodeID: 1, LeaderTerm: 2, ConfigEpoch: 3}
	claim := GenerationClaim{Target: target, OwnerSetEpoch: 1, ServingBoot: 1, Generation: 1, AppliedRaftIndex: 1}
	d := authority.NewDirectory(authority.DirectoryOptions{LocalNodeID: 1, RequireRecovery: true})
	d.BecomeAuthority(target)
	reg := online.NewRegistry(online.RegistryOptions{})
	source := suspectTestSource{claim: claim}
	owner := singleFixtureOwner{NewOwnerGeneration(reg, 1, 1, source.ValidateSlotGeneration)}
	slots := NewSlotRecovery(d, source, owner)
	recovery := NewAuthorityRecovery(slots, slots)
	defer func() {
		if err := recovery.Close(context.Background()); err != nil {
			t.Error(err)
		}
		if err := slots.Close(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	// An empty generation is reconstructed from the real owner first.
	if rows, err := recovery.Endpoints(ctx, target, []string{"user"}); err != nil || len(rows) != 0 {
		t.Fatalf("initial recovery: %v %v", rows, err)
	}
	for i, seen := range []int64{100, 175} {
		id := uint64(i + 1)
		route := online.OwnerRoute{UID: "user", HashSlot: target.HashSlot, OwnerNodeID: 1, OwnerBootID: 1, OwnerSeq: id, SessionID: id, DeviceID: []string{"old", "new"}[i], DeviceFlag: 1, DeviceLevel: 0, ConnectedUnix: seen, LastActivityUnix: seen}
		if err := reg.RegisterPending(online.LocalSession{Route: route}); err != nil {
			t.Fatal(err)
		}
		result, err := slots.RegisterRoute(ctx, target, routeFromOwnerRoute(route))
		if err != nil || result.Receipt == nil {
			t.Fatalf("register: %+v %v", result, err)
		}
		if err = reg.MarkActiveWithReceipt(id, *result.Receipt); err != nil {
			t.Fatal(err)
		}
	}
	if rows, err := recovery.Endpoints(ctx, target, []string{"user"}); err != nil || len(rows) != 2 {
		t.Fatalf("initial routes: %v %v", rows, err)
	}
	// Old socket is still logically active (180 s idle limit); its last
	// activity is 91 s old. New socket has fresh owner-observed PING activity.
	if _, ok := reg.MarkTouched(2, 191); !ok {
		t.Fatal("fresh owner activity lost")
	}
	fresh, ok := reg.Route(2)
	if !ok {
		t.Fatal("fresh route missing")
	}
	if err := slots.TouchRoutes(ctx, claim, []Route{routeFromOwnerRoute(fresh)}); err != nil {
		t.Fatal(err)
	}
	if n := d.ExpireRoutes(time.Unix(191, 0), 90*time.Second); n != 1 {
		t.Fatalf("expired=%d want 1", n)
	}
	if old, ok := reg.LocalSession(1); !ok || old.State != online.RouteStateActive {
		t.Fatal("old owner session not active")
	}
	rows, err := recovery.Endpoints(ctx, target, []string{"user"})
	if len(rows) != 0 || !errors.Is(err, authority.ErrRouteNotReady) {
		t.Fatalf("expected original fail-closed signature, got %v %v", rows, err)
	}
	detail, ok := FullRecoveryFailure(err)
	if !ok || detail.Stage != "post_scan_route_count" || detail.Kind != "route_not_ready" {
		t.Fatalf("wrong failure phase: %+v %v", detail, err)
	}
	t.Logf("historical signature reproduced: %s; phase=%s kind=%s; healthy session 2 active; old session 1 still active with unchanged owner activity", err, detail.Stage, detail.Kind)
	// The delivery-specific result retains the original recovery failure while
	// exposing only the confirmed fresh route. Strict registration still refuses
	// to reinterpret the unresolved route as offline or renew its activity.
	got := recovery.EndpointsByTargetsWithConfirmed(ctx, []EndpointLookupGroup{{Target: target, UIDs: []string{"user"}}})[0]
	if !errors.Is(got.Err, authority.ErrPartialPresence) || len(got.Routes) != 1 || got.Routes[0].SessionID != 2 {
		t.Fatalf("positive proof not isolated: %+v", got)
	}
	if detail, ok = FullRecoveryFailure(got.Err); !ok || detail.Stage != "post_scan_route_count" {
		t.Fatalf("lost failure receipt: %+v %v", detail, got.Err)
	}
	if old, _ := reg.Route(1); old.LastActivityUnix != 100 {
		t.Fatal("synthetic renewal")
	}
	// Once the old session is actually closed the complete all-owner recheck
	// can prove the remaining route; no unknown route is treated as offline.
	if _, ok := reg.MarkClosingAndUnregister(1); !ok {
		t.Fatal("old session missing")
	}
	rows, err = recovery.Endpoints(ctx, target, []string{"user"})
	if err != nil || len(rows) != 1 || rows[0].SessionID != 2 {
		t.Fatalf("close recovery: %v %v", rows, err)
	}
	// A revoked authority must not yield the previous positive proof.
	d.LoseAuthority(target.HashSlot)
	got = recovery.EndpointsByTargetsWithConfirmed(ctx, []EndpointLookupGroup{{Target: target, UIDs: []string{"user"}}})[0]
	if len(got.Routes) != 0 || got.Err == nil {
		t.Fatalf("obsolete proof escaped: %+v", got)
	}

}
