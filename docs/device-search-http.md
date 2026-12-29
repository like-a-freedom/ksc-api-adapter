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

`POST /v1/devices/search` takes one JSON object. The group is required. Omitting `fields` selects `display_name`, `fqdn`, `status` and `last_seen`. Send a nonempty subset for a smaller response. Status contains `state` (ok, critical, warning or unknown). Only unknown states include `raw_code`. Last seen is the UTC time of last visibility to KSC. Neither new field accepts a filter or sort. KSC may supply a single label as the FQDN. Omit `limit` for the configured default. Requests with unknown fields, duplicates, explicit nulls or query parameters fail validation. KSC orders by its unique host key. To sort primarily by display name, send `"sort":[{"field":"display_name","order":"asc"}]`. Use `desc` to reverse the primary ordering. The host key breaks ties.

Use one optional predicate. KSC applies its native equality comparison together with the selected group scope before the row limit. Case comparison follows KSC. The field used in the predicate need not be returned.

```json
{"group":"<root reference>","fields":["fqdn"],"filter":{"field":"display_name","op":"eq","value":"workstation-1"}}
```

The value must contain 1–256 Unicode code points. The adapter rejects C0 and C1 controls, DEL and the [KSC wildcard characters](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00002.html) `?`, `*`, `[` and `]` before dispatch. Send quotes as ordinary JSON string content. The adapter handles KSC quoting. Unsupported predicates return 422.

Each returned device includes `origin: standalone` and either `ref` or `unresolved: identity_unresolved`. An empty projected string is a value. If the property was missing or explicitly null, the row carries an issue with reason `unknown` or `null`. References contain readable identifiers. Keep them out of logs.

## Lookup by reference

Send the returned reference in `GET /v1/devices/{ref}` without a query or body. Redact the path in proxy logs. The response is a single device with the default projection. The adapter verifies the current host key, agent instance, server and group access. An inaccessible or replaced device returns 404. The lookup never enumerates the group.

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

Omit all parameters for the enabled catalog. Name is exact and case-sensitive (1–64 Unicode code points). Unknown names and valid uses with no matches return a complete empty list. Supported uses are `select`, `filter` and `sort`. Only `display_name` supports `eq`. Only display_name supports sorting. Request `include=constraints` with an exact name to include literal restrictions. Empty or repeated values, other parameters and invalid uses return 422. Additional filters, sort keys and other projections require [separate checks](quality-and-release.md#review-regression-checks). The adapter never emulates unsupported filters with an inventory scan.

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
