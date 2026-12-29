# Deployment tasks

Deployment reads use compact typed views. They expose package metadata, task effect, assignment, schedule, restart flags and current status without returning raw task configuration.

## Read a package or task

Use `GET /v1/packages/{ref}/deployment` to read package identity and the KSC platform enum. Use `GET /v1/tasks/{ref}/deployment` to read an existing task's supported configuration. Both responses include a strong `ETag` header and an `etag` field.

An assignment is one of:

- `fixed_devices`: the configured host list was resolved to current device references. `configured_count` and `verified_count` cover the full list. The response includes up to 100 target rows and sets `targets_truncated` when the list is larger. Its definition ETag still covers every configured device.
- `group`: the view reports the group reference, subgroup inheritance and excluded groups. `visible_device_count` is scoped to the current account and is absent when exclusions or lookup failures prevent an accurate count. A group assignment stays dynamic; the adapter does not replace it with a device list.
- `selection` or `unknown`: the membership cannot be proven from the task definition. Deployment previews block these assignments.

Task status reports counters only when KSC returned them. Missing counters remain unknown. `running`, `scheduled`, and `paused` are aggregate instance states. They do not prove that a package was installed. A first-execution value at the Unix epoch is omitted because it is not a usable schedule date.

## Preview and run an existing deployment task

Preview a task before dispatch:

```http
POST /v1/tasks/{ref}/deployment/run/preview
Content-Type: application/json

{"assignment_mode":"exact_targets","target_refs":["dev_1_..."]}
```

`assignment_mode` is required. `exact_targets` accepts 1–100 unique current device references and is available only when the saved task has a verifiable fixed host list. The saved and selected sets must match by device identity. Fixed target verification reads assigned hosts in chunks of up to 100 within the configured `MaxRPCs` budget (default 16). Only when all assigned target chunks fit within the RPC budget does the preview compare both sets and report `additional_count` and `missing_count` (for example, 24 selected against 500 verified targets reports 476 additional devices when `MaxRPCs` permits reading all 5 chunks). When reading all assigned chunks would exceed the RPC budget (such as 500 targets under the default 16-RPC budget), the preview fails closed with `can_run: false` and `blocking_reason: "assignment_not_verifiable"`, and omits `additional_count` and `missing_count` because unverified counts remain unknown. Equal-sized lists with different identities are also blocked; 100 selected and 100 assigned reports 100 additional and 100 missing devices.

`existing_assignment` asks KSC to run the task against its saved assignment. It accepts no `target_refs`. For a dynamic group, the preview shows the group rule and visible count when known, then reports that member scope can change. This mode requires an explicit request and does not claim that every group member is visible to the account.

`can_run` reports whether the task effect, assignment, platform and current task state satisfy the adapter's checks. `would_be_allowed` also applies the active write policy. A read-only policy returns false even when the technical checks pass. Use the preview ETag in the write request:

```http
POST /v1/tasks/{ref}/deployment/run
If-Match: "<preview-etag>"
Content-Type: application/json

{"assignment_mode":"exact_targets","target_refs":["dev_1_..."]}
```

Before calling KSC, the adapter reads the task settings and assignment again, validates the selected device identities and package metadata, and compares the fresh preview ETag. Any drift blocks the write. It does not retry the dispatch. `202 Accepted` means KSC accepted the task request; it does not mean installation or removal completed. The response `Location` points to the task's typed status view. Use `POST /v1/tasks/{ref}/results` to read the latest per-device results; those rows are not correlated to a specific run.

The supported effects are a single-package remote installation and a remote removal with an identified product, version and supported removal type. Unknown effects, custom removals, multiple installation packages, incomplete transport or platform checks, unknown assignment scope, and active or paused task instances are blocked. For a fixed installation assignment, every verified device must match the package's KSC platform enum.

## Suspend, resume, or cancel an existing task

The legacy `run` action and its preview keep their existing behavior. `suspend`, `resume`, and `cancel` previews use a stricter task-control view: the ETag fingerprints the task summary, full task data, and start event. A control write requires that preview ETag and rechecks the configuration and task counters before dispatch. If the configuration changes, the write returns `412 Precondition Failed`.

The preview reports `affected_count: 0`, a risk, and no `proposed` action when KSC does not confirm an eligible instance. Suspend requires a positive `Running` counter. Resume requires a positive `Paused` counter. Cancel requires both counters to be available and at least one running or paused instance; `Scheduled` alone is an aggregate and does not confirm a live instance.

KSC does not provide an atomic compare-and-control operation. The adapter checks the ETag again immediately before the control call, but a small race remains between that final read and KSC applying the action. The accepted control call is not proof that the instance completed or changed state; read task statistics again to reconcile it.

## Create a manual installation task

Creation uses one existing KSC package. It does not upload a package or start the new task. Preview with 1–100 unique device references:

```http
POST /v1/deployments/install/preview
Content-Type: application/json

{"package_ref":"pkg_1_...","name":"Manual rollout","target_refs":["dev_1_..."]}
```

The package must have a supported, known KSC platform enum and match every selected device. Each device must have a confirmed installed Network Agent. The preview also reports `would_be_allowed` for the active write policy.

Send the same body to `POST /v1/deployments/install` with the preview's strong ETag in `If-Match`. Before saving, the adapter rechecks package metadata and every selected device identity. It creates a manual schedule with no start event, selects the Network Agent transport, disables the KSC task restart flags, and then reads the saved task to verify those settings, explicit zero values for `Running`, `Scheduled`, and `Paused`, and the exact fixed target set.

The `201 Created` receipt distinguishes what the adapter configured and requested from what KSC reported in execution history counters (`Succeeded`, `Failed`, `Warning`):

- `schedule: "manual"`: the saved task schedule is manual with no start event.
- `start_requested: false`: this create request sent no `RunTask`.
- `execution_history: "none_observed"` with `state: "created_not_started"`: KSC explicitly returned `0` for `Succeeded`, `Failed`, and `Warning`.
- `execution_history: "observed"` with `state: "created_with_past_execution"`: at least one of `Succeeded`, `Failed`, or `Warning` was returned with a value greater than `0`.
- `execution_history: "unknown"` with `state: "created_history_unknown"`: no positive history counter was observed, and at least one of `Succeeded`, `Failed`, or `Warning` was absent or null.

If any of `Running`, `Scheduled`, or `Paused` is missing, null, or greater than `0`, or if any saved setting fails verification, creation returns `502` with `outcome_unknown` and a reconcile link to `GET /v1/tasks/{ref}/deployment`. A later run is a separate task action.

The `no automatic reboot` setting covers KSC task flags. It cannot guarantee that the installer itself will not request or perform a restart.
