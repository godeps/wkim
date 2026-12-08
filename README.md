# wkim

Embeddable WuKongIM server runtime for Go applications. `wkim` packages a
**fixed upstream WuKongIM source revision** with a small, reviewable set of
private-gateway and cross-platform patches. Applications import it as a library;
there is no separate wkim daemon to install.

> 中文简介：wkim 将固定版本的 WuKongIM 服务端源码及必要补丁独立成可复用的 Go 模块。IM 协议、存储与服务生命周期归 wkim；用户身份、租户权限、业务消息和交互归接入应用。它不是 WuKongIM 官方发行版。

**Independent fork/packaging project. Not affiliated with or endorsed by the
[WuKongIM project](https://github.com/WuKongIM/WuKongIM).** Upstream material
remains under Apache-2.0; see [LICENSE](LICENSE) and
[PROVENANCE.md](PROVENANCE.md).

## Version and scope

| Item | Value |
| --- | --- |
| Go module | `github.com/godeps/wkim` |
| Published module version | `v0.1.0` (commit `356ced3097525bf5e61af5c20dcc4e656858c44e`) |
| Upstream baseline | WuKongIM `v3.1.0` (`4b68a2092ee347ab24a0df7ba5557e2e7d78dd7f`) |
| Required Go version | `1.27.4` (per `go.mod`) |
| Included | Native WKProto, embedded server lifecycle, message persistence, cluster/storage, gateway and private API hooks, Windows portability patches |
| Not included | User accounts, tenant authorization, Agent logic, business message ledger, application UI, or the browser JavaScript SDK |

The first release preserves the upstream wire and storage formats. It does
**not** automatically migrate an application's data, enable a public IM endpoint,
or supply a safe identity provider. Changes in future upstream pins are explicit
versioned releases, not automatic synchronization with upstream `main`.

## Install

Access to the private `godeps` GitHub organization and a working Git credential
are required. From an application with a Go module:

```sh
GOPRIVATE='github.com/godeps/*' go get github.com/godeps/wkim@v0.1.0
```

Use an **immutable version** in `go.mod` / `go.sum`. Do not rely on a checked-out
`main` branch, a `replace` pointing to a developer machine, or edits to the Go
module cache. For local work, run from a clean Go workspace (`GOWORK=off`) when
verifying that a consumer really resolves the published release.

## Embed in a Go application

The public API is deliberately small:

| API | Purpose |
| --- | --- |
| `StartWithGateway(ctx, configPath, policy)` | Start WuKongIM with application-supplied gateway checks |
| `Start(ctx, configPath)` | Start without an application gateway policy; **do not use it as a shortcut for production authorization** |
| `(*Server).ListenerAddr(name)` | Get the bound address of a configured gateway listener |
| `(*Server).PrivateAPIHandler()` | Obtain the internal HTTP handler; **never mount it on an unauthenticated/public route** |
| `(*Server).Stop(ctx)` | Drain and stop the node |

Example adapter with required callbacks supplied by the host application:

```go
package embeddedim

import (
    "context"

    "github.com/godeps/wkim"
)

func Start(
    ctx context.Context,
    configPath string,
    authorize func(context.Context, string, string) bool,
    admit func(uid, channel, clientMsgNo string, payload []byte) bool,
) (*wkim.Server, error) {
    return wkim.StartWithGateway(ctx, configPath, wkim.GatewayPolicy{
        AuthorizeSession: authorize,
        Allow:            admit,
        PrivateAPI:       true,
    })
}
```

`authorize` must validate the caller's live session and its relationship to
the supplied UID; `admit` must verify the message recipient, operation ID and
application permissions. The application is responsible for rejecting missing
or revoked authorization. The callbacks above are **interfaces**, not a built-in
auth implementation. Keep the returned server alive until shutdown and call
`Stop` with a bounded context after the host stops accepting new work.

Other `GatewayPolicy` hooks support scoped send permits (`AcquireSession` /
`Acquire`), committed-message notification (`Committed` /
`CommittedSequence`) and payload filtering (`MaskPayload`). See
[`internal/access/gateway/assistant_gateway.go`](internal/access/gateway/assistant_gateway.go)
for the implemented callback contract. `PrivateAPI` does not authenticate an
application's public HTTP endpoints for it.

### Private single-node configuration

`StartWithGateway` takes a path to the WuKongIM TOML config. Below is an
**illustrative loopback-only** configuration, using the same essential config
keys as the Hobby embedding. Choose a unique writable data directory and an
available private cluster port before starting:

```toml
[node]
id = 1
data_dir = "/var/lib/my-app/wkim/data"

[cluster]
listen_addr = "127.0.0.1:19090"
nodes = [{id=1,addr="127.0.0.1:19090"}]
start_timeout = "30s"
initial_slot_count = 4
hash_slot_count = 256
slot_replica_n = 1
channel_replica_n = 1

[gateway]
token_auth_on = true
listeners = [{name="private-ws",network="websocket",address="127.0.0.1:0",transport="gnet",protocol="wkproto"}]

[plugin]
enable = false

[log]
level = "warn"
dir = "/var/lib/my-app/wkim/logs"
```

The host may look up the listener with `server.ListenerAddr("private-ws")`,
then expose only its own authenticated bridge to the browser. In distributed
setups, each IM node needs a **distinct** data directory and stable node ID;
cluster/private-API communication needs an isolated, authenticated network.
For a concrete multi-node consumer topology, see
[Hobby shared IM deployment](https://github.com/saker-ai/hobby/blob/main/docs/shared-im.md).

## Ownership and security boundaries

- **wkim owns:** the native server, WKProto framing, message storage, cluster,
  transport, gateway hooks, generic portability changes and upstream source
  provenance.
- **The consuming application owns:** user/session identity, access control,
  per-user and per-tenant isolation, idempotent operation IDs, business effects,
  durable receipts/reconciliation, reverse proxies, HTTPS/TLS and its UI.
- **Browser SDK:** stays with the upstream WuKongIM JavaScript project; this
  module is the Go **server**, not a browser SDK fork.

Keep data paths and node identity stable during upgrades. Do not expose the
native gateway or private API directly to untrusted clients, and do not infer
that a successful WKProto connection implies business authorization. Any
real-data cutover requires a verified backup, send/ack and reconnect checks,
recovery/deduplication validation and a tested rollback strategy.

## Repository map

| Path | Responsibility |
| --- | --- |
| [`server.go`](server.go) | Public embeddable server API |
| [`internal/`](internal/) and [`pkg/`](pkg/) | Pinned upstream source and maintained adaptations |
| [`upstream-files.json`](upstream-files.json) | File manifest of imported upstream dependency closure |
| [`assistant-gateway.patch`](assistant-gateway.patch) | Host-controlled session and message admission, post-commit notifications |
| [`windows-portability.patch`](windows-portability.patch) | Cross-platform files, networking and storage support |
| [`upstream-followups.patch`](upstream-followups.patch) | Other maintained lifecycle, gateway and portability changes |
| [`scripts/sync-wukongim.py`](scripts/sync-wukongim.py) | Rebuild the source tree from the exact pinned upstream commit |
| [`scripts/verify-replay.py`](scripts/verify-replay.py) | Independently replay patches and compare every resulting file's SHA-256 |
| [`PROVENANCE.md`](PROVENANCE.md) | Authoritative source pin, patch order and release-evidence requirements |
| [`AGENTS.md`](AGENTS.md) | Engineering ownership rules for maintainers and coding agents |

Historical patches under `patches/history/` exist **for audit only**. They are
superseded and must not be applied in addition to the three current patch files.
Embedded upstream documentation or web assets are retained as part of the
source/asset closure; do not delete them solely to shorten the repository.

## Verify a checkout

With Go 1.27.4 and required dependencies available:

```sh
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go build ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
```

A successful Windows cross-build is **not** proof of end-to-end Windows runtime
behavior. Exercise the real IM listener, storage, session revocation and restart
on each target platform when accepting a release.

To verify the pinned source and every maintained patch independently:

```sh
git clone --depth 1 --branch v3.1.0 https://github.com/WuKongIM/WuKongIM.git /tmp/wukongim-v3.1.0
python3 scripts/verify-replay.py /tmp/wukongim-v3.1.0
```

The verifier rejects an incorrect upstream HEAD or modified tracked files and
compares the replayed `internal/` and `pkg/` tree against this checkout. The
published extraction records **1,646 upstream files** and **1,666 resulting
source/asset files** after patches. See
[PROVENANCE.md](PROVENANCE.md) for the source-reconstruction and patch lifecycle.

Consumer-side checks are a separate gate, not replaced by `go test ./...` here.
For Hobby, run its `internal/im` integration tests and the actual WKProto
send/SENDACK/reconnect, persistence, duplicate suppression, restart and
same-data-directory rollback scenarios. The official-server upgrade test needs
an authentic WuKongIM binary, not a mock.

## Updating and releasing

1. Record the upstream tag and **exact commit**; use a clean upstream checkout.
2. Review protocol, persisted formats, storage and platform changes. Update the
   import manifest and **three maintained patches** with the smallest necessary
   delta. Never mass-replace serialized protobuf or on-disk strings.
3. Run `scripts/verify-replay.py` and inspect the complete file/hash diff.
4. Run Linux tests/build, Windows cross-build, actual-platform and consumer IM
   acceptance, plus backup/rollback and existing-data upgrade tests where relevant.
5. Commit and publish a new **immutable semantic tag**. Do not move `v0.1.0` or
   any already published tag.
6. Upgrade consumers to that published version and update their `go.mod` and
   `go.sum`; remove redundant host-side engine patches.

Document reusable engine defects here, while keeping host-specific permissions,
business state and UX in the host repository. Upstream-compatible fixes should
be proposed to WuKongIM when practical.

## License and attribution

Original WuKongIM source and notices are retained under the
[Apache License 2.0](LICENSE). See the [upstream repository](https://github.com/WuKongIM/WuKongIM)
and [PROVENANCE.md](PROVENANCE.md) for source identity and patch ownership. The
project name `wkim` and the `godeps` import path do not imply official upstream
affiliation or endorsement.
