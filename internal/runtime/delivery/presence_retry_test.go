package delivery

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/godeps/wkim/internal/contracts/authority"
	"github.com/godeps/wkim/internal/contracts/channelappend"
	"github.com/godeps/wkim/internal/contracts/onlinedelivery"
	presence "github.com/godeps/wkim/internal/runtime/presence"
)

type lookupFunc func(context.Context, []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult

func (f lookupFunc) EndpointsByTargets(ctx context.Context, b []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult {
	return f(ctx, b)
}

type writerFunc func(context.Context, LocalSessionWrite) SessionWriteResult

func (f writerFunc) WriteSession(ctx context.Context, w LocalSessionWrite) SessionWriteResult {
	return f(ctx, w)
}

type offlineFunc func(context.Context, OfflineRecipientsEvent)

func (f offlineFunc) ObserveOfflineRecipients(ctx context.Context, e OfflineRecipientsEvent) {
	f(ctx, e)
}
func fixtureBatch(uid string, slot uint16) onlinedelivery.RecipientTargetBatch {
	return onlinedelivery.RecipientTargetBatch{Target: authority.Target{HashSlot: slot, SlotID: 1, LeaderNodeID: 1, LeaderTerm: 3, ConfigEpoch: 4}, Recipients: []channelappend.Recipient{{UID: uid}}}
}
func fixtureRoute(uid string, id uint64) onlinedelivery.Route {
	return onlinedelivery.Route{UID: uid, OwnerNodeID: 1, OwnerBootID: 1, OwnerSeq: 1, SessionID: id, DeviceID: uid}
}
func fixturePlan(mode onlinedelivery.Mode) onlinedelivery.RecipientDeliveryPlan {
	return onlinedelivery.RecipientDeliveryPlan{Mode: mode, Event: channelappend.CommittedEnvelope{MessageID: 19, MessageSeq: 7, ChannelID: "fixture-channel", ChannelType: 1, FromUID: "bot", ClientMsgNo: "stable-id", Payload: []byte("fixture")}, Targets: []onlinedelivery.RecipientTargetBatch{fixtureBatch("online", 1), fixtureBatch("recovering", 2)}}
}
func TestDurablePresenceRetryPreservesSiblingAndCommittedIdentity(t *testing.T) {
	plan := fixturePlan(onlinedelivery.ModeDurable)
	var calls [][]string
	var writes []string
	r := NewRuntime(RuntimeOptions{LocalNodeID: 1, Presence: lookupFunc(func(_ context.Context, b []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult {
		var names []string
		for _, g := range b {
			names = append(names, g.Recipients[0].UID)
		}
		calls = append(calls, names)
		if len(calls) == 1 {
			return []TargetPresenceResult{{Routes: []onlinedelivery.Route{fixtureRoute("online", 1)}}, {Err: fmt.Errorf("provider: %w", presence.ErrRouteNotReady)}}
		}
		if !reflect.DeepEqual(b, plan.Targets[1:]) {
			t.Fatalf("changed authority fence: %+v", b)
		}
		if !reflect.DeepEqual(writes, []string{"online"}) {
			t.Fatalf("healthy sibling not delivered first: %v", writes)
		}
		return []TargetPresenceResult{{Routes: []onlinedelivery.Route{fixtureRoute("recovering", 2)}}}
	}), SessionWriter: writerFunc(func(_ context.Context, w LocalSessionWrite) SessionWriteResult {
		if !reflect.DeepEqual(w.Event, plan.Event) {
			t.Fatal("committed envelope changed")
		}
		writes = append(writes, w.Route.UID)
		return SessionWriteResult{Disposition: SessionWriteAccepted}
	})})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := r.processPlan(ctx, plan); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, [][]string{{"online", "recovering"}, {"recovering"}}) || !reflect.DeepEqual(writes, []string{"online", "recovering"}) {
		t.Fatalf("calls=%v writes=%v", calls, writes)
	}
}
func TestPresenceRetryFailureClassesAndBudget(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode onlinedelivery.Mode
		err  error
		want int
	}{
		{"durable", onlinedelivery.ModeDurable, presence.ErrRouteNotReady, durablePresenceAttempts},
		{"transient", onlinedelivery.ModeTransient, presence.ErrRouteNotReady, 1},
		{"stale", onlinedelivery.ModeDurable, presence.ErrStaleRoute, 1},
		{"mixed-stale", onlinedelivery.ModeDurable, errors.Join(presence.ErrStaleRoute, presence.ErrRouteNotReady), 1},
		{"stale-generation", onlinedelivery.ModeDurable, presence.ErrStaleGeneration, 1},
		{"not-leader", onlinedelivery.ModeDurable, presence.ErrNotLeader, 1},
		{"untyped", onlinedelivery.ModeDurable, errors.New("denied"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			writes := 0
			offline := 0
			r := NewRuntime(RuntimeOptions{LocalNodeID: 1, Presence: lookupFunc(func(_ context.Context, b []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult {
				calls++
				out := make([]TargetPresenceResult, len(b))
				for i := range out {
					out[i].Err = tc.err
				}
				return out
			}), SessionWriter: writerFunc(func(context.Context, LocalSessionWrite) SessionWriteResult {
				writes++
				return SessionWriteResult{Disposition: SessionWriteAccepted}
			}),
				OfflineRecipientsObserver: offlineFunc(func(context.Context, OfflineRecipientsEvent) { offline++ })})
			if err := r.processPlan(t.Context(), fixturePlan(tc.mode)); !errors.Is(err, tc.err) {
				t.Fatalf("lost failure: %v", err)
			}
			if calls != tc.want || writes != 0 || offline != 0 {
				t.Fatalf("calls=%d writes=%d offline=%d", calls, writes, offline)
			}
		})
	}
	calls := 0
	r := NewRuntime(RuntimeOptions{Presence: lookupFunc(func(_ context.Context, b []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult {
		calls++
		out := make([]TargetPresenceResult, len(b))
		for i := range out {
			out[i].Err = presence.ErrRouteNotReady
		}
		return out
	})})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
	defer cancel()
	if err := r.processPlan(ctx, fixturePlan(onlinedelivery.ModeDurable)); !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
		t.Fatalf("budget ignored: %v calls=%d", err, calls)
	}
}
func TestPresenceRetryDoesNotFabricateOffline(t *testing.T) {
	plan := fixturePlan(onlinedelivery.ModeDurable)
	plan.Targets = plan.Targets[:1]
	calls := 0
	offline := 0
	r := NewRuntime(RuntimeOptions{Presence: lookupFunc(func(_ context.Context, b []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult {
		calls++
		if calls == 1 {
			return []TargetPresenceResult{{Err: presence.ErrRouteNotReady}}
		}
		return []TargetPresenceResult{{}}
	}), OfflineRecipientsObserver: offlineFunc(func(_ context.Context, e OfflineRecipientsEvent) {
		if !reflect.DeepEqual(e.UIDs, []string{"online"}) || e.Event.MessageID != plan.Event.MessageID {
			t.Fatalf("unexpected offline observation: %+v", e)
		}
		offline++
	})})
	if err := r.processPlan(t.Context(), plan); err != nil || calls != 2 || offline != 1 {
		t.Fatalf("calls=%d offline=%d err=%v", calls, offline, err)
	}
}

func TestDurablePresenceRetryIsolatesRecipientsOnSameTarget(t *testing.T) {
	plan := fixturePlan(onlinedelivery.ModeDurable)
	plan.Targets = plan.Targets[:1]
	plan.Targets[0].Recipients = append(plan.Targets[0].Recipients, channelappend.Recipient{UID: "recovering"})
	calls := 0
	var writes []string
	offline := 0
	r := NewRuntime(RuntimeOptions{LocalNodeID: 1, Presence: lookupFunc(func(_ context.Context, b []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult {
		calls++
		out := make([]TargetPresenceResult, len(b))
		for i, g := range b {
			if !reflect.DeepEqual(g.Target, plan.Targets[0].Target) {
				t.Fatal("fence changed")
			}
			if len(g.Recipients) > 1 {
				out[i].Err = presence.ErrRouteNotReady
				continue
			}
			if g.Recipients[0].UID == "online" {
				out[i].Routes = []onlinedelivery.Route{fixtureRoute("online", 1)}
			} else if calls < 3 {
				out[i].Err = presence.ErrRouteNotReady
			} else {
				if !reflect.DeepEqual(writes, []string{"online"}) {
					t.Fatalf("healthy recipient not delivered before later retry: %v", writes)
				}
				out[i].Routes = []onlinedelivery.Route{fixtureRoute("recovering", 2)}
			}
		}
		return out
	}), SessionWriter: writerFunc(func(_ context.Context, w LocalSessionWrite) SessionWriteResult {
		if !reflect.DeepEqual(w.Event, plan.Event) {
			t.Fatal("committed envelope changed")
		}
		writes = append(writes, w.Route.UID)
		return SessionWriteResult{Disposition: SessionWriteAccepted}
	}), OfflineRecipientsObserver: offlineFunc(func(context.Context, OfflineRecipientsEvent) { offline++ })})
	if err := r.processPlan(t.Context(), plan); err != nil || calls != 3 || !reflect.DeepEqual(writes, []string{"online", "recovering"}) || offline != 0 {
		t.Fatalf("calls=%d writes=%v offline=%d err=%v", calls, writes, offline, err)
	}
}

type modeAwareLookup struct {
	ordinary, single int
}

func (m *modeAwareLookup) EndpointsByTargets(_ context.Context, b []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult {
	m.ordinary++
	return make([]TargetPresenceResult, len(b))
}
func (m *modeAwareLookup) EndpointsByTargetsOnce(_ context.Context, b []onlinedelivery.RecipientTargetBatch, _ bool) []TargetPresenceResult {
	m.single++
	return make([]TargetPresenceResult, len(b))
}
func TestSingleRoundSelectedOnlyForDurablePlans(t *testing.T) {
	m := &modeAwareLookup{}
	r := NewRuntime(RuntimeOptions{Presence: m})
	if err := r.processPlan(t.Context(), fixturePlan(onlinedelivery.ModeDurable)); err != nil {
		t.Fatal(err)
	}
	if err := r.processPlan(t.Context(), fixturePlan(onlinedelivery.ModeTransient)); err != nil {
		t.Fatal(err)
	}
	if m.ordinary != 1 || m.single != 1 {
		t.Fatalf("ordinary=%d single=%d", m.ordinary, m.single)
	}
}

type freshHandoffLookup struct {
	calls int
	check func([]onlinedelivery.RecipientTargetBatch, bool, int) []TargetPresenceResult
}

func (m *freshHandoffLookup) EndpointsByTargets(context.Context, []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult {
	panic("unexpected nested lookup")
}
func (m *freshHandoffLookup) EndpointsByTargetsOnce(_ context.Context, b []onlinedelivery.RecipientTargetBatch, refresh bool) []TargetPresenceResult {
	m.calls++
	return m.check(b, refresh, m.calls)
}
func TestDurableFreshHandoffOnlyRetriesUnresolved(t *testing.T) {
	plan := fixturePlan(onlinedelivery.ModeDurable)
	var writes []string
	m := &freshHandoffLookup{check: func(b []onlinedelivery.RecipientTargetBatch, refresh bool, calls int) []TargetPresenceResult {
		if calls == 1 {
			if refresh || len(b) != 2 {
				t.Fatal("first lookup must preserve admitted target groups")
			}
			return []TargetPresenceResult{{Routes: []onlinedelivery.Route{fixtureRoute("online", 1)}}, {Err: presence.ErrStaleGeneration}}
		}
		if !refresh || len(b) != 1 || b[0].Recipients[0].UID != "recovering" || !reflect.DeepEqual(writes, []string{"online"}) {
			t.Fatalf("invalid handoff refresh: %+v refresh=%v writes=%v", b, refresh, writes)
		}
		return []TargetPresenceResult{{Routes: []onlinedelivery.Route{fixtureRoute("recovering", 2)}}}
	}}
	r := NewRuntime(RuntimeOptions{LocalNodeID: 1, Presence: m, SessionWriter: writerFunc(func(_ context.Context, w LocalSessionWrite) SessionWriteResult {
		if !reflect.DeepEqual(w.Event, plan.Event) {
			t.Fatal("envelope changed")
		}
		writes = append(writes, w.Route.UID)
		return SessionWriteResult{Disposition: SessionWriteAccepted}
	})})
	if err := r.processPlan(t.Context(), plan); err != nil || m.calls != 2 || !reflect.DeepEqual(writes, []string{"online", "recovering"}) {
		t.Fatalf("calls=%d writes=%v err=%v", m.calls, writes, err)
	}
}

func TestDurableConfirmedSameUIDRoutesDeliveredOnceAcrossRecovery(t *testing.T) {
	for _, finish := range []string{"still_suspect", "old_recovers", "old_closes", "all_close"} {
		t.Run(finish, func(t *testing.T) {
			plan := fixturePlan(onlinedelivery.ModeDurable)
			plan.Targets = plan.Targets[:1]
			newRoute, oldRoute := fixtureRoute("online", 2), fixtureRoute("online", 1)
			var writes []uint64
			offline := 0
			lookup := &freshHandoffLookup{check: func(b []onlinedelivery.RecipientTargetBatch, refresh bool, calls int) []TargetPresenceResult {
				if len(b) != 1 || b[0].Recipients[0].UID != "online" {
					t.Fatal("changed recipients")
				}
				if calls > 1 {
					if !refresh || !reflect.DeepEqual(writes, []uint64{2}) {
						t.Fatalf("missing prior delivery or refresh: %v", writes)
					}
					switch finish {
					case "old_recovers":
						return []TargetPresenceResult{{Routes: []onlinedelivery.Route{oldRoute, newRoute}}}
					case "old_closes":
						return []TargetPresenceResult{{Routes: []onlinedelivery.Route{newRoute}}}
					case "all_close":
						return []TargetPresenceResult{{}}
					}
				}
				return []TargetPresenceResult{{Routes: []onlinedelivery.Route{newRoute}, Err: presence.ErrPartialPresence}}
			}}
			r := NewRuntime(RuntimeOptions{LocalNodeID: 1, Presence: lookup, SessionWriter: writerFunc(func(_ context.Context, w LocalSessionWrite) SessionWriteResult {
				if !reflect.DeepEqual(w.Event, plan.Event) {
					t.Fatal("message identity changed")
				}
				writes = append(writes, w.Route.SessionID)
				return SessionWriteResult{Disposition: SessionWriteAccepted}
			}), OfflineRecipientsObserver: offlineFunc(func(context.Context, OfflineRecipientsEvent) { offline++ })})
			err := r.processPlan(t.Context(), plan)
			want := []uint64{2}
			if finish == "old_recovers" {
				want = append(want, 1)
			}
			if finish == "still_suspect" {
				if !errors.Is(err, presence.ErrPartialPresence) || lookup.calls != durablePresenceAttempts {
					t.Fatalf("unresolved error lost: %v calls=%d", err, lookup.calls)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(writes, want) || offline != 0 {
				t.Fatalf("writes=%v want=%v offline=%d", writes, want, offline)
			}
		})
	}
}
func TestMalformedOrTransientPartialNeverDisclosesRoutes(t *testing.T) {
	for _, tc := range []struct {
		mode  onlinedelivery.Mode
		route onlinedelivery.Route
		err   error
	}{
		{onlinedelivery.ModeTransient, fixtureRoute("online", 1), presence.ErrPartialPresence},
		{onlinedelivery.ModeDurable, fixtureRoute("wrong-user", 1), presence.ErrPartialPresence},
		{onlinedelivery.ModeDurable, fixtureRoute("online", 1), errors.Join(presence.ErrPartialPresence, presence.ErrStaleGeneration)},
		{onlinedelivery.ModeDurable, fixtureRoute("online", 1), presence.ErrRouteNotReady},
	} {
		plan := fixturePlan(tc.mode)
		plan.Targets = plan.Targets[:1]
		r := NewRuntime(RuntimeOptions{LocalNodeID: 1, Presence: lookupFunc(func(context.Context, []onlinedelivery.RecipientTargetBatch) []TargetPresenceResult {
			return []TargetPresenceResult{{Routes: []onlinedelivery.Route{tc.route}, Err: tc.err}}
		}), SessionWriter: writerFunc(func(context.Context, LocalSessionWrite) SessionWriteResult {
			t.Fatal("unproven route delivered")
			return SessionWriteResult{Disposition: SessionWriteDropped}
		}), OfflineRecipientsObserver: offlineFunc(func(context.Context, OfflineRecipientsEvent) { t.Fatal("unproven offline") })})
		if err := r.processPlan(t.Context(), plan); err == nil {
			t.Fatal("uncertainty lost")
		}
	}
}
