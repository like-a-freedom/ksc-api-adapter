# Changelog

## [0.2.0] - 2026-12-29

### Added

- Add safe deployment task workflows, manual installation previews, and creation receipts distinguishing manual schedule, `start_requested: false`, and execution history counters (`created_not_started`, `created_with_past_execution`, `created_history_unknown`).
- Add read-only policy settings views, software inventory reads, bounded license and host observation views, device OS metadata projections, device account resolution, certificate metadata inspection without raw certificate bytes, and conditional per-device tag updates.
- Add scoped group task searches, bounded task results/history evidence, saved computer selection filtering, recursive authorized device branch search, paginated child group reads, and batched fixed-device move previews and rechecks.
- Document administration, deployment, and policy-settings workflows and expand the OpenAPI 3.1 contract and verification suite.

### Fixed

- Fingerprint and authorize authoritative task groups for fixed assignments, enforce the single-package readback rule on manual installation verification, and fail closed with `outcome_unknown` when post-create checks fail.
- Enforce pre-dispatch RPC budget checks on manual installations and deployment task runs, support budgeted multi-chunk fixed-target verification, emit `Retry-After` on pipeline `Resolve` 429/503 responses, and mark pre-flight `doRPC` failures non-replay-unsafe.
- Require `If-Match` and typed `200` responses for task control writes (`suspend`, `resume`, `cancel`) with `TaskRef` path schemas, preserve task statistics counter availability, and reject oversized resource references.
- Recheck task, child-group, and root-reference authorization across reads, handle package archive options and creation receipts, stabilize task host result pages, and map `Tasks.RunTask` `KLSTD 1184`/`1186` errors cleanly.

### Docs

- Replace local usernames and obsolete external test references in documentation.

[0.2.0]: https://github.com/like-a-freedom/ksc-api-adapter/releases/tag/v0.2.0

## [0.1.1] - 2026-12-28

### Fixed

- Map raw native transport failures to upstream `502` problems instead of internal `500` errors on generic write routes.

### Tests

- Raise Go statement coverage above 80% with end-to-end drive tests that assert zero panics, valid problem responses and no `500` errors across the client facades and HTTP routes.

[0.1.1]: https://github.com/like-a-freedom/ksc-api-adapter/releases/tag/v0.1.1

## [0.1.0] - 2026-12-28

### Added

- Use the Go client or HTTPS service to read KSC Linux 17 inventory, tasks and policies.
- Select device fields and search direct members of the managed or unassigned root.
- Enable changes through an explicit policy and a dedicated audit log. Check each operation in the OpenAPI contract for preview and version requirements.
- Download Linux archives for x86-64 and ARM64 with the API contract, build record and SHA-256 checksums.

[0.1.0]: https://github.com/like-a-freedom/ksc-api-adapter/releases/tag/v0.1.0
