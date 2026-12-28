package kscapiadapter

import (
	"context"
	jsontext "encoding/json/jsontext"
	json "encoding/json/v2"

	kscapi "github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/precondition"
	telemetry "github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

func (inv *Inventory) DeviceKeys(ctx context.Context, ref DeviceRef) ([]kscapi.FDEHostDeviceKey, error) {
	if inv == nil || inv.client == nil {
		return nil, configError("inventory operations require a configured client", nil)
	}
	hostName, _, err := decodeDeviceRef(inv.client.key, inv.client.generation, ref)
	if err != nil {
		return nil, err
	}
	var out []kscapi.FDEHostDeviceKey
	err = inv.client.runExtOp(ctx, OpGetDeviceKeys, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.GetDeviceKeys3(ctx, b, hostName)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read device keys", err)
	}
	return out, nil
}

func (inv *Inventory) RemovedDeviceKeys(ctx context.Context) ([]kscapi.FDERemovedHostDevice, error) {
	var out []kscapi.FDERemovedHostDevice
	err := inv.client.runExtOp(ctx, OpListDeviceKeysRemoved, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.GetDevicesInfoForRemovedHosts(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list removed device keys", err)
	}
	return out, nil
}

func (inv *Inventory) HardwareObject(ctx context.Context, objID int) (kscapi.HWInvObject, error) {
	var out kscapi.HWInvObject
	err := inv.client.runExtOp(ctx, OpGetHWInvObject, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.GetHWInvObject(ctx, b, objID)
		return rerr
	})
	if err != nil {
		return kscapi.HWInvObject{}, upstreamError("could not read hardware inventory object", err)
	}
	return out, nil
}

// Tags provides tag and host-tagging rule operations bound to a Client.
type Tags struct{ client *Client }

// Discovery provides move rule, scan range, NLA network and AD OU operations.
type Discovery struct{ client *Client }

// Inventory provides software/hardware inventory read operations.
type Inventory struct{ client *Client }

// Tags returns the tag operations facade.
func (c *Client) Tags() *Tags { return &Tags{client: c} }

// Discovery returns the network/move-rule/AD operations facade.
func (c *Client) Discovery() *Discovery { return &Discovery{client: c} }

// Inventory returns the inventory read facade.
func (c *Client) Inventory() *Inventory { return &Inventory{client: c} }

// TagItem is a public view of one tag assigned to a device.
type TagItem struct {
	Value     string `json:"value"`
	ByProduct bool   `json:"by_product,omitempty"`
	ByRule    bool   `json:"by_rule,omitempty"`
}

func (c *Client) runExtOp(ctx context.Context, op Operation, maxBytes int64, fn func(context.Context, *kscapi.Budget, *telemetry.Trace) error) (resultErr error) {
	if c == nil {
		return configError("operation requires a configured client", nil)
	}
	if ctx == nil {
		return apiError(ErrInvalidRequest, "context is required", nil)
	}
	desc, ok := LookupDescriptor(op)
	if !ok {
		return apiError(ErrForbidden, "operation is unavailable", nil)
	}
	impact := desc.Impact
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	var outcome Outcome
	var guarantee Guarantee
	if impact != ImpactRead && c.auditSink != nil {
		defer func() { c.auditWrite(ctx, trace, op, nil, outcome, guarantee, resultErr) }()
	}
	if !availableOperation(op) {
		return apiError(ErrForbidden, "operation is unavailable", nil)
	}
	if err := c.authorize(ctx, Intent{Operation: op, Impact: impact, TargetGeneration: c.generation}); err != nil {
		return err
	}
	if c.capabilities.RequiresIfMatch(desc) && !precondition.Matches(ctx, c.capabilities, string(op)) {
		return apiError(ErrPreconditionRequired, "operation requires a verified If-Match", nil)
	}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return err
	}
	defer finish()
	budget := c.budget()
	if maxBytes > budget.MaxBytes {
		budget.MaxBytes = maxBytes
	}
	err = fn(opCtx, budget, trace)
	if err != nil {
		outcome = OutcomeFailed
		if impact != ImpactRead && coreWriteUncertain(err) {
			outcome = OutcomeUnknown
			return apiError(ErrOutcomeUnknown, "write outcome could not be confirmed", err)
		}
		return err
	}
	outcome, guarantee = OutcomeSucceeded, GuaranteeAccepted
	if desc.Duration == DurationKSCTask || desc.Duration == DurationAsyncAction {
		outcome = OutcomeAccepted
	}
	return nil
}

// --- Tags ---

func (inv *Inventory) Products(ctx context.Context) ([]kscapi.InvProduct, error) {
	var out []kscapi.InvProduct
	err := inv.client.runExtOp(ctx, OpListInvProducts, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.ListInvProducts(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list inventory products", err)
	}
	return out, nil
}

func (inv *Inventory) Patches(ctx context.Context) ([]kscapi.InvPatch, error) {
	var out []kscapi.InvPatch
	err := inv.client.runExtOp(ctx, OpListInvPatches, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.ListInvPatches(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list inventory patches", err)
	}
	return out, nil
}

func (inv *Inventory) ObservedApps(ctx context.Context) ([]string, error) {
	var out []string
	err := inv.client.runExtOp(ctx, OpListObservedApps, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.ListObservedApps(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list observed apps", err)
	}
	return out, nil
}

// CompetitorIniFiles uses a 2 MiB byte budget because the unfiltered live
// KSC Linux 17.0.0.3992 response is ~624 KB (2,363 entries).
func (inv *Inventory) CompetitorIniFiles(ctx context.Context, filter kscapi.CompetitorIniFilter) ([]kscapi.CompetitorIniFileInfo, error) {
	var out []kscapi.CompetitorIniFileInfo
	err := inv.client.runExtOp(ctx, OpListCompetitorInis, 2<<20, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.ListCompetitorIniFiles(ctx, b, filter)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list competitor INI files", err)
	}
	return out, nil
}

func (inv *Inventory) HardwareRules(ctx context.Context) (kscapi.HWInvProcessingRules, error) {
	var out kscapi.HWInvProcessingRules
	err := inv.client.runExtOp(ctx, OpGetHWInvRules, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.GetHWInvProcessingRules(ctx, b)
		return rerr
	})
	if err != nil {
		return kscapi.HWInvProcessingRules{}, upstreamError("could not read hardware inventory rules", err)
	}
	return out, nil
}

func (inv *Inventory) HardwareColumns(ctx context.Context) ([]kscapi.HWInvDynColumn, error) {
	var out []kscapi.HWInvDynColumn
	err := inv.client.runExtOp(ctx, OpListHWInvColumns, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.EnumHWInvDynColumns(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list hardware inventory columns", err)
	}
	return out, nil
}

func (inv *Inventory) DeviceProducts(ctx context.Context, ref DeviceRef) ([]kscapi.InvProduct, error) {
	if inv == nil || inv.client == nil {
		return nil, configError("inventory operations require a configured client", nil)
	}
	hostName, _, err := decodeDeviceRef(inv.client.key, inv.client.generation, ref)
	if err != nil {
		return nil, err
	}
	var out []kscapi.InvProduct
	err = inv.client.runExtOp(ctx, OpListDeviceInvProducts, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.GetHostInvProducts(ctx, b, hostName)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list device inventory products", err)
	}
	return out, nil
}

func (inv *Inventory) DevicePatches(ctx context.Context, ref DeviceRef) ([]kscapi.InvPatch, error) {
	if inv == nil || inv.client == nil {
		return nil, configError("inventory operations require a configured client", nil)
	}
	hostName, _, err := decodeDeviceRef(inv.client.key, inv.client.generation, ref)
	if err != nil {
		return nil, err
	}
	var out []kscapi.InvPatch
	err = inv.client.runExtOp(ctx, OpListDeviceInvPatches, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.GetHostInvPatches(ctx, b, hostName)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list device inventory patches", err)
	}
	return out, nil
}

func (inv *Inventory) AddHWInvObject(ctx context.Context, params map[string]any) (int, error) {
	var out int
	err := inv.client.runExtOp(ctx, OpHWInvStorageAddHWInvObject, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.AddHWInvObject(ctx, b, params)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not complete AddHWInvObject", err)
	}
	return out, nil
}

func (inv *Inventory) SetHWInvObject(ctx context.Context, params map[string]any) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageSetHWInvObject, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.SetHWInvObject(ctx, b, params)
	})
}

func (inv *Inventory) DelHWInvObject(ctx context.Context, objID int) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageDelHWInvObject, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.DelHWInvObject(ctx, b, objID)
	})
}

func (inv *Inventory) SetHWInvWriteOffFlag(ctx context.Context, objID int, flag bool) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageSetWriteOffFlag, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.SetHWInvWriteOffFlag(ctx, b, objID, flag)
	})
}

func (inv *Inventory) SetHWInvProcessingRules(ctx context.Context, params map[string]any) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageSetProcessingRules, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.SetHWInvProcessingRules(ctx, b, params)
	})
}

func (inv *Inventory) ImportHWInvStorage(ctx context.Context, params map[string]any) (string, error) {
	var out string
	err := inv.client.runExtOp(ctx, OpHWInvStorageImportHWInvStorage2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.ImportHWInvStorage(ctx, b, params)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete ImportHWInvStorage", err)
	}
	return out, nil
}

func (inv *Inventory) ImportHWInvStorageCancel(ctx context.Context, requestID string) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageImportHWInvStorageCancel, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.ImportHWInvStorageCancel(ctx, b, requestID)
	})
}

func (inv *Inventory) DelHWInvObject2(ctx context.Context, objIDs []int) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageDelHWInvObject2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.DelHWInvObject2(ctx, b, objIDs)
	})
}

func (inv *Inventory) SetHWInvCorpFlag2(ctx context.Context, objID int, flag bool) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageSetCorpFlag2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.SetHWInvCorpFlag2(ctx, b, objID, flag)
	})
}

func (inv *Inventory) SetHWInvWriteOffFlag2(ctx context.Context, objID int, flag bool) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageSetWriteOffFlag2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.SetHWInvWriteOffFlag2(ctx, b, objID, flag)
	})
}

func (inv *Inventory) AddHWInvDynColumn(ctx context.Context, name string) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageAddDynColumn, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.AddHWInvDynColumn(ctx, b, name)
	})
}

func (inv *Inventory) DelHWInvDynColumn(ctx context.Context, columnID string) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageDelDynColumn, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.DelHWInvDynColumn(ctx, b, columnID)
	})
}

func (inv *Inventory) SetObservedApps(ctx context.Context, apps []string) error {
	return inv.client.runExtOp(ctx, OpInventoryApiSetObservedApps, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.SetObservedApps(ctx, b, apps)
	})
}

func (inv *Inventory) DeleteUninstalledApps(ctx context.Context, apps []string) error {
	return inv.client.runExtOp(ctx, OpInventoryApiDeleteUninstalledApps, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.DeleteUninstalledApps(ctx, b, apps)
	})
}

func (inv *Inventory) ExportHWInvStorage2(ctx context.Context, exportType kscapi.HWInvExportType) (string, error) {
	var out string
	err := inv.client.runExtOp(ctx, OpHWInvStorageExportHWInvStorage2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.ExportHWInvStorage2(ctx, b, exportType)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not start hardware inventory export", err)
	}
	return out, nil
}

func (inv *Inventory) ExportHWInvStorageGetData(ctx context.Context, asyncID string, maxBytes int) (kscapi.HWInvExportChunk, error) {
	var out kscapi.HWInvExportChunk
	err := inv.client.runExtOp(ctx, OpHWInvStorageExportHWInvStorageGetData, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = inv.client.native.ExportHWInvStorageGetData(ctx, b, asyncID, maxBytes)
		return rerr
	})
	if err != nil {
		return kscapi.HWInvExportChunk{}, upstreamError("could not read hardware inventory export data", err)
	}
	return out, nil
}

func (inv *Inventory) ExportHWInvStorageCancel(ctx context.Context, asyncID string) error {
	return inv.client.runExtOp(ctx, OpHWInvStorageExportHWInvStorageCancel, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return inv.client.native.ExportHWInvStorageCancel(ctx, b, asyncID)
	})
}

// Facades for Tasks, Policies, Events/Incidents/Reports.
type Tasks struct{ client *Client }

type Policies struct{ client *Client }

type Events struct{ client *Client }

type Incidents struct{ client *Client }

type Reports struct{ client *Client }

func (c *Client) Tasks() *Tasks { return &Tasks{client: c} }

func (c *Client) Policies() *Policies { return &Policies{client: c} }

func (c *Client) Events() *Events { return &Events{client: c} }

func (c *Client) Incidents() *Incidents { return &Incidents{client: c} }

func (c *Client) Reports() *Reports { return &Reports{client: c} }

// --- Tasks ---

func decodeRawValue(raw jsontext.Value) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, upstreamError("could not decode KSC response", err)
	}
	return out, nil
}

func decodeRawMap(raw map[string]jsontext.Value) (map[string]any, error) {
	if raw == nil {
		return nil, nil
	}
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		dv, err := decodeRawValue(v)
		if err != nil {
			return nil, err
		}
		out[k] = dv
	}
	return out, nil
}

func decodeRawSlice(raw []map[string]jsontext.Value) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		dm, err := decodeRawMap(item)
		if err != nil {
			return nil, err
		}
		out = append(out, dm)
	}
	return out, nil
}

// Facades for Delivery/Licensing and Access Control/Topology.
type Delivery struct{ client *Client }

type Licensing struct{ client *Client }

type Access struct{ client *Client }

type Topology struct{ client *Client }

func (c *Client) Delivery() *Delivery { return &Delivery{client: c} }

func (c *Client) Licensing() *Licensing { return &Licensing{client: c} }

func (c *Client) Access() *Access { return &Access{client: c} }

func (c *Client) Topology() *Topology { return &Topology{client: c} }

// --- Delivery ---

// Facades for Server Settings, Application Control, and Mobile Devices.
type Server struct{ client *Client }

type AppControl struct{ client *Client }

type Mobile struct{ client *Client }

func (c *Client) Server() *Server { return &Server{client: c} }

func (c *Client) AppControl() *AppControl { return &AppControl{client: c} }

func (c *Client) Mobile() *Mobile { return &Mobile{client: c} }

// --- Server Settings ---
