# Device search over HTTP

29 December 2026 · [OpenAPI](openapi.yaml) · [Go equivalent](public-api.md)

## Start with a scope

Start the [local service](operations.md#zero-config-policy). Run the following in a second shell from the same directory with curl and jq. This example searches the unassigned root. Change `unassigned` to `managed` to search the other root. The temporary file contains a readable inventory reference and is removed on exit.

```sh
(
  set -eu
  set +x
  umask 077
  request_file=$(mktemp)
  trap 'rm -f "$request_file"' EXIT

  adapter_http() {
    printf 'Authorization: Bearer %s\n' "$(cat ./adapter/operator.token)" |
      curl --noproxy '*' --fail-with-body --silent --show-error \
        --cacert ./adapter/tls.crt --header @- "$@"
  }

  adapter_http https://127.0.0.1:8443/v1/groups/roots |
    jq -e '.items[] | select(.role == "unassigned") |
      {group: .ref, fields: ["display_name"], limit: 1}' > "$request_file"

  adapter_http --header 'Content-Type: application/json' \
    --data-binary "@$request_file" https://127.0.0.1:8443/v1/devices/search
)
```

`GET /v1/groups/roots` returns the managed and unassigned entry points in that order. Select by role. Localized names and numeric group IDs can differ. The operator must be authorized for both roots. A saved group reference can be used as the first request after a restart with the same configuration.

`POST /v1/devices/search` takes one JSON object. The group is required. Omitting `fields` selects `display_name`, `fqdn`, `status` and `last_seen`. Send a nonempty subset for a smaller response. Status contains `state` (ok, critical, warning or unknown). Only unknown states include `raw_code`. Last seen is the UTC time of last visibility to KSC. KSC may supply a single label as the FQDN. Omit `limit` for the configured default. Requests with unknown fields, duplicates, explicit nulls or query parameters fail validation. KSC orders by its unique host key. To sort primarily by display name, send `"sort":[{"field":"display_name","order":"asc"}]`. Use `desc` to reverse the primary ordering. The host key breaks ties.

Use `filter` for one comparison. For a conjunction pass `and` with one to seven comparisons, each on a distinct field. Omit `filter` when using `and`. Conditions apply on KSC before the result limit. You can filter by fields omitted from the projection.

```json
{"group":"<group reference>","recursive":true,"and":[{"field":"status","op":"eq","value":"warning"},{"field":"last_seen","op":"lt","value":"2026-12-24T05:10:00Z"}],"fields":["display_name","group","connection","last_agent_connection"]}
```

Equality (`eq`) is available for display name, FQDN, agent version, OS name, IPv4 address and status. Status must be `ok`, `critical` or `warning`. The string comparison follows KSC rules. The IPv4 address must be a nonzero dotted decimal address. The only time filter is `last_seen` with `lt` and an RFC 3339 timestamp at whole seconds with an explicit zone. Equality at the cutoff and missing timestamps do not match.

The value must contain 1–256 Unicode code points. The adapter rejects C0 and C1 controls, DEL and the [KSC wildcard characters](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00002.html) `?`, `*`, `[` and `]` before dispatch. Send quotes as ordinary JSON string content. The adapter handles KSC quoting. Unsupported predicates return 422.

Each returned device includes `origin: standalone` and either `ref` or `unresolved: identity_unresolved`. An empty projected string is a value. If the property was missing or explicitly null, the row carries an issue with reason `unknown` or `null`. References contain readable identifiers. Keep them out of logs.

## Lookup by reference

Send the returned reference in `GET /v1/devices/{ref}` without a body. For a narrow projection use `?fields=display_name,group,connection,agent_version,last_agent_connection`. Redact the path in proxy logs. The response is a single device with the default projection. The adapter verifies the current host key, agent instance, server and group access. An inaccessible or replaced device returns 404. The lookup never enumerates the group.

## Reading a device profile

The extra fields follow the [KSC 17 host attributes](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00012.html). Request only the fields needed for the current question.

| Field | Observation |
| --- | --- |
| `connection` | KSC visibility, Network Agent installation and activity flags. Visibility alone cannot establish that an operation will succeed. |
| `unassigned`, `managed_by_other_server` | Placement in the unassigned tree and evidence of another manager. Check the agent separately. |
| `agent_version`, `last_agent_connection` | Agent build and last connection to KSC. An empty build carries no version information. The connection timestamp does not prove synchronization. |
| `os`, `os_version`, `architecture`, `ipv4` | OS label, KSC-reported version, CPU architecture and recorded IPv4. On Linux, `os_version` is `Linux kernel a.b.c.d`, decoded from KSC's packed major/minor values. It describes the kernel, not a distribution or its release; the adapter does not infer a distribution from the kernel string. For Windows, it is the KSC major.minor version with the build appended only when KSC supplies it. A zero is retained only when encoded by KSC; missing values are not defaulted. Unsupported or incomplete version data remains unknown. Hardware and addresses can change. |
| `info_updated_at` | KSC's last update time for the host record. It is not last visibility, Network Agent connection, synchronization, product inventory or policy freshness. |
| `created_at` | Creation time of this KSC record. Group membership may date from a different event. |

## Child navigation

Use a reference from `GET /v1/groups/roots` or `GET /v1/groups/{ref}/children`. Search includes direct members by default. To include descendants, request a branch explicitly.

```json
{"group":"<group reference>","recursive":true,"fields":["display_name","group"],"limit":25}
```

The optional `group` field includes a reference and, for descendants, a path of names relative to the selected group. Treat names as labels and refresh [child references](resource-references.md#child-group-release-gate) when the hierarchy changes. The adapter checks each resolved group before requesting hosts. The current server is the only source. A missing grant, malformed tree or branch above 1,024 groups including the root or 32 levels deep cannot yield a complete count. Narrow the scope if it exceeds the budget.

## Field discovery

Use `GET /v1/devices/fields?name=display_name&use=select&include=constraints` with the operator token. Name and use combine with AND. The response describes adapter capabilities without contacting KSC. Search still checks the group and current authority.

```json
{"items":[{"id":"display_name","type":"string","operators":["eq"],"constraints":{"minLength":1,"maxLength":256,"pattern":"^[^?*\\[\\]\\x00-\\x1f\\x7f-\\x9f]+$"},"sortable":true}],"returned":1,"coverage":"complete","has_more":false}
```

Omit all parameters for the enabled catalog. Name is exact and case-sensitive (1–64 Unicode code points). Unknown names and valid uses with no matches return a complete empty list. Supported uses are `select`, `filter` and `sort`. Only display_name supports sorting. Request `include=constraints` with an exact string field name to include literal restrictions. Empty or repeated values, other parameters and invalid uses return 422. Additional filters, sort keys and other projections require [separate checks](quality-and-release.md#review-regression-checks). The adapter never emulates unsupported filters with an inventory scan.

## Work and result bounds

The default is the smaller of 50 and `max_rows`. Explicit HTTP limits are integers from 1 through 100 within that configured ceiling. A row cap limits collection size. KSC execution time also depends on the server and inventory.

1. Authenticate and authorize the requested scope, predicate and projection. Verify the reference and resolve the current group ID. Recheck the resolved scope before FindHosts.
2. Request an ordered window up to `offset + limit + 1` members and read at most `limit + 1` rows in the primary server context. Advance by the actual chunk count. A short chunk alone does not establish exhaustion.
3. Validate group and server ownership on all observed rows including the extra one. Discard the whole page on contradiction. Release each known accessor under a finite cleanup deadline.
4. Return at most `limit` rows. `returned` equals the item count. Pass `next_offset` as `offset` with the same scope, filters, ordering and projection. Each request opens a fresh result. Changes can shift page boundaries. Restart if consistent membership matters. A complete last page covers only its remaining range. When a truncated page has no continuation, narrow the scope.

To count without fetching device rows, send `{"group":"<group reference>","count_only":true}`. Group scope and filters still apply. Omit projection, sorting, limit and offset. KSC supplies the visible total. A count above 100,000 yields `minimum_total: 100001` with truncated coverage and no exact total. This is also the limit for paging. No native handle leaves the request.

| Evidence | coverage | has_more |
| --- | --- | --- |
| The bounded result was exhausted with all matches delivered | complete | false |
| An additional authorized match was observed | truncated | true |
| Only a lower bound is available for a count | truncated | omitted |
| Traversal stopped making progress before exhaustion could be established | unknown | omitted |
| A later read failed after usable rows arrived | partial | omitted |

Coverage applies only to rows KSC makes visible to the configured account. An empty `complete` page cannot establish that the group contains no devices. A [restricted reader](standalone-validation.md#changes-in-visibility-during-a-session) could still see both roots while KSC filtered out every device in one of them.

Inspect `coverage` even on HTTP 200. Partial pages include a structured `error`. Independent `warnings` report unconfirmed cleanup. A failed operation with no usable data returns a problem. The [lab record](standalone-validation.md#adapter-verification) shows how the limit affected two observed devices.

## Failure examples

A request with an explicit zero limit receives HTTP 422 and `application/problem+json`. The request ID also appears in the `X-Request-ID` header.

```json
{
  "type": "urn:ksc-api-adapter:problem:invalid_request",
  "title": "Limit must be positive",
  "status": 422,
  "code": "invalid_request",
  "path": "limit",
  "request_id": "req_example"
}
```

| HTTP | Meaning |
| --- | --- |
| 401 / 403 | Missing or invalid operator token / operation denied |
| 404 | Unknown route, invalid tag, missing or inaccessible resource |
| 405 | Wrong method, with `Allow` |
| 413 / 415 | Body over 1 MiB / unsupported media type or content coding |
| 422 | Invalid query, reference syntax, JSON, projection or limit |
| 429 | Native response-byte or RPC budget exceeded |
| 500 | Internal failure |
| 502 | KSC protocol, TLS or configured authentication failure |
| 503 | Upstream unavailable, service saturated, draining or request cancelled |
| 504 | Ordinary deadline exceeded, including time queued |

The [REST error contract](rest-conventions.md#failures-and-diagnostics) applies to all routes. A configured login failure never challenges the HTTP caller for KSC credentials. No general retry or fallback identity is used.
