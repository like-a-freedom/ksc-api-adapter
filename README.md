# KSC API adapter

> [!WARNING]
> **Unofficial community project for Kaspersky Security Center Linux 17.**
>
> Kaspersky does not maintain or endorse this project. The project has no affiliation with Kaspersky.
> Use it in a test environment. The default configuration allows reads only.

[![Latest release](https://img.shields.io/github/v/release/like-a-freedom/ksc-api-adapter)](https://github.com/like-a-freedom/ksc-api-adapter/releases/latest)
[![Adapter CI](https://github.com/like-a-freedom/ksc-api-adapter/actions/workflows/adapter.yml/badge.svg?branch=main)](https://github.com/like-a-freedom/ksc-api-adapter/actions/workflows/adapter.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/like-a-freedom/ksc-api-adapter.svg)](https://pkg.go.dev/github.com/like-a-freedom/ksc-api-adapter)
[![Go version](https://img.shields.io/github/go-mod/go-version/like-a-freedom/ksc-api-adapter)](go.mod)
[![Go coverage on Codecov](https://codecov.io/gh/like-a-freedom/ksc-api-adapter/branch/main/graph/badge.svg)](https://codecov.io/gh/like-a-freedom/ksc-api-adapter)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)

Use the Go client or run the HTTPS service to query devices, manage groups and work with tasks and policies.
The adapter handles KSC login, sessions and cleanup. HTTP clients can send each request independently.

[First request](#start-here) · [Go client](#go-client) · [Linux binaries](#linux-binaries) · [OpenAPI](docs/openapi.yaml) · [Documentation](docs/README.md)

## Start here

You need a KSC Linux 17 server, a restricted account and a private file that contains its password.
For the example below, give the account read access to both root groups.

### 1. Build the service

Use Go 1.27.5 or download a [Linux binary](#linux-binaries). The Go module has no third-party dependencies.

```sh
git clone https://github.com/like-a-freedom/ksc-api-adapter.git
cd ksc-api-adapter
go build -trimpath -o ksc-api-adapter ./cmd/ksc-api-adapter
```

### 2. Connect to KSC

Replace the example host, account and file paths. Use a verified CA certificate for your KSC server.
If the system already trusts that certificate, omit `--ca-file`.

```sh
./ksc-api-adapter init --dir ./adapter \
  --endpoint https://ksc.example.invalid:13299 --account reader \
  --password-file ./reader-password --ca-file ./verified-ksc.pem
./ksc-api-adapter serve --config ./adapter/config.json
```

Run `init` once. It saves the operator token, TLS key and other private files in `./adapter`.
To restart the service, run only the `serve` command.

### 3. Read the root groups

Open a second terminal in the same directory. Keep shell tracing off so the token stays out of logs.

```sh
set +x
printf 'Authorization: Bearer %s\\n' "$(cat ./adapter/operator.token)" |
  curl --noproxy '*' --fail-with-body --silent --show-error \
    --cacert ./adapter/tls.crt --header @- https://127.0.0.1:8443/v1/groups/roots
```

Look for `managed` and `unassigned` in the `items` array. Use the `ref` from either group to
[search a group or branch](docs/device-search-http.md). Check `coverage` before you use the results.
An empty group can still have devices in its subgroups.

If the request fails, check the [account, certificate and file permissions](docs/operations.md).
The local health check does not test the KSC login.

## Go client

Add the module to your Go project.

```sh
go get github.com/like-a-freedom/ksc-api-adapter@v0.1.1
```

Pass a [configured client](docs/public-api.md) to your application code.

```go
package inventory

import (
    "context"

    adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func Roots(ctx context.Context, client *adapter.Client) (adapter.RootPage, error) {
    return client.Groups().Roots(ctx)
}
```

## Common reads

| Task | HTTPS | Go |
| --- | --- | --- |
| Find the two roots | `GET /v1/groups/roots` | `client.Groups().Roots(ctx)` |
| List available fields and operators | `GET /v1/devices/fields` | `client.Devices().DescribeFields(ctx, query)` |
| Read a device by reference | `GET /v1/devices/{ref}` | `client.Devices().Get(ctx, ref, nil)` |
| Search or count devices in a group or branch | `POST /v1/devices/search` | `client.Devices().Search(ctx, query)` |

By default, search returns `display_name`, `fqdn`, `status` and `last_seen`.
You can select fields, filter by exact display name, order by display name and limit the result.

## Write access

Review the [write policy](docs/operations.md#enabling-writes) before you allow changes.
Grant only the operations your application needs. Check the [OpenAPI contract](docs/openapi.yaml)
for preview requests and version checks. If a write has an unknown outcome, check KSC before you retry.

The [verification record](docs/contract-review.md) and [lab results](docs/standalone-validation.md)
show what the tests covered. A [native method mapping](docs/native-coverage.md) alone does not confirm that an operation works on your server.

## Linux binaries

Open the [latest release](https://github.com/like-a-freedom/ksc-api-adapter/releases/latest).
Download the archive for your CPU and `SHA256SUMS` to an empty directory.

| Linux CPU | Archive |
| --- | --- |
| x86-64 | `ksc-api-adapter-linux-amd64.tar.gz` |
| ARM64 | `ksc-api-adapter-linux-arm64.tar.gz` |

Check the download before you extract it. For ARM64, change `amd64` to `arm64`.

```sh
set -e
archive=ksc-api-adapter-linux-amd64.tar.gz
sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify "$archive" --repo like-a-freedom/ksc-api-adapter
tar -xzf "$archive"
./ksc-api-adapter --help
```

Continue with [setup](#2-connect-to-ksc). See the [changelog](CHANGELOG.md) for release details.

For Docker, [build the images](docs/quality-and-release.md#local-linux-candidates) and [run the container](docs/operations.md#run-a-local-linux-image).

## Tests and coverage

```sh
go test -race -count=1 -tags=live -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

CI reports Go statement coverage in the job summary. The Codecov badge needs a [configured upload token](CONTRIBUTING.md#coverage). Download `go-coverage-<commit>` for the full profile.
Live tests require a [separate lab setup](docs/quality-and-release.md#ci-and-the-live-lab).
See [Contributing](CONTRIBUTING.md) for the other checks.
