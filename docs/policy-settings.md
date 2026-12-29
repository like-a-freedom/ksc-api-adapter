# Read policy assignments and one operational setting

This read-only surface exposes policy assignment, profile metadata, and one allowlisted Network Agent value. It keeps three observations separate: policy contents at a selected revision, KSC's effective calculation for a device, and a scalar returned by KSC from the device's settings storage. None of these observations proves that the device applied a particular policy revision.

## Group assignments

Use `GET /v1/groups/{ref}/policy-assignments` for direct assignments and `GET /v1/groups/{ref}/policy-assignments/effective` for active and roaming policies that affect the group. The effective result reports `membership` as `direct`, `inherited`, or `unknown`; `inherited` is nullable when KSC omitted its flag. `source_group_name` describes the policy's source group when KSC returned it. The adapter rechecks group authorization after resolving the signed group reference.

The safe assignment projection contains a policy reference, display name, product, version, membership, source group name, and presence-aware activity and profile-count fields. It omits the native attribute map.

## Profiles and revisions

Use `GET /v1/policies/{ref}/profile-summaries?revision=0` to list profile names and safe metadata for the current policy revision. `enabled` and `protected` are nullable; `condition_configured` says only whether KSC returned an expression. The expression itself is not returned. Use `GET /v1/policies/{ref}/profiles/{name}?view=summary&revision=0` for one summary. `revision` in these responses is `null` for the current selector and contains the requested positive number for an explicit selector.

KSC 17 documents revision `0` as current for `PolicyProfiles.EnumProfiles`, `GetProfile`, and `GetProfileSettings`. The public `Policy` API documents `Policy.GetPolicyContents(..., revision=0, ...)` the same way, but a KSC 17 instance rejected revision `0` for policy contents. The documented `Policy` class does not expose a revision-enumeration method, and the documented policy-attribute list has no revision number. Therefore the typed policy-contents view requires a positive revision supplied by the caller. Omitting it is an HTTP 422 validation error. A supplied number is passed to KSC; KSC remains authoritative about whether that revision exists. Revision `999999` produced a sanitized HTTP 502 upstream error on the tested instance, while revision `1` opened successfully but did not return this setting. The adapter does not guess a revision from a timestamp or another object, or reinterpret an unknown native error as a missing revision.

In a fresh effective-contents read, the route returned HTTP 200 while both `server_calculated` and `host_storage` reported `known: false` with `unknown_reason: not_returned`. This establishes only that KSC returned no value through those two reads in that observation. It does not establish a numeric setting, its source, or whether the device applied it.

## The supported Network Agent value

`GET /v1/policies/{ref}/contents?view=network-agent-reporting-period&revision=N` reads one scalar from the selected policy revision. `GET /v1/policies/{ref}/profiles/{name}/settings?view=network-agent-reporting-period&revision=0` reads the corresponding profile value. These routes return the normal `items` envelope with a `PolicySettingObservation`.

The allowlist is fixed to product `1103`, settings version `1.0.0.0`, section `86`, key `KLEVP_NF_EVENTS_TO_SERVER_PERIOD`. KSC documents this integer in minutes as the period for attempts to send task-completion-percentage statistics. It is not a Network Agent synchronization interval, task schedule, delivery result, or task execution result. The section contains unrelated and sensitive values, so the adapter reads and returns only this one key.

`known` distinguishes an absent value from numeric zero. `unknown_reason` is present when the server omits the field or section. A denied read or malformed scalar remains an error; it is not converted into an unknown value.

## Effective and host-storage observations

Use `GET /v1/policies/{ref}/effective-contents?view=network-agent-reporting-period&device_ref={ref}` for one current signed device. The result is wrapped in `items` and contains:

- `server_calculated`: KSC's effective value and the active profile names returned by `KLPOL_PROFILE_HST`.
- `host_storage`: the one value KSC returned from that host's `SS_SETTINGS` section. `read_at` is the adapter's read time. `host_applied_at` is `null` because `HostGroup.SS_Read` does not report when a device applied the stored value.
- `device_reported`: currently unknown because the documented policy API does not expose a device-reported value for this setting.

The handler checks the current device identity and group, verifies that the policy is effective for that group, and authorizes the read before returning either source. If the setting is absent from host storage, the response keeps a successful server-calculated observation and marks only `host_storage.setting.known` false. A stale device reference, inaccessible group, or policy that is not effective for the device returns an error without policy contents.

For example, the following is a synthetic response with a known server calculation and an absent host-storage field:

```json
{
  "items": {
    "policy_ref": "pol_1_example",
    "device_ref": "dev_1_example",
    "server_calculated": {
      "setting": {
        "key": "KLEVP_NF_EVENTS_TO_SERVER_PERIOD",
        "product": "1103",
        "version": "1.0.0.0",
        "section": "86",
        "value": 15,
        "known": true,
        "unit": "minutes",
        "source": "server_calculated",
        "revision": null,
        "revision_selector": "current",
        "read_at": "2026-12-29T12:00:00Z"
      },
      "active_profiles": [],
      "active_profiles_truncated": false
    },
    "host_storage": {
      "device_ref": "dev_1_example",
      "setting": {
        "key": "KLEVP_NF_EVENTS_TO_SERVER_PERIOD",
        "product": "1103",
        "version": "1.0.0.0",
        "section": "86",
        "value": null,
        "known": false,
        "unit": "minutes",
        "unknown_reason": "not_returned",
        "source": "host_storage",
        "revision": null,
        "revision_selector": "",
        "read_at": "2026-12-29T12:00:01Z"
      },
      "host_applied_at": null
    },
    "device_reported": {
      "known": false,
      "value": null,
      "reason": "not_exposed_by_public_policy_api"
    }
  }
}
```

The sample is not a claim that the device applied revision `N`. A stored value and a server calculation can be compared, but equal values do not prove their source or application time.

## Legacy routes

Without a `view`, policy contents, profile contents, settings, and effective contents retain their existing response shapes. The typed views are opt-in. The existing profile list remains names-only; use `profile-summaries` for the bounded projection.

## KSC references

- [Policy.GetPoliciesForGroup](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00605_a995c0017a71118084e9b03cd3cc0b1f0.html)
- [Policy.GetEffectivePoliciesForGroup](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00605_a212d970469eda6f4449e224e845f52e8.html)
- [Policy attributes](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00123.html)
- [Policy.GetPolicyContents](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00605_a4a57d1932596b986720ed45bf4bd464a.html)
- [PolicyProfiles.EnumProfiles](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00606_a247b46a052b84f1ded9b2d968776f297.html)
- [Section 86 attributes](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00265.html)
- [HostGroup.SS_Read](https://support.kaspersky.com/help/KSC/17/KSCAPI/a00560_aad22bccb30793b8aa7cd4e2d3a3f513c.html)
