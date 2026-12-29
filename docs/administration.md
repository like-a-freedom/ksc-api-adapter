# Administration client workflows

Use the configured operator token over verified HTTPS. Every path below is relative to `/v1`. The [OpenAPI document](openapi.yaml) describes the input and result types. Keep references within the authorized client. A reference can contain readable inventory identifiers. It does not grant access.

For deployment package and task views, task dispatch, and manual installation previews, see [Deployment tasks](deployments.md). For group policy assignments, profile revisions, and the supported setting observation, see [Policy settings](policy-settings.md).

Write requests are not retried automatically. If a response leaves the outcome uncertain, read the current object and reconcile it before sending another write.

## Follow an existing object

| Start with | What to use next |
|---|---|
| `GET queries/by-type?type=1` | Read a computer selection at `GET queries/{ref}`. Type 2 selects events. Specify exactly one type |
| `GET groups/{ref}/policies` or `GET groups/{ref}/policies/effective` | Pass the item's policy reference to `GET policies/{ref}`. Check each presence flag before interpreting a false value. Neither list proves application on a device |
| `GET packages` or `GET packages/v2` | Use the item reference at `GET packages/{ref}` |
| `GET topology/servers` or `GET topology/vservers` | Use the reference with the matching detail route. Discovering a server does not switch the scope of device queries |
| `GET devices/{ref}/tasks` | The existing ID array is preserved in `items`. For position i, use `refs[i]` with `GET tasks/{ref}` or `GET tasks/{ref}/stats` |
| `POST tasks/resolve` with a known `prts_task_id` | Use the returned `ref` for the group task. A storage ID is not a universal lookup key |

A list can omit a reference if KSC supplied no usable identifier. Use the complete `ref` as returned, including its type prefix. A numeric ID cannot replace it. On a 404, refresh the list with the same operator. The object may have changed or become inaccessible. Never infer absence from a denial.

## Read certificate dates

Use `GET server/cert-pool/metadata?nFunction=4` for the issuer and UTC validity period. An observed certificate describes one pool function. The dates do not establish trust or identify the certificate a remote peer currently serves. If KSC returns no certificate, the state is `unknown`. Malformed public material results in a sanitized upstream error.

The [KSC pool functions](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00487.html) cover iOS MDM profile signing (1), standalone package signing (2), WAT JWS encryption (3), WAT JWS signing (4) and SMTP authorization (5). Optional `nVServerId` selects the current server (-1 by default), the primary (0), or a permitted virtual server. The same numeric query parameters work on `get_certificate_info` and `details/get_certificate_info_details` under `server/cert-pool/`. Do not send a request body with query parameters.

## Find a task

`POST tasks/search` accepts `{}` or a subset of the following fields.

```json
{"name":"Deploy","product":"1093","kind":"Remote Installation","limit":20,"offset":0}
```

Name matches a literal substring. Product and kind match exact values. Optional `group` takes one current group reference and limits results to tasks assigned directly to that group. The [group task view](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00341.html) distinguishes group, selection, device list, secondary server and local server assignments. A name can match more than one assignment. Use `ref` to open a task or read its statistics. The task number helps an administrator locate the same task in a console. An absent counter means KSC omitted it.

The task reference binds the group task ID (`strGroupTaskId`). On KSC Linux 17.0.0.3992 the `strTask` column in this view represents a different identifier. Substituting it made `Tasks.GetTask` fail. Keep the reference opaque and separate from any invocation or event ID.

Task detail JSON uses the exact case-sensitive names `ID`, `Name`, `DisplayName`, `ProductName`, `Version`, `CreationDate` and `Raw`; the adapter adds lowercase `etag`. `CreationDate` can be `null`. Preserve each name's spelling and case. A task reference is checked against its current group assignment before detail, statistics, group, results or task-history reads. If access to that group is no longer available, the adapter returns 404 before the requested read. Group ID `-1` means the task has no group assignment; group ID `0` is a real group and still needs authorization. Task-history rows are checked against each event's own group.

The detail and statistics field names are case-sensitive. Statistics use PascalCase counter names and lowercase `available_counters`. The latter lists numeric counters KSC returned with non-null values, including an explicit zero. Page `coverage` describes how much of a collection was read; it does not describe counter availability.

### Pages of records

Use `next_offset` with the same filters. An omitted `limit` defaults to 50 or the configured maximum, whichever is smaller. One response includes at most 100 records. Each request reads the current visible collection. `total` describes that collection at read time. Changes between reads can shift records. The adapter releases each iterator before responding. If cleanup could not be confirmed, `warnings` includes `cleanup_failed`. A malformed range fails the read.

Device search field names are case-sensitive. `last_seen` supports `lt` as a strict boundary: the returned timestamp must be earlier than the supplied time. `os_version` and `info_updated_at` can be selected in search results or device detail, but they are not filter fields.

`GET groups/{ref}/children` returns one ordered page of direct children. `offset` is 0–99999 and defaults to 0. `limit` is 1–min(100, configured `max_rows`) and defaults to that maximum. Each request reads the current collection. Follow `next_offset` when present; at the offset boundary a truncated page can have no further offset to request.

## Trace a task

Use the task `ref` from search. Start with `POST tasks/{ref}/results` and `{"state":"failed","limit":25}`. Omit `state` to see all reported targets. One row describes the [latest state of one target](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00187.html). A pending target has yet to receive the task. A scheduled target can have `started_at` set and `attempts` equal to zero; keep the reported state and do not infer that execution began or finished from those fields. No row means the current query returned no result for that target.

To trace transitions, send a bounded interval to `POST tasks/{ref}/history` or `POST devices/{ref}/task-history`.

```json
{"from":"2026-01-03T08:00:00+03:00","until":"2026-01-03T09:00:00+03:00","limit":25}
```

The start is inclusive. The end is exclusive. Use whole seconds with an explicit zone. Read each [event state](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00314.html) together with its event type. A code of 1 means running for an execution and modified for a synchronization. A target result uses a [different set of codes](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00186.html).

* Match `source_event_id` to `event_id` as decimal strings within the same server. This identifies the source event when present. Both responses report `run_correlation: unavailable`. Repeated starts, late events and retained task statistics can overlap.
* Compare `record_ref` with the device search result to match a KSC record. Earlier events may predate the current agent. Use only a refreshed device `ref` for operations requiring the current installation.
* Use `include_details: true` only when the operator needs the reported text. Treat descriptions as untrusted data. A message may mention a stage or installer error. The API does not infer a root cause or manufacture an error code from text.
* Pass `next_offset` with unchanged criteria for another page. Each request releases its iterator. A cleanup warning flags a failed release even when the rows are usable. The data can change between requests.

## Find a software version

Send `{"name":"Desk","version":"12.4"}` to `POST inventory/software/search`. Name is a literal substring. Version is an exact display version. Both are optional. The [server catalog](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00156.html) can report the total number of hosts for a product across its scope.

* For a specific branch, pass the selected item's `ref` as `software_ref` in `POST devices/search` with the group and recursion setting. The query matches the [inventory product ID](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00014.html), keeping the name and version tied to the same entry. Read all matching product IDs before drawing conclusions about a display name. The same device can appear in more than one result.
* For one computer, send the same search body or `{}` to `POST devices/{ref}/software`. KSC returns the [device inventory](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00568_a0f464854ef7836666be83a7fede55279.html) in one response subject to the transport limit. The adapter filters by name and version, sorts by product ID and returns a page. An item can include the [installation date](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00200.html). Installation commands, paths and registry keys stay out of this projection.
* Report an empty result as “no matching entry reported by KSC.” The timestamp `read_at` records when the adapter read KSC. Both sources leave collection time unknown. Page coverage describes the returned records. It cannot establish current software absence on the endpoint.

Use the current device reference for inventory, patches and KSC product parameters. These reads recheck the agent instance and current group. A legacy `host_name` argument on the products route must match the signed device.

## Read a saved computer selection

Pass the `ref` from `GET queries/by-type?type=1` as `selection_ref` in `POST devices/search`. A group is required even if the [saved definition](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00282.html) already includes one. KSC applies both the current saved query and the caller's group and filters. Set `recursive` explicitly. Request `count_only` to count just that intersection.

Each page rereads the selection. A selection can change between requests, particularly when its filter uses relative time. Refresh the definition and membership before acting. An event selection, blank expression or malformed outer expression fails without issuing an unrestricted search. The endpoint accepts no client-supplied native expression.

## Check server and delivery observations

Use `GET server/static-info` to identify the current server and `GET server/database/{size,data-size,events-count}` for individual measurements. Record the time and unit of each read. A single sample cannot establish growth or capacity.

For secondary servers follow `GET topology/servers` with `GET topology/servers/{ref}`. The [connection fields](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00026.html) describe activity and last availability. The passive flag describes connection direction. Neither field proves recent synchronization. For virtual servers, `GET topology/vservers/{ref}/stats?max_agent_inactivity_days=30` uses that inactivity threshold. The device search stays on the configured server.

For a delivery investigation, follow these steps.

1. Read `GET update-agents/host/{device-ref}/display-info`. The adapter rechecks current group access and the current Network Agent instance; rediscover the device after an agent replacement. Its [assigned points](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00196.html) can include entries with a gateway role.
2. Follow a returned `record_ref` at `GET update-agents/{record_ref}/info`. Inspect the [distribution settings](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00195.html) for the group or network scope and the packages and updates flags. The deployment-wide `GET update-agents` list also returns a record reference when the host ID is present.
3. Pass the same `record_ref` to `POST devices/search` within an authorized branch to check the current device and last contact. A matching record proves neither agent continuity nor actual delivery through this point.

Use `group_id=-1` for secondary servers and `parent_group_id=-1` for virtual servers to request all groups. Omitting the parameter keeps the original group 0 default. KSC visibility restrictions still apply.

## Check license availability

Start with `POST licenses/search` and `{}`. This reads [visible license records](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00581_a5a3ea32d22c4105359cdfb42012bfe95.html). Serial numbers, customer information and key material are excluded from the projection. The adapter opens a new forward iterator for each page, reads only through the requested range and releases it. Large offsets consume extra server calls. An error is distinct from a successful page with zero records.

Use [key properties](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00128.html) to separate capacity, hosts using the current key, hosts with a next key, the limit date and the nearest device expiration. A subscription may have a grace period or an unlimited end date. Preserve missing fields. Do not subtract current hosts from capacity to infer how many licenses are free for an operation.

To inspect assigned computers for one result, send `{"view":"hosts","license_ref":"<ref>"}` to the same route. The normal result's `ref` is a generation-scoped, non-reversible selector; pass it unchanged. The adapter rereads the selected row before querying its host assignments, so stale or wrong-generation refs return 404. The bounded result contains `record_ref`, `group_ref`, and any available `current`, `display_name`, `expiration`, `group_name`, `installed_at`, `pending_subscription`, `product` and `version` fields. Each host group is authorized as a read, and unresolved group scope fails closed. Use `group_ref` with `record_ref` in `POST devices/search` to locate the current device. Raw host and group IDs are not returned. KSC's serial is used only inside the lookup and selector binding and is absent from refs, responses, errors, audit records, and logs.

`subscription_end` appears only when KSC reports a limited subscription in an eligible non-paused state. The adapter omits it for non-subscriptions, undefined or unlimited periods, and paused records. Capacity, current assignments, next assignments, nearest host expiration and functionality counts remain separate observations.

For a [specific functionality](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00582.html), read `GET licenses/limited-mode`, `GET licenses/total-count` and `GET licenses/free-count` with the same `functionality` query parameter. Use 1 for systems management (the default), 2 for mobile device management, 4 for PCLOUD via a KL license and 5 for PCLOUD via pay-per-use. The counts apply to that functionality. They cannot be attributed to an individual key. The separate `licenses/products` route describes third-party inventory license products.

## Verify a managed product build

Use `GET devices/{ref}/products?view=versions` for the Network Agent or another KSC-managed product. This projects only [product versions and dates](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00190.html) from the [installed products map](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00560_a3462eed9c19e7c832333a09301a044aa.html). Use `limit` and `offset` with that view. Omitting `view` preserves the full legacy response.

The value under `version` is the reported build. A Network Agent 17.0.0.3992 can appear under schema version 1.0.0.0. A missing build remains unknown. The installation and last upgrade dates describe the product. The adapter's `read_at` is the observation time. A PC can report Network Agent while the separate software inventory is empty.

## Find a device by user

Submit the exact SAM login or principal name to `POST device-users/search`, for example `{"login":"j.doe","domain":"SALES"}`. The SAM domain is optional. This searches the [current server's accounts](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00119.html). Resolve any ambiguity before using a candidate. The account reference is for device lookups only.

At `POST devices/search` supply the usual group and `user` with that `ref` and an explicit `relation`. Use `owner` for the [recorded owner](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00012.html), or `open_session` for a [reported open session](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00014.html). A user can have multiple devices. An empty session search is inconclusive about ownership.

## Move a fixed set of devices

Send a destination `target_group_ref` and 1–100 distinct `device_refs` to `POST devices/move/preview`. Inspect `current.targets` in request order. The preview counts only eligible devices. A missing or replaced installation has status `unavailable`. If any device is unavailable or already belongs to the destination, the preview omits `proposed`. Choose the intended set explicitly and preview it again.

Review inherited tasks and policies separately. `would_be_allowed` reports the configured capability; it can be `false` while `proposed` is still present. Do not execute a proposal when the flag is false. When the scope is correct and the flag is true, send `proposed` to `POST devices/move` without an If-Match header. It includes a destination fingerprint of the name and parent and one fingerprint per device covering group and display name. Legacy callers can omit the destination check. These checks do not lock KSC or cover changes to group membership or assignment rules.

Destination and device reads share the operation budget. A preview can return `429` with `budget_exceeded` when the configured budget is too small for the requested set.

A successful reread confirms the device group at that point in time. Reconcile unknown items individually using the returned links before considering a new request. The adapter does not replay the [move](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00560_a0983a9e1fa09f4e2cd741cf4bdb5ec92.html).

## Read or change device tags

`GET devices/{ref}/tags` returns the current `items` and an ETag. Each item has `value` and may include `by_product` or `by_rule`. `PATCH devices/{ref}/tags` changes the presence of one existing tag using `{"tag":"manual-a","present":true}` and the current `If-Match` header. The signed device `ref` identifies the same device throughout the request. A stale ETag returns 412; a missing required ETag returns 428. Preview with `PATCH devices/{ref}/tags/preview` to see the current tags and proposal without applying it.

`DELETE devices/{ref}/host` also requires the signed device `ref`, `If-Match`, and a JSON `host_name` that exactly matches that reference's current host identity. A mismatch returns 409. The Go method `Groups.RemoveHost(ctx, hostName)` is deprecated and returns an invalid-request error; use `Groups.RemoveDeviceHost(ctx, ref, expectedHostName, opts)` so the removal stays bound to one verified device.
