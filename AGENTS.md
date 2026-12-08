# wkim engineering ownership

This repository owns the **reusable embedded WuKongIM server module**, not
Hobby business logic.

- Preserve the official pinned WuKongIM v3.1.0 source and Apache-2.0 license.
  Read PROVENANCE.md before modifying any internal/ or pkg/ files.
- Keep generic WKProto, storage, transport, cluster, gateway hooks and Windows
  portability here. Hobby must handle its own user identities, account
  sessions, tenant permissions, Agent tools, business operation ledger and UX.
- Every upstream sync starts from the exact official commit and clean tree.
  Update the 3 current patches, then run scripts/verify-replay.py to prove
  all file SHA-256 hashes match the checked-in source. Historical patches under
  patches/history are audit-only, NOT part of the replay chain.
- Do not silently update the source pin, rewrite embedded protobuf descriptors
  or disk-format IDs, or add a generic host-dependent import to this module.
- Any change to native storage or WKProto must include rollback, restart,
  send/ack, dedup, and existing-data upgrade evidence.
- Run Linux tests, pure Go Linux/Windows builds, patch replay and Hobby
  integration checks before an immutable semantic tag is published.
- Keep Go import declarations in the github.com/godeps/wkim module namespace.
  Do not mutate downstream module caches or commit local absolute-path replace.
- No private customer data, credentials, personal test DBs or font binaries
  should ever enter this repository.
