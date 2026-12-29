# REST API for standalone KSC Linux

18 December 2026 · External contract selected · Technical design accepted

## Priorities

Use the public KSC Linux 17 packages and their bundled IAM. Validate the public build in the [standalone lab](standalone-validation.md).

REST is the primary external contract. The Go package remains usable in process. Each ordinary HTTP request must work on a fresh instance with no preceding HTTP exchange. The adapter may reuse a valid private session but callers never maintain it. Only explicit resource references, supported continuations, independently addressable work and event checkpoints carry state between calls. No shared session store, sticky routing, broker or distributed scheduler is planned.

## Deployment tradeoffs

| Option | Who benefits | Cost and failure mode |
| --- | --- | --- |
| Embedded Go adapter | MCP and CLI clients built in Go with a shared release cycle | No extra network hop. Each process owns its sessions, limits and updates. Other languages need a boundary. |
| HTTP handlers in an existing host | Multiple consumers already behind the same IAM and routing boundary | Reuse deployment, identity and telemetry. The host now owns API compatibility, request limits and KSC workload isolation. |
| Dedicated adapter service | Independent releases, network isolation, centrally held credentials or a shared target budget across consumers | New availability dependency, credential concentration, operational ownership, capacity planning and cross-tenant isolation. A failed response can conceal a completed change. |

A standalone server can run as one process. It does not require a separate fleet of services. A single MCP process already centralizes its own users' access. A REST hop between MCP and KSC does not by itself improve agent discovery, vendor API coverage or user delegation.

## First authentication profile

The [standalone lab](standalone-validation.md) supports a direct KSCBasic session for the first read prototype. Use a configured least-privilege KSC account per target. Keep its credentials out of REST requests. If callers share that account, KSC sees the account and the adapter must enforce each caller’s permissions and record the initiating identity. Limit the prototype to one trusted operator until this isolation is verified.

## What an HTTP consumer should see

The first prototype searched only the direct members of the two roots. It returned neither totals nor continuations. The [current OpenAPI](openapi.yaml) and [REST conventions](rest-conventions.md) describe the expanded contract. There is no generic RPC tunnel.

Start with `GET /v1/groups/roots`. Use `GET /v1/groups/{ref}/children` to navigate one level at a time. A [group reference](resource-references.md) grants no access. By default, `POST /v1/devices/search` searches direct members of the selected group. See the [bounded request example](device-search-http.md) for recursive scope, paging and counts. Keep filters in the request body.

## The cost of the new boundary

1. **Authentication.** Identify the resource that receives each token. With a separate REST service, MCP needs a credential valid for that service and the service needs an authorized KSC route. Never forward a token intended only for MCP. Require a proven delegation path or explicitly accept service identity and its audit limitations. See [IAM evidence](research/authorization.md).
2. **State.** An ordinary HTTP request must complete on one replica without client-managed native handles. A proxy may change the upstream connection between polls. Test affinity through the actual route. Replica-local limits multiply with replica count. A central URL alone provides no global bound.
3. **Failure.** A disconnected caller, an HTTP gateway timeout and a lost KSC completion reply have different meanings. Propagate deadlines and preserve unknown effects. A request ID supports correlation only. Avoid a persistent deduplication store until a specific operation requires it.
4. **Maintenance.** Own compatibility for serialized field names, timestamps, omitted values, errors and paging. Keep one implementation of policy, validation and resource cleanup. Use a consumer contract test to compare the HTTP and embedded results. Do not maintain a second handwritten Go domain model.
5. **Exposure.** Start on a protected network with verified TLS, explicit permitted targets and caller-specific authorization. A request cannot supply a destination URL, server credentials or a privileged fallback. Disable shared caching of caller-specific results. Internet exposure requires a separate deployment decision.

## First contract check

Compare a bounded search and targeted field discovery through direct Go calls and an independent HTTP consumer against identical fixtures. Use two principals with different visibility. Exercise token expiry, interrupted polling and an unavailable source. Compare observed KSC principal, audit attribution, RPC count, peak sessions, bytes, latency and consumer code required.
