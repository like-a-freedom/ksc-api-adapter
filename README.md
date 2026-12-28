# ksc-api-adapter

This Go module and HTTPS service connect to Kaspersky Security Center Linux 17. This community project has no affiliation with Kaspersky.

Go applications can import `github.com/like-a-freedom/ksc-api-adapter`. Other clients can use the [HTTP API](docs/openapi.yaml). Both use the same operation catalog and access policy.

The default policy permits reads. See [enabling writes](docs/operations.md#enabling-writes) and the [verification record](docs/contract-review.md) before granting write access.

## Linux binaries

Choose a successful [Adapter CI run](https://github.com/like-a-freedom/ksc-api-adapter/actions/workflows/adapter.yml) on `main`. Download the `linux-<commit>` artifact within 30 days. Unzip it and open the directory named after the first 12 characters of the commit ID.

Run `sha256sum --check SHA256SUMS`. Extract `ksc-api-adapter-linux-amd64.tar.gz` for x86-64 or `ksc-api-adapter-linux-arm64.tar.gz` for ARM64. Run `./ksc-api-adapter --help` to check the installation. CI builds are unsigned.

## Common reads

| HTTP | Go | Result |
| --- | --- | --- |
| `GET /v1/groups/roots` | `client.Groups().Roots(ctx)` | Managed and unassigned roots with stable references |
| `GET /v1/devices/fields` | `client.Devices().DescribeFields(ctx, query)` | Enabled fields by name and intended use |
| `GET /v1/devices/{ref}` | `client.Devices().Get(ctx, ref, nil)` | One current device with verified identity and group access |
| `POST /v1/devices/search` | `client.Devices().Search(ctx, query)` | Direct members of one root with display names, identity evidence and coverage |

Search accepts `group`, optional `fields` (defaults to `display_name`, `fqdn`, `status` and `last_seen`), an optional `display_name` equality filter, native display name ordering and optional `limit`. Always inspect `coverage`. An empty root says nothing about subgroups. The server owns KSC sessions and result handles. Each HTTP request can run on a fresh instance with the same configuration.

## Start here

Build the service from the root of this repository.

Build with Go 1.27.5. The adapter has no third-party Go dependencies.

```sh
go build -trimpath -o ksc-api-adapter ./cmd/ksc-api-adapter
go test -race -count=1 ./...
```

Follow [local setup](docs/operations.md) for `init`, `serve` and `healthcheck`. For Docker, [build both Linux images](docs/quality-and-release.md#local-linux-candidates) and [start the local container](docs/operations.md#run-a-local-linux-image). Then try the [bounded search](docs/device-search-http.md). The server exposes local liveness and readiness probes. A probe does not test the KSC account.

- [OpenAPI](docs/openapi.yaml) and [Go usage](docs/public-api.md) describe the implemented profile.
- [KSC 17 lab results](docs/standalone-validation.md#adapter-verification) and [verification commands](docs/quality-and-release.md#evidence-per-change) separate tested configurations from release requirements.
- The [documentation index](docs/README.md) links to the architecture and longer-term design. Richer filters, and MCP remain future work.
