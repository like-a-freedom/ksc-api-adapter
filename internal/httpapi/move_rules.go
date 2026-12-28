package httpapi

import (
	"context"
	"net/http"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func (h *Handler) serveMoveRuleCreate(w *responseWriter, r *http.Request, requestID string) {
	var body moveRuleBody
	h.serveWriteBody(w, r, requestID, "createMoveRule", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		id, err := h.client.Discovery().CreateMoveRule(ctx, body.toInput())
		if err != nil {
			return nil, 0, err
		}
		ref, rerr := h.client.EncodeIntResourceRef(adapter.RefKindMoveRule, id)
		if rerr != nil {
			return nil, 0, rerr
		}
		return map[string]any{"id": id, "ref": ref.String()}, http.StatusCreated, nil
	})
}

func (h *Handler) serveMoveRuleCreatePreview(w *responseWriter, r *http.Request, requestID string) {
	var body moveRuleBody
	h.serveWritePreview(w, r, requestID, "createMoveRule", &body)
}

func (h *Handler) serveMoveRuleUpdate(w *responseWriter, r *http.Request, requestID string) {
	var body moveRuleBody
	h.serveDiscoveryUpdate(w, r, requestID, "/v1/move-rules/{ref}", "updateMoveRule", adapter.RefKindMoveRule, &body, h.readMoveRule, func(ctx context.Context, id int) (any, error) {
		return map[string]any{"updated": true}, h.client.Discovery().UpdateMoveRule(ctx, id, body.toInput())
	})
}

func (h *Handler) serveMoveRuleUpdatePreview(w *responseWriter, r *http.Request, requestID string) {
	var body moveRuleBody
	h.serveDiscoveryUpdate(w, r, requestID, "/v1/move-rules/{ref}", "updateMoveRule", adapter.RefKindMoveRule, &body, h.readMoveRule, nil)
}

func (h *Handler) serveMoveRulesUpdate(w *responseWriter, r *http.Request, requestID string) {
	var body moveRulesUpdateBody
	h.serveWriteBody(w, r, requestID, "updateMoveRules", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		rules := make([]adapter.MoveRuleInput, len(body.Rules))
		for i, rule := range body.Rules {
			rules[i] = rule.toInput()
		}
		if err := h.client.Discovery().UpdateMoveRules(ctx, rules); err != nil {
			return nil, 0, err
		}
		return map[string]any{"updated": len(body.Rules)}, http.StatusOK, nil
	})
}

func (h *Handler) serveMoveRulesUpdatePreview(w *responseWriter, r *http.Request, requestID string) {
	var body moveRulesUpdateBody
	h.serveWritePreview(w, r, requestID, "updateMoveRules", &body)
}

func (h *Handler) serveMoveRuleOrder(w *responseWriter, r *http.Request, requestID string) {
	var body moveRulesOrderBody
	h.serveWriteBody(w, r, requestID, "setMoveRuleOrder", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		if err := h.client.Discovery().SetMoveRuleOrder(ctx, body.RuleIDs); err != nil {
			return nil, 0, err
		}
		return map[string]any{"ordered": len(body.RuleIDs)}, http.StatusOK, nil
	})
}

func (h *Handler) serveMoveRulesExecute(w *responseWriter, r *http.Request, requestID string) {
	var body moveRulesExecuteBody
	h.serveWriteBody(w, r, requestID, "executeMoveRulesNow", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		guid, err := h.client.Discovery().ExecuteMoveRulesNow(ctx, body.GroupID, body.RuleIDs, body.Options)
		if err != nil {
			return nil, 0, err
		}
		return map[string]any{"action_guid": guid}, http.StatusAccepted, nil
	})
}

// --- Scan ranges ---

func (h *Handler) serveMoveRulesList(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadNoBody(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Discovery().ListMoveRules(ctx)
	})
}

func (h *Handler) readMoveRule(ctx context.Context, id int) (any, error) {
	return h.client.Discovery().GetMoveRule(ctx, id)
}

func (h *Handler) serveMoveRuleGet(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByIntRefETag(w, r, requestID, "/v1/move-rules/{ref}", adapter.RefKindMoveRule, h.readMoveRule, true)
}

func (h *Handler) serveMoveRuleDelete(w *responseWriter, r *http.Request, requestID string) {
	h.serveDeleteByIntRef(w, r, requestID, "/v1/move-rules/{ref}", "deleteMoveRule", adapter.RefKindMoveRule, h.client.Discovery().DeleteMoveRule)
}

func (h *Handler) serveMoveRuleDeletePreview(w *responseWriter, r *http.Request, requestID string) {
	h.serveDeleteByIntRefPreview(w, r, requestID, "/v1/move-rules/{ref}/preview", "deleteMoveRule", adapter.RefKindMoveRule)
}

func discoveryRoutes() []route {
	return []route{
		{method: http.MethodPost, path: "/v1/move-rules", operationID: "createMoveRule", serve: (*Handler).serveMoveRuleCreate},
		{method: http.MethodPost, path: "/v1/move-rules/preview", operationID: "previewCreateMoveRule", serve: (*Handler).serveMoveRuleCreatePreview},
		{method: http.MethodPatch, path: "/v1/move-rules/{ref}", operationID: "updateMoveRule", serve: (*Handler).serveMoveRuleUpdate},
		{method: http.MethodPatch, path: "/v1/move-rules/{ref}/preview", operationID: "previewUpdateMoveRule", serve: (*Handler).serveMoveRuleUpdatePreview},
		{method: http.MethodPatch, path: "/v1/move-rules", operationID: "updateMoveRules", serve: (*Handler).serveMoveRulesUpdate},
		{method: http.MethodPatch, path: "/v1/move-rules/preview", operationID: "previewUpdateMoveRules", serve: (*Handler).serveMoveRulesUpdatePreview},
		{method: http.MethodPost, path: "/v1/move-rules/order", operationID: "setMoveRuleOrder", serve: (*Handler).serveMoveRuleOrder},
		{method: http.MethodPost, path: "/v1/move-rules/execute", operationID: "executeMoveRulesNow", serve: (*Handler).serveMoveRulesExecute},
		{method: http.MethodGet, path: "/v1/scan-ranges", operationID: "listScanRanges", serve: (*Handler).serveScanRangesList},
		{method: http.MethodPost, path: "/v1/scan-ranges", operationID: "createScanRange", serve: (*Handler).serveScanRangeCreate},
		{method: http.MethodPost, path: "/v1/scan-ranges/preview", operationID: "previewCreateScanRange", serve: (*Handler).serveScanRangeCreatePreview},
		{method: http.MethodPatch, path: "/v1/scan-ranges/{ref}", operationID: "updateScanRange", serve: (*Handler).serveScanRangeUpdate},
		{method: http.MethodPatch, path: "/v1/scan-ranges/{ref}/preview", operationID: "previewUpdateScanRange", serve: (*Handler).serveScanRangeUpdatePreview},
		{method: http.MethodPost, path: "/v1/scan-ranges/notify", operationID: "notifyScanTask", serve: (*Handler).serveScanRangeNotify},
		{method: http.MethodPost, path: "/v1/networks", operationID: "createNetwork", serve: (*Handler).serveNetworkCreate},
		{method: http.MethodPost, path: "/v1/networks/preview", operationID: "previewCreateNetwork", serve: (*Handler).serveNetworkCreatePreview},
		{method: http.MethodPatch, path: "/v1/networks/{ref}", operationID: "updateNetwork", serve: (*Handler).serveNetworkUpdate},
		{method: http.MethodPatch, path: "/v1/networks/{ref}/preview", operationID: "previewUpdateNetwork", serve: (*Handler).serveNetworkUpdatePreview},
		{method: http.MethodPost, path: "/v1/subnets", operationID: "createSubnet", serve: (*Handler).serveSubnetCreate},
		{method: http.MethodPost, path: "/v1/subnets/preview", operationID: "previewCreateSubnet", serve: (*Handler).serveSubnetCreatePreview},
		{method: http.MethodPatch, path: "/v1/subnets", operationID: "updateSubnet", serve: (*Handler).serveSubnetUpdate},
		{method: http.MethodDelete, path: "/v1/subnets", operationID: "deleteSubnet", serve: (*Handler).serveSubnetDelete},
		{method: http.MethodGet, path: "/v1/ad/ous/{ref}/children", operationID: "listAdChildOUs", serve: (*Handler).serveAdChildOUsList},
		{method: http.MethodGet, path: "/v1/ad/ous/{ref}/computers", operationID: "listAdChildComputers", serve: (*Handler).serveAdChildComputersList},
		{method: http.MethodGet, path: "/v1/ad/groups", operationID: "listAdGroups", serve: (*Handler).serveAdGroupsList},
		{method: http.MethodPatch, path: "/v1/ad/ous/{ref}", operationID: "updateAdOU", serve: (*Handler).serveAdOUUpdate},
		{method: http.MethodPost, path: "/v1/ad/ous", operationID: "createAdOU", serve: (*Handler).serveAdOUCreate},
		{method: http.MethodPost, path: "/v1/ad/ous/delete", operationID: "deleteAdOU", serve: (*Handler).serveAdOUDelete},
		{method: http.MethodGet, path: "/v1/tag-rules/{ref}", operationID: "getTagRule", serve: (*Handler).serveTagRuleGet},
		{method: http.MethodPatch, path: "/v1/tag-rules/{ref}", operationID: "updateTagRule", serve: (*Handler).serveTagRuleUpdate},
		{method: http.MethodPatch, path: "/v1/tag-rules/{ref}/preview", operationID: "previewUpdateTagRule", serve: (*Handler).serveTagRuleUpdatePreview},
		{method: http.MethodPost, path: "/v1/tag-rules/{ref}/execute", operationID: "executeTagRule", serve: (*Handler).serveTagRuleExecute},
		{method: http.MethodPost, path: "/v1/tag-rules/cancel", operationID: "cancelTagRuleAction", serve: (*Handler).serveTagRuleCancel},
		{method: http.MethodPost, path: "/v1/devices/tags", operationID: "getHostsTags", serve: (*Handler).serveHostsTags},
		{method: http.MethodGet, path: "/v1/custom-params/{ref}", operationID: "getCustomParams", serve: (*Handler).serveCustomParamsGet},
		{method: http.MethodPatch, path: "/v1/custom-params/{ref}", operationID: "setCustomParams", serve: (*Handler).serveCustomParamsSet},
		{method: http.MethodGet, path: "/v1/mobile/devices/{ref}/custom-params", operationID: "getCustomParamValues", serve: (*Handler).serveCustomParamValuesGet},
		{method: http.MethodPatch, path: "/v1/mobile/devices/{ref}/custom-params", operationID: "setCustomParamValues", serve: (*Handler).serveCustomParamValuesSet},
		{method: http.MethodGet, path: "/v1/devices/{ref}/keys", operationID: "getDeviceKeys", serve: (*Handler).serveDeviceKeysGet},
		{method: http.MethodGet, path: "/v1/inventory/removed-device-keys", operationID: "listRemovedDeviceKeys", serve: (*Handler).serveRemovedDeviceKeysList},
		{method: http.MethodGet, path: "/v1/inventory/hardware/objects/{ref}", operationID: "getHardwareInventoryObject", serve: (*Handler).serveHWInvObjectGet},
	}
}

// --- Move rules ---

type moveRuleBody struct {
	ID         *int           `json:"id,omitempty"`
	GroupID    *int           `json:"group_id,omitempty"`
	Name       *string        `json:"name,omitempty"`
	Enabled    *bool          `json:"enabled,omitempty"`
	AutoDelete *bool          `json:"auto_delete,omitempty"`
	Options    *int           `json:"options,omitempty"`
	Type       *int           `json:"type,omitempty"`
	Query      *string        `json:"query,omitempty"`
	Custom     map[string]any `json:"custom,omitempty"`
}

func (b moveRuleBody) toInput() adapter.MoveRuleInput {
	return adapter.MoveRuleInput{
		ID: b.ID, GroupID: b.GroupID, Name: b.Name, Enabled: b.Enabled, AutoDelete: b.AutoDelete,
		Options: b.Options, Type: b.Type, Query: b.Query, Custom: b.Custom,
	}
}

type moveRulesUpdateBody struct {
	Rules []moveRuleBody `json:"rules"`
}

type moveRulesOrderBody struct {
	RuleIDs []int `json:"rule_ids"`
}

type moveRulesExecuteBody struct {
	GroupID int   `json:"group_id"`
	RuleIDs []int `json:"rule_ids"`
	Options int   `json:"options,omitempty"`
}

// Preview and commit use the same verified identity and snapshot. A preview
// has no mutation callback, so it cannot dispatch a write.
func (h *Handler) serveDiscoveryUpdate(w *responseWriter, r *http.Request, requestID, pattern, op string, kind adapter.RefKind, body any, read func(context.Context, int) (any, error), mutate func(context.Context, int) (any, error)) {
	if !h.decodeStrictBody(w, r, requestID, body) {
		return
	}
	if mutate == nil {
		pattern += "/preview"
	}
	raw, _ := pathRef(pattern, r.URL.Path)
	desc, _ := adapter.LookupDescriptorByOpenAPIID(op)
	id, valid := h.client.VerifyIntResourceRef(raw, kind)
	resolve := resolveETagFrom(func(ctx context.Context) (any, error) { return read(ctx, id) })
	if mutate == nil {
		if !valid {
			h.writeOperationError(w, requestID, &adapter.Error{Code: adapter.ErrNotFound})
			return
		}
		current, tag, err := resolve(r.Context())
		if err != nil {
			h.writeOperationError(w, requestID, err)
			return
		}
		count := 1
		h.writePreviewCtx(r.Context(), w, requestID, desc, tag.HeaderValue(), current, body, &count, nil, nil)
		return
	}
	executeWritePipeline(w, r, requestID, raw, WritePipelineConfig{
		TargetGeneration: h.client.TargetGeneration(), KSCAccount: h.kscAccount, Descriptor: desc, Policy: h.policy, AuditSink: h.auditSink, Logger: h.logger,
		VerifyMAC: func(string) bool { return valid },
		Resolve: func(ctx context.Context, _ string) (adapter.ETag, error) {
			_, tag, err := resolve(ctx)
			return tag, err
		},
		MutateAny: func(ctx context.Context, _ time.Duration) (any, string, adapter.Outcome, adapter.Guarantee, *adapter.ReconcileHint, int, error) {
			payload, err := mutate(ctx, id)
			if err != nil {
				return nil, "", "", "", nil, 0, err
			}
			return payload, "", adapter.OutcomeSucceeded, adapter.GuaranteeAccepted, nil, http.StatusOK, nil
		},
	})
}
