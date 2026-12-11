package node

import (
	"context"
	"errors"
	"testing"

	authoritypresence "github.com/godeps/wkim/internal/runtime/presence"
	"github.com/godeps/wkim/internal/usecase/presence"
)

type partialTestAuthority struct {
	PresenceAuthority
	results []presence.EndpointLookupResult
}

func (a partialTestAuthority) EndpointsByTargets(context.Context, []presence.EndpointLookupGroup) []presence.EndpointLookupResult {
	return a.results
}

type partialTestRPC struct{ adapter *Adapter }

func (n partialTestRPC) CallRPC(ctx context.Context, _ uint64, _ uint8, body []byte) ([]byte, error) {
	return n.adapter.HandlePresenceAuthorityRPC(ctx, body)
}
func TestPartialPresenceRPCPreservesPositiveProofOnly(t *testing.T) {
	target := presence.RouteTarget{HashSlot: 1, SlotID: 1, LeaderNodeID: 1, LeaderTerm: 1, ConfigEpoch: 1, AuthorityEpoch: 1}
	route := presence.Route{UID: "fixture-user", OwnerNodeID: 1, OwnerBootID: 2, OwnerSeq: 3, SessionID: 4}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"partial", authoritypresence.ErrPartialPresence, true},
		{"generic", authoritypresence.ErrRouteNotReady, false},
		{"stale", errors.Join(authoritypresence.ErrPartialPresence, authoritypresence.ErrStaleGeneration), false},
		{"canceled", errors.Join(authoritypresence.ErrPartialPresence, context.Canceled), false},
		{"incomplete", errors.Join(authoritypresence.ErrPartialPresence, authoritypresence.ErrSlotIncomplete), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New(Options{Authority: partialTestAuthority{results: []presence.EndpointLookupResult{{Routes: []presence.Route{route}, Err: tc.err}}}})
			got, err := NewClient(partialTestRPC{a}).EndpointsByTargets(t.Context(), 1, []presence.EndpointLookupGroup{{Target: target, UIDs: []string{route.UID}}})
			if err != nil || len(got) != 1 {
				t.Fatalf("rpc %v %v", got, err)
			}
			if authoritypresence.IsConfirmedPartial(got[0].Err) != tc.want || (len(got[0].Routes) == 1) != tc.want || got[0].Err == nil {
				t.Fatalf("unexpected evidence: %+v", got[0])
			}
			if tc.want && got[0].Routes[0] != route {
				t.Fatalf("identity changed: %+v", got[0])
			}
		})
	}
}
