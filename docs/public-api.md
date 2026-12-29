# ksc-api-adapter public Go API

28 December 2026 · Standalone client · [HTTP equivalent](device-search-http.md)

## Naming

The module path in [go.mod](../go.mod) is `github.com/like-a-freedom/ksc-api-adapter`. The package is `kscapiadapter`. The example uses a local alias. The path identifies this checkout and implies no published module or vendor endorsement.

## Consumer example

The host supplies a configured client and a saved reference from an earlier roots response. Propagate both return values. A later chunk failure can leave usable rows.

```go
package consumer

import (
	"context"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func directMembers(ctx context.Context, client *adapter.Client, savedRoot string) (adapter.DevicePage, error) {
	group, err := adapter.ParseGroupRef(savedRoot)
	if err != nil {
		return adapter.DevicePage{}, err
	}
	return client.Devices().Search(ctx, adapter.DeviceQuery{
		Group:  group,
		Fields: []adapter.DeviceField{adapter.DisplayName},
		Limit:  1,
	})
}
```

## Client ownership

Create the client with `adapter.NewClient(cfg)`. See the [client contract](client-contract.md) for the trust pool, generation, reference key, credential provider, authorization and limits.

- One host owns and closes each client. Handlers borrow it. Construction validates local settings and opens no network connection. Authentication is lazy.
- Operations can be issued concurrently. The ordinary lane serializes KSC session work. A separate bounded lane permits group removal polling while ordinary reads continue. Queue time consumes the ordinary deadline. `client.OperationTimeout()` exposes the effective timeout to hosts.
- Handle `client.Close(ctx)` separately from the result of the last read. It stops admission and uses a bounded cleanup deadline. Concurrent waiters can cancel their own waits. Completed shutdown is idempotent.

## Operations and authority

`client.Descriptors()` returns the complete registered catalog. Use `Config.CapabilityPolicy` for operation grants and mandatory preconditions. Supply `Config.Authorize` for additional scope checks. Passing only the policy method as a callback does not convey its required ETag settings. With both fields omitted the client permits reads only. The HTTPS command installs both.

The group facade provides `Get`, `Children`, `Create`, `Update` and `Delete`. Use `WriteOptions.IfMatch` with the parsed current strong ETag for conditional single-target writes. Device moves take per-target tags in `MoveDevicesInput.ExpectedETags`. Extended Go methods without a version argument reject mandatory conditional writes. The HTTP pipeline can perform that check for the same operation and policy before invoking the method. See [contract review](contract-review.md) for limitations.

## Group entry points

`client.Groups().Roots(ctx)` returns `(RootPage, error)`. A successful response contains both roots in `RoleManaged`, `RoleUnassigned` order. Select by role. A failure resolving either role fails discovery. Save `root.Ref.String()` to use across processes with the same [identity settings](resource-references.md#encoding-and-ownership).

`ParseGroupRef` checks syntax. Search verifies the MAC after operation authorization, resolves the current role through KSC and checks the resulting group with the same policy. There is no required discovery call per session.

## Device reads

`client.Devices().Search(ctx, query)` returns `(DevicePage, error)`. The default scope covers direct members on the current server. See [paging and count limits](device-search-http.md#work-and-result-bounds).

| DeviceQuery field | Rule |
| --- | --- |
| `Group` | A nonzero root or child `GroupRef` issued for the current target |
| `Recursive` | Include descendants after checking each resolved group. Request `DeviceGroupField` to locate returned rows. |
| `Offset` | For continuation use the last page’s `*NextOffset`. Positions can shift between reads. |
| `CountOnly` | Omit fields, offset, sort and limit. Check `Total` or `MinimumTotal`. |
| `Fields` | `nil` selects `DisplayName`, `FQDN`, `Status` and `LastSeen`. Select a subset without duplicates. Empty slices fail locally. |
| `Filter` | Optional `adapter.DisplayNameIs("workstation-1")`. See [typed filters](device-search-http.md#start-with-a-scope). |
| `And` | Up to seven distinct typed filters in place of `Filter`. Check `Intent.And` and `Intent.Filter` independently of `Intent.Fields` at every authorization step. |
| `Sort` | Optional `[]adapter.DeviceSort{{Field: adapter.DisplayName, Order: "asc"}}`. Only one key, asc or desc. Check Intent.Sort independently of projection. |
| `Limit` | Zero selects the smaller of 50 and `MaxRows`. Explicit limits must be 1–100 and within `MaxRows`. The HTTP boundary rejects explicit zero. |

Each Device carries `OriginStandalone` and either a `Ref` or `Unresolved`. An empty display name is a present value. A missing value yields a nil pointer and a `FieldIssue` with `IssueUnknown` or `IssueNull`. FQDN preserves the KSC value, including single labels. Status preserves unrecognized codes in RawCode. LastSeen is the last visibility time in UTC.

`ParseDeviceRef` validates the canonical representation. Call `client.Devices().Get(ctx, ref, nil)` for the default projection or supply a field subset. The policy must allow OpGetDevice before dispatch and again for the current group. The result is a single Device and error. Treat the text as [readable inventory data](resource-references.md#decision-for-the-single-operator-prototype).

## Discovery without loading the catalog

Call `client.Devices().DescribeFields(ctx, adapter.FieldQuery{Use: "select"})` to obtain a FieldPage and error. Pass an item ID in DeviceQuery.Fields. Optional Name matches an exact public ID and must be set when requesting IncludeConstraints for a filterable field. The [discovery contract](device-search-http.md#field-discovery) defines permitted uses. Policies must explicitly allow OpListDeviceFields for the enabled projection. Discovery does not grant search rights.

Refresh child group references when the tree changes. The [release checks](quality-and-release.md#review-regression-checks) apply before any host exposes them.

## Results and errors

Use `len(page.Items)` and inspect `Coverage`, `HasMore` and `Warnings`. For `CoveragePartial` the same typed failure is available as `page.Error` and the returned error. `CoverageUnknown` means the traversal could not prove exhaustion. A cleanup warning can coexist with a successful read or a failed operation. See the [coverage table](device-search-http.md#work-and-result-bounds).

Use `errors.As` with `*adapter.Error` for the stable code, outcome, recovery advice, optional retry delay and correlation ID of an operation failure. Use `errors.Is` for `adapter.ErrClosed`, `context.Canceled` and `context.DeadlineExceeded`. Log only safe fields. Wrapped causes can include private provider data. No timeout authorizes automatic replay.

## Acceptance and next decisions

[Public API tests](../devices_test.go) exercise the importable package through a controlled TLS server. [Live verification](standalone-validation.md#adapter-verification) covers the service and a fresh client using saved group and device references.
