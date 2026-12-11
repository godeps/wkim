# Source provenance and patch lifecycle

## Baseline and identity

- Original upstream: `github.com/WuKongIM/WuKongIM`
- Pinned source version: **v3.1.0**
- Exact official Git commit: `4b68a2092ee347ab24a0df7ba5557e2e7d78dd7f`
- Go module: `github.com/godeps/wkim`; root package: `wkim`
- Upstream license: **Apache-2.0**; preserve original headers and LICENSE.
- Maintainer owns only this module's integration, rebasing and release process,
  not the WuKongIM project or its original source code.

`upstream-files.json` records the 1,646 original upstream source and embedded
asset files selected by the dependency-closure importer. Their contents are
copied from the exact official commit except for Go import declarations:
imports under `github.com/WuKongIM/WuKongIM/...` are relocated to
`github.com/godeps/wkim/...`. **Serialized protobuf descriptors, stored
filenames, object IDs, and external protocol bytes must never be globally
rewritten to rename an import path.**

The verified result consists of 1,666 files under `internal/` and `pkg/`.
Their exact SHA-256 contents are deterministically reconstructed using the
three ordered patch files below.

## Maintained patches

1. `assistant-gateway.patch`: authenticated application-provided message
   admission, private gateway hooks and post-persistence notifications.
2. `windows-portability.patch`: Windows path/socket/file-publication and
   storage-support compatibility.
3. `upstream-followups.patch`: additional gateway, lifecycle, backup,
   diagnostics and portability source/tests not covered by the historical
   two patch manifests. Includes the manager security backport from upstream
   PR #1167 (https://github.com/WuKongIM/WuKongIM/pull/1167), constant-time
   password comparison and a stricter local startup rejection of missing or
   published example JWT signing material. The v3.1.0 source pin is unchanged.

The v0.1.1 delivery runtime could discard a committed online delivery plan
when an exact recipient presence lookup temporarily returned ErrRouteNotReady.
The followups patch adds bounded retry of only those unresolved durable
targets (at most three lookups with 50/100 ms backoff under the original
plan deadline). Successful siblings progress immediately and the original
committed envelope and authority fences are retained. Stale/NotLeader and
other permanent errors are not retried. A typed presence recovery failure
receipt is logged when available. No storage or protocol format changes;
history remains authoritative when the bounded online retry is exhausted.

These **three current patches are authoritative**, re-generated as disjoint
file diffs against the pristine, import-relocated official commit. They replace
the old patch hunks kept for historical audit under `patches/history/`:
the historical patches no longer replay cleanly because source has additional
changes; **do not apply them**.

To prove reproducibility without mutating the current tree:

```sh
git clone --depth 1 --branch v3.1.0 https://github.com/WuKongIM/WuKongIM.git /tmp/wukongim-v310
python3 scripts/verify-replay.py /tmp/wukongim-v310
```

The verifier checks the upstream commit/clean tracked state, imports only the
pinned transitive source closure, applies patches, and compares SHA-256 for
**every** source/asset file. Verification at extraction found no mismatches
across 1,666 files.

To update the pinned upstream, create a separate wkim worktree; update
`scripts/sync-wukongim.py`, regenerate and independently review each patch
against the new official source, then verify and run compatibility checks.
Never blindly force patches against a different upstream commit.

## Preserve embedding contracts

The root `StartWithGateway`, `Start`, `PrivateAPIHandler`,
`ListenerAddr` and `Stop` API is intentionally independent from Hobby.
`GatewayPolicy` supplies caller-controlled authentication and message
admission callbacks; **Hobby-specific account, tenant, Agent, tool, and
business-ledger code must not be introduced into this module**.

Keep storage formats and network protocol stable across extraction. Module
import relocation does not authorize rewriting disk keys, channel IDs, node
IDs, static assets or wire message IDs. A consumer must backup its state and
validate a real message send, ack, reconnect, receipt/deduplication and service
restart using the same data directory before switching its existing service.

## Release acceptance

- `CGO_ENABLED=0 go test ./...` and `CGO_ENABLED=0 go build ./...`
- `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`
- Exact upstream patch replay with `scripts/verify-replay.py`
- Consumer integration tests for user-ticket authorization, WKProto,
  durable message replay and duplicate suppression
- Data-compatible rollback path (consumer reverts to prior module build while
  retaining the same storage format and state)
- Publish an **immutable** tag and only then update consumers' `go.mod` /
  `go.sum`; no committed local `replace`.

This is a source fork/packaging module. It does not claim official WuKongIM
endorsement or redistribution rights beyond upstream's license.
