# wkim

**wkim** is a reusable, embeddable Go module built from the upstream
[WuKongIM](https://github.com/WuKongIM/WuKongIM) server source, with
auditable private-gateway and Windows portability patches.

- Module: `github.com/godeps/wkim`
- Source baseline: **WuKongIM v3.1.0**, commit `4b68a2092ee347ab24a0df7ba5557e2e7d78dd7f`
- Go package: `wkim`
- Scope: server lifecycle, native WKProto, message persistence, cluster/storage,
  protected gateway hooks and platform support
- Relationship: **independent community implementation**, not an official WuKongIM release
- License: upstream Apache-2.0. Retain upstream copyright and license notices.

## Go integration

```go
import wkim "github.com/godeps/wkim"

node, err := wkim.StartWithGateway(ctx, privateConfigPath, wkim.GatewayPolicy{
    // Only host-owned identity, message admission and delivery callbacks.
})
if err != nil {
    return err
}
defer node.Stop(context.Background())

privateHandler := node.PrivateAPIHandler()
// Bind privateHandler only behind a trusted, authenticated listener.
_ = privateHandler
```

The host application (Hobby, Peek, or another service) owns its users,
session-to-channel mapping, account authorization, business operation IDs,
tenant isolation and product UX. wkim owns IM protocol, server runtime,
storage, upstream parity and the generic gateway hook contract.

**Do not embed Hobby business permissions or tenant policy inside wkim.**
The host passes an explicit policy to `StartWithGateway` and remains
responsible for its enforcement. Preserving source inside a reusable module
does not grant implicit network exposure or admin privileges.

## Provenance and reproducibility

`upstream-files.json` lists the copied, immutable upstream dependency closure
of Go packages and required embedded assets. `scripts/sync-wukongim.py`
checks the exact upstream Git commit, rewrites **Go import declarations**
without modifying protobuf descriptors or persisted paths, and reapplies the
maintained patch set. Patch files are reviewable source deltas, not runtime
download operations. See `PROVENANCE.md` for the exact patch record and
verification procedure. To verify source replay without modifying this repository:

```sh
python3 scripts/verify-replay.py /path/to/pinned/WuKongIM-v3.1.0
```

The pinned release is not silently rebased on WuKongIM's latest main.
Upgrade only after running official storage compatibility tests, native
protocol send/receive/ack/reconnect, duplicate suppression, restart and
Windows builds. Keep the pin and library release immutable.

## Verify

```sh
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go build ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
```

On the embedding host, validate existing IM storage and one real message
delivery/restart against the published module. Never use a dummy fixture
as proof of production storage compatibility.

## Code ownership

Fix reusable WuKongIM engine/protocol/storage/portability issues here.
Maintain the smallest upstream patch delta and seek upstream contribution
when feasible. Keep Hobby-specific authentication, chat state, UI and
business ledger code in Hobby. Publish a new **immutable semantic version**
of wkim before changing consuming projects.

This module is separate from `github.com/WuKongIM/WuKongIM`.
Neither the project name nor its import path implies original upstream
endorsement.
