# Changelog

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
