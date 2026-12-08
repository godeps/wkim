package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/godeps/wkim/pkg/cluster"
)

type slowWriteProbe struct {
	delay time.Duration
	last  chan struct{}
	done  int
}

func (*slowWriteProbe) Start(context.Context) error { return nil }
func (*slowWriteProbe) Stop(context.Context) error  { return nil }
func (*slowWriteProbe) Snapshot() cluster.Snapshot {
	return cluster.Snapshot{RoutesReady: true, SlotsReady: true, ChannelsReady: true, SlotCount: 4, HashSlotCount: 4}
}
func (*slowWriteProbe) RouteHashSlot(hashSlot uint16) (cluster.Route, error) {
	return cluster.Route{SlotID: uint32(hashSlot) + 1, Leader: 1}, nil
}
func (p *slowWriteProbe) ProbeWriteReady(ctx context.Context) error {
	for slot := range 4 {
		if slot == 3 {
			if p.last != nil {
				close(p.last)
			}
			timer := time.NewTimer(p.delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return fmt.Errorf("slot %d: %w", slot+1, ctx.Err())
			case <-timer.C:
			}
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("slot %d: %w", slot+1, err)
			}
		}
		p.done++
	}
	return nil
}

func TestStartupWriteReadinessAllowsSlowSlot(t *testing.T) {
	probe := &slowWriteProbe{}
	probe.delay = clusterWriteReadyProbeBudget(probe.Snapshot()) + 50*time.Millisecond
	a := &App{cluster: probe}
	a.cfg.Cluster.Timeouts.Start = 2 * probe.delay
	if ready, report := a.readyzReport(t.Context()); ready || probe.done != 3 {
		t.Fatalf("running readiness = %v (%v), completed %d writes", ready, report, probe.done)
	}
	probe.done = 0
	if err := a.waitClusterWriteReady(t.Context()); err != nil || probe.done != 4 {
		t.Fatalf("startup readiness = %v, completed %d writes", err, probe.done)
	}
}

func TestStartupWriteReadinessHonorsCancellation(t *testing.T) {
	t.Run("caller cancellation during last slot", func(t *testing.T) {
		probe := &slowWriteProbe{delay: time.Minute, last: make(chan struct{})}
		a := &App{cluster: probe}
		a.cfg.Cluster.Timeouts.Start = 5 * time.Second
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() {
			select {
			case <-probe.last:
				cancel()
			case <-ctx.Done():
			}
		}()
		if err := a.waitClusterWriteReady(ctx); !errors.Is(err, context.Canceled) || probe.done != 3 {
			t.Fatalf("startup readiness = %v, completed %d writes", err, probe.done)
		}
	})
	t.Run("configured deadline", func(t *testing.T) {
		probe := &slowWriteProbe{delay: time.Minute}
		a := &App{cluster: probe}
		a.cfg.Cluster.Timeouts.Start = 50 * time.Millisecond
		if err := a.waitClusterWriteReady(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("startup readiness = %v, completed %d writes", err, probe.done)
		}
	})
}
