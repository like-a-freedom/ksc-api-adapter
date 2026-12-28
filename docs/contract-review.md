# Contract implementation review

28 December 2026 · Standalone adapter · KSC Linux 17.0.0.3992

The [full contract](full-contract.md) is the target. The [coverage manifest](coverage-manifest.json) counts mappings to native methods. A mapping alone cannot establish that a workflow is usable, safe to retry or verified on a live server.

## What was checked

| Boundary | Defect corrected | Regression evidence |
| --- | --- | --- |
| Operation registry | Extended facades repeated impact labels, the public catalog returned only four operations and lookups rebuilt the catalog. One validated index supplies both IDs and impact. Returned slices are independent. | [Registry](../descriptor_registry.go), [route parity](../internal/httpapi/openapi_parity_test.go) |
| HTTPS service | Configured writes were blocked by the library callback. Routes applied different checks before parsing input. The service now shares a capability policy across both boundaries and separately validates request scope. | [Service test](../cmd/ksc-api-adapter/serve_test.go) starts the command with TLS, verifies a denied read and one authorized write, then checks the audit file and correlated RPC count. |
| Admission and audit | A rejected request could skip audit. Unverified references could reach records. Each authenticated write has one HTTP audit path, with separate capacity for async work. The sink rejects aliases of configuration and credential files. | [Handler tests](../internal/httpapi/handler_test.go), [sink tests](../internal/audit/audit_test.go) |
| Groups and devices | Writes recheck instance identity, resolved group scope and expected versions. Device GET and previews return the checked fingerprint. A bulk request checks all targets before the first mutation. A lost reply can produce an unknown outcome with reconciliation details. | [Direct client tests](../devices_write_test.go), [HTTP matrix](../internal/httpapi/groups_devices_http_test.go) |
| Extended operations | Several fingerprinted writes had no resolver. Discovery previews used the submitted reference as current state. Restore now identifies the current task through the revision and compares the current task ETag. An ambiguous identity stops the restore. Policy revert uses a fingerprint because the read projection lacks a verified native revision. | [Discovery tests](../internal/httpapi/discovery_http_test.go), [version tests](../internal/httpapi/etag_preview_safety_test.go) |
| Stateful KSC calls | The group removal action starts and polls on its originating socket. The adapter rejects socket replacement and checks cumulative poll budgets. Five searches consume bounded pages and release their accessors before returning. | [Transport tests](../internal/kscapi/transport_review_test.go), [accessor tests](../internal/kscapi/materialized_accessor_test.go) |
| HTTP contract | Validation now selects the exact method and path, checks write error statuses against descriptor preconditions and exercises actual group and task responses. Task run returns a status link and retry delay. Wake-on-LAN and untracked acknowledgments use HTTP 200 with an accepted outcome. | [Contract fixtures](../internal/httpapi/openapi_test.go), [validator](../internal/httpapi/testdata/check_openapi.py) |

The routing test traverses all 732 business routes, checks the pairing of 49 previews, and verifies malformed control headers and read-only rejection for all 361 mutating operations. Five cancellation methods previously classified as reads now require execute permission. Checking access to an administration group is a read. The [manifest test](../coverage_manifest_test.go) checks the transport replay policy for every primary write method, including all three ListTags instances. The 683 operation descriptors include reads. These checks do not execute every successful mutation.

## Live evidence

On the existing kscl17 lab, 75 HTTP read checks passed. Separate page checks returned one role, 28 trustees, zero secondary servers and zero incidents. The empty pages verify the envelope and cleanup path only. Group sync host results were tested with a synthetic peer.

The group test created two disposable groups, exercised preview, rename, a stale fingerprint (412), and denial of non-empty deletion (409). Both groups were removed and both final reads returned 404. The Administration Server and database were stopped again. Console and adapter containers stayed stopped. Subsequent policy, telemetry and response changes were tested with local TLS peers. This run did not exercise device mutations, UI login, Network Agent sync, backup restoration or production behavior.

## Remaining limits

- The three operations for updating task credentials, changing a user password and updating an incident are denied before dispatch. The first two need a verified protected-password wire contract. The incident read lacks a verified snapshot of writable fields. Creating a user with a supplied password is also denied.
- Several extended operations still use native-shaped maps, numeric IDs or session-bound handles. They need domain-specific request types, field allowlists and lifetime checks. A successful response for an asynchronous starter only establishes acceptance. Group removal has verified polling. The other six async descriptors lack an equivalent end-to-end wait and cancellation path. No durable tracking guarantee follows from an action identifier.
- The standalone section-edit and chunk-transfer helpers do not establish end-to-end settings or file workflows. Resource-specific validation, reread verification and disconnect tests are still required. Some creation responses have no stable GET route for a Location header.
- Fingerprints detect a change before dispatch. Another client can still change KSC between the last read and the write. A child group ID has no verified immutable identity across restores. Rotate the target generation after restore or replacement.

Keep the [default read-only policy](operations.md#enabling-writes) unless a specific workflow and its KSC permissions have been verified in an isolated lab.
