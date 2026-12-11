package presence

import (
	"context"
	"errors"
	"testing"
	"time"

	authority "github.com/godeps/wkim/internal/runtime/presence"
)

type suspectTestSource struct{ claim GenerationClaim }

func (s suspectTestSource) ClaimSlotGeneration(context.Context, RouteTarget) (GenerationClaim, []uint64, error) {
	return s.claim, []uint64{1}, nil
}
func (s suspectTestSource) ValidateSlotGeneration(_ context.Context, c GenerationClaim) error {
	if !c.Equal(s.claim) {
		return authority.ErrStaleGeneration
	}
	return nil
}

type suspectTestOwners struct {
	SlotGenerationOwners
	route Route
	fail  error
}

func (o *suspectTestOwners) ReadGenerationUIDs(_ context.Context, _ GenerationClaim, _ OwnerCut, _ []string, b *RecoveryResultBudget) (*OwnedSlotRoutes, error) {
	if o.fail != nil {
		return nil, o.fail
	}
	lease, err := b.TryReserve(1, 256)
	if err != nil {
		return nil, err
	}
	return &OwnedSlotRoutes{Routes: []Route{o.route}, Lease: lease}, nil
}

func TestSuspectRecoveryFailureEvidenceAndRealActivity(t *testing.T) {
	d := authority.NewDirectory(authority.DirectoryOptions{LocalNodeID: 1, RequireRecovery: true})
	target := RouteTarget{HashSlot: 1, SlotID: 1, LeaderNodeID: 1, LeaderTerm: 2, ConfigEpoch: 3}
	claim := GenerationClaim{Target: target, OwnerSetEpoch: 1, ServingBoot: 1, Generation: 1, AppliedRaftIndex: 1}
	cut := OwnerCut{NodeID: 1, BootID: 1, Cut: 1}
	old := Route{UID: "recovering", OwnerNodeID: 1, OwnerBootID: 1, OwnerSeq: 1, SessionID: 1, LastSeenUnix: 100}
	good := Route{UID: "online", OwnerNodeID: 1, OwnerBootID: 1, OwnerSeq: 2, SessionID: 2, LastSeenUnix: 199}
	d.BecomeAuthority(target)
	if err := d.BeginGeneration(claim, []OwnerCut{cut}); err != nil {
		t.Fatal(err)
	}
	if err := d.InstallSlotPage(SlotPage{Claim: claim, Owner: cut, Sequence: 1, NextSessionID: 2, RowsTotal: 2, Exhausted: true, Routes: []Route{old, good}}); err != nil {
		t.Fatal(err)
	}
	if err := d.EndGenerationOwner(SlotEnd{Claim: claim, Owner: cut, Sequence: 1, LastSessionID: 2, RowsTotal: 2}); err != nil {
		t.Fatal(err)
	}
	if err := d.CompleteGeneration(claim); err != nil {
		t.Fatal(err)
	}
	d.ExpireRoutesDetailed(time.Unix(200, 0), 90*time.Second)
	if _, err := d.EndpointsByGeneration(claim, []string{"online", "recovering"}); !errors.Is(err, authority.ErrRouteNotReady) {
		t.Fatalf("mixed UID query must fail closed, err=%v", err)
	}
	if rows, err := d.EndpointsByGeneration(claim, []string{"online"}); err != nil || len(rows) != 1 || rows[0].UID != "online" {
		t.Fatalf("healthy UID rows=%v err=%v", rows, err)
	}
	owners := &suspectTestOwners{route: old}
	r := NewSlotRecovery(d, suspectTestSource{claim: claim}, owners)
	turn := &slotRecoveryTurn{call: newSlotRecoveryCall([]EndpointLookupGroup{{Target: target, UIDs: []string{"recovering"}}}), flight: &slotRecoveryFlight{}, finished: true}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result := r.advanceSlotTurn(ctx, turn)
	detail, ok := FullRecoveryFailure(result.err)
	if !errors.Is(result.err, authority.ErrRouteNotReady) || !ok || detail.Stage != "post_scan_route_count" || detail.Kind != "route_not_ready" {
		t.Fatalf("missing suspect evidence: %+v %v", detail, result.err)
	}
	owners.fail = context.DeadlineExceeded
	result = r.advanceSlotTurn(ctx, turn)
	detail, ok = FullRecoveryFailure(recoveryExecutionFailure(ActivationPhaseRecoveryProvider, result.err))
	if !ok || detail.Stage != "suspect_owner_read" || detail.Kind != "deadline" || detail.EffectiveBudget <= 0 {
		t.Fatalf("missing owner timeout evidence: %+v %v", detail, result.err)
	}
	owners.fail = nil
	owners.route.LastSeenUnix = 201
	result = r.advanceSlotTurn(ctx, turn)
	if result.err != nil || result.rows != 1 {
		t.Fatalf("new owner-observed activity did not recover: %+v", result)
	}
	// The old authority fence remains rejected after losing the slot.
	d.LoseAuthority(target.HashSlot)
	result = r.advanceSlotTurn(ctx, turn)
	if result.err == nil {
		t.Fatal("obsolete authority was accepted")
	}
}
