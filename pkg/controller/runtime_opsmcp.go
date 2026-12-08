// Modified for wkim: relocated pinned WuKongIM Go imports.
package controller

import (
	"context"
	"time"

	"github.com/godeps/wkim/pkg/controller/command"
)

// ReplaceOpsMCPState proposes one bounded revision-fenced MCP desired-state replacement.
func (r *Runtime) ReplaceOpsMCPState(ctx context.Context, expectedRevision uint64, replacement OpsMCPState) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	service := r.raftService()
	if service == nil {
		return ErrNotStarted
	}
	nowFunc := r.cfg.Now
	if nowFunc == nil {
		nowFunc = time.Now
	}
	opsMCP := replacement.Clone()
	_, err := service.ProposeResult(ctx, command.Command{
		Kind:             command.KindReplaceOpsMCPState,
		IssuedAt:         nowFunc().UTC(),
		ExpectedRevision: &expectedRevision,
		OpsMCP:           &opsMCP,
	})
	if err != nil {
		return err
	}
	return r.publishFromState(ctx)
}
