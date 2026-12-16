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

The verified result consists of 1,670 files under `internal/` and `pkg/`.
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

## Presence recovery / delivery budget follow-up (#3)

The v0.1.2 runtime retry did not remove retry ownership from the lower cluster
adapter. Its normal endpoint lookup could sleep and refresh up to 50 times,
while the durable delivery plan had only one 5-second context and three outer
attempts. A deterministic production-adapter regression demonstrates that a
successful sibling remains hidden until the shared context is canceled. A
second regression demonstrates that retrying a mixed UID group unchanged can
keep a proven-online recipient blocked by a different suspect UID.

Durable delivery now selects a single-round, exact-fence lookup capability and
owns retry itself. It pushes ready groups before another round and splits only
failed, retryable multi-recipient groups into individual UID groups on the
original target. No successful owner push or durable append is replayed.
The ordinary/transient lookup retains its prior retry behavior. Durable stale
leader/route/generation errors remain fail-closed at the current fence. Only
the next plan-owned attempt may resolve a current authority and perform a
single validated exact-target lookup; old proof is never accepted. Regression
tests cover that bounded handoff and ensure only unresolved recipients refresh.
This replaces hidden handoff retries with explicit bounded durable delivery.

An actual Directory fixture establishes that expiration of one UID blocks a
mixed UID lookup but not a proven sibling; equal old owner activity cannot
clear the suspect, newer owner-observed activity can, and obsolete authority
remains rejected. Recovery failure evidence now includes the post-scan and
suspect reconciliation stages, and terminal delivery retains provider metadata
and context expiry instead of losing the original failure during retry sleep.

Incident #3: subsequent correlation of the retained gateway and delivery
logs establishes two distinct connections for the same recipient, an older
connection remaining open until the gateway's 180-second idle timeout, and
a failed delivery within approximately two seconds of the inferred
90-second Directory TTL boundary. The new connection was still exchanging
PING/PONG. No historical in-memory snapshot survives, so this is a strongly
corroborated causal reconstruction, not an assertion of unique forensic
proof of the historical process state.

The exact wrapped provider failure is reproduced with the actual owner
registry, OwnerGeneration, Directory, and AuthorityRecovery, without
mocking presence results. The failure stage is post_scan_route_count:
one idle-but-not-yet-closed session leaves a suspect row, which prevents
complete proof for the entire UID even while a separate session is valid.

Durable target-batch lookup now carries explicit positive partial evidence
from a validated complete generation. Suspect identities are excluded;
stale, incomplete-generation, canceled, and malformed evidence is rejected.
Activation/conflict checks and offline proofs still require full evidence.
The delivery plan sends confirmed routes once per exact session identity
across bounded retries, without appending the message again or asserting
that the unresolved route is offline. The batch RPC retains the existing
wire envelope and uses a distinct status; old peers fail closed rather than
interpret partial evidence as complete. The old session is neither renewed
artificially nor closed solely on the basis of TTL. Tests exercise original
failure, old-session recovery/closure, revocation, malformed evidence,
RPC round-trip, and real encrypted WKProto RECV/RECVACK while the old
same-UID socket is still suspect. The native test advances the Directory
expiry clock deliberately, not the physical socket lifetime.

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

### Channel-aware assistant gateway

The opt-in embedded assistant gateway has a typed channel policy and
per-channel commit notification. Existing Person-only callbacks retain
their behavior. Native Thread SEND requires explicit canonical-channel
authorization plus live session acquisition; it never emits a legacy
account sequence notification. The encrypted two-thread regression checks
independent SENDACK/RECV/RECVACK sequences and denial of unknown or revoked
routes. No wire encoding, source pin, storage format, or upstream public
thread semantics change. The follow-up patch excludes generated test logs.

## Native idle socket and strict Presence registration

The route authority's default 90-second TTL could expire a silent WKProto
socket while its owner kept the socket active for 180 seconds. A same-UID
registration could then fail closed at `post_scan_route_count` until the old
socket finally closed. The owner gateway now caps the configured native read
idle timeout at about two thirds of the route TTL when the Presence expiration
worker is active. Defaults give the normal owner close and unregister path
30 seconds of headroom. A shorter existing timeout still applies. Negotiated
packet-protocol keepalives retain their own rules.

The native test shortens the TTL and crosses the actual expiration window
with a healthy heartbeat on a second socket. It verifies strict registration,
owner removal and 32 reconnects. A separate test forces unresolved presence
to verify strict registration denial, confirmed-sibling delivery, and
recovery after authenticated owner cleanup. There is no wire or disk format
change.

## Mobile SDK v4 transport

The opt-in mobilev4 package adds a bounded byte-stream peer and V4 RECV
stream-layout conversion. The existing server codec and WebSocket protocol
are unchanged. The embedding application owns TLS, session authentication
and authorization. The transport is reconstructed by upstream-followups.patch.
