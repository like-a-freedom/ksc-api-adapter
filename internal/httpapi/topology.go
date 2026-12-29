package httpapi

import (
	"context"
	"net/http"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func (h *Handler) serveChildServersList(w *responseWriter, r *http.Request, requestID string) {
	groupID, ok := singleQueryInt(r, "group_id", 0)
	if !ok || groupID < -1 {
		WriteProblem(w, http.StatusUnprocessableEntity, string(adapter.ErrInvalidRequest), "invalid group_id", requestID, "", nil)
		return
	}
	h.serveReadNoBody(w, r, requestID, func(ctx context.Context) (any, error) {
		items, err := h.client.Topology().ListChildServers(ctx, groupID)
		if err != nil {
			return nil, err
		}
		return h.serverList(items, "KLSRVH_SRV_ID", adapter.RefKindServer)
	})
}

func (h *Handler) serveServerInfoGet(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByIntRefETag(w, r, requestID, "/v1/topology/servers/{ref}", adapter.RefKindServer, func(ctx context.Context, id int) (any, error) {
		return h.client.Topology().GetServerInfo(ctx, id, defaultServerFields)
	}, true)
}

func (h *Handler) serveServerDelete(w *responseWriter, r *http.Request, requestID string) {
	h.serveDeleteByIntRefWithResolve(w, r, requestID, "/v1/topology/servers/{ref}", "deleteServer", adapter.RefKindServer, func(ctx context.Context, id int) (adapter.ETag, error) {
		_, tag, err := h.resolveServerETag(ctx, id)
		return tag, err
	}, func(ctx context.Context, id int) error {
		return h.client.Topology().DeleteServer(ctx, id)
	})
}

func (h *Handler) serveServerDeletePreview(w *responseWriter, r *http.Request, requestID string) {
	h.serveDeleteByIntRefPreviewWithResolve(w, r, requestID, "/v1/topology/servers/{ref}/preview", "deleteServer", adapter.RefKindServer, h.resolveServerETag, []adapter.RiskItem{{Code: "topology_impact", Message: "Removes secondary Administration Server registration"}})
}

func (h *Handler) serveVServersList(w *responseWriter, r *http.Request, requestID string) {
	parentGroup, ok := singleQueryInt(r, "parent_group_id", 0)
	if !ok || parentGroup < -1 {
		WriteProblem(w, http.StatusUnprocessableEntity, string(adapter.ErrInvalidRequest), "invalid parent_group_id", requestID, "", nil)
		return
	}
	h.serveReadNoBody(w, r, requestID, func(ctx context.Context) (any, error) {
		items, err := h.client.Topology().ListVServers(ctx, parentGroup)
		if err != nil {
			return nil, err
		}
		return h.serverList(items, "KLVSRV_ID", adapter.RefKindVServer)
	})
}

func (h *Handler) serveVServerInfoGet(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByIntRefETag(w, r, requestID, "/v1/topology/vservers/{ref}", adapter.RefKindVServer, func(ctx context.Context, id int) (any, error) {
		return h.client.Topology().GetVServerInfo(ctx, id, nil)
	}, true)
}

func (h *Handler) serveVServerStatsGet(w *responseWriter, r *http.Request, requestID string) {
	days, ok := singleQueryInt(r, "max_agent_inactivity_days", 30)
	if !ok || days <= 0 {
		WriteProblem(w, http.StatusUnprocessableEntity, string(adapter.ErrInvalidRequest), "max_agent_inactivity_days must be positive", requestID, "", nil)
		return
	}
	h.serveReadByIntRef(w, r, requestID, "/v1/topology/vservers/{ref}/stats", adapter.RefKindVServer, func(ctx context.Context, id int) (any, error) {
		return h.client.Topology().VServerStats(ctx, id, days)
	})
}

func (h *Handler) serveVServerDelete(w *responseWriter, r *http.Request, requestID string) {
	h.serveDeleteByIntRefWithResolve(w, r, requestID, "/v1/topology/vservers/{ref}", "deleteVServer", adapter.RefKindVServer, func(ctx context.Context, id int) (adapter.ETag, error) {
		_, tag, err := h.resolveVServerETag(ctx, id)
		return tag, err
	}, func(ctx context.Context, id int) error {
		return h.client.Topology().DeleteVServer(ctx, id)
	})
}

func (h *Handler) serveVServerDeletePreview(w *responseWriter, r *http.Request, requestID string) {
	h.serveDeleteByIntRefPreviewWithResolve(w, r, requestID, "/v1/topology/vservers/{ref}/preview", "deleteVServer", adapter.RefKindVServer, h.resolveVServerETag, []adapter.RiskItem{{Code: "topology_impact", Message: "Removes virtual Administration Server and its scoped context"}})
}

func (h *Handler) serveRegisterServer(w *responseWriter, r *http.Request, requestID string) {
	var body struct {
		Req adapter.ServerRegistration `json:"req"`
	}
	decode := func() bool { return h.decodeStrictBody(w, r, requestID, &body) }
	h.serveWriteBody(w, r, requestID, "registerServer", decode, func(ctx context.Context) (any, int, error) {
		out, err := h.client.Topology().RegisterServer(ctx, body.Req)
		if err != nil {
			return nil, 0, err
		}
		return out, http.StatusCreated, nil
	})
}

func (h *Handler) serveUpdateServer(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/servers/{ref}", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body struct {
		Info map[string]any `json:"info"`
	}
	decode := func() bool { return h.decodeStrictBody(w, r, requestID, &body) }
	h.serveWriteBody(w, r, requestID, "updateServer", decode, func(ctx context.Context) (any, int, error) {
		if err := h.client.Topology().UpdateServer(ctx, refID, body.Info); err != nil {
			return nil, 0, err
		}
		return map[string]any{"ok": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveFindSlaveServers(w *responseWriter, r *http.Request, requestID string) {
	var body struct {
		Filter         string         `json:"filter"`
		FieldsToReturn []string       `json:"fields_to_return"`
		FieldsToOrder  []string       `json:"fields_to_order"`
		Params         map[string]any `json:"params"`
		MaxLifeTime    int            `json:"max_life_time"`
	}
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	h.servePage(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Topology().FindSlaveServers(ctx, body.Filter, body.FieldsToReturn, body.FieldsToOrder, body.Params, body.MaxLifeTime)
	})
}

func (h *Handler) serveAddVServerInfo(w *responseWriter, r *http.Request, requestID string) {
	var body struct {
		DisplayName string `json:"display_name"`
		ParentGroup int    `json:"parent_group"`
	}
	decode := func() bool { return h.decodeStrictBody(w, r, requestID, &body) }
	h.serveWriteBody(w, r, requestID, "addVServerInfo", decode, func(ctx context.Context) (any, int, error) {
		out, err := h.client.Topology().AddVServerInfo(ctx, body.DisplayName, body.ParentGroup)
		if err != nil {
			return nil, 0, err
		}
		return out, http.StatusCreated, nil
	})
}

func (h *Handler) serveUpdateVServerInfo(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/vservers/{ref}", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindVServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body struct {
		Info map[string]any `json:"info"`
	}
	decode := func() bool { return h.decodeStrictBody(w, r, requestID, &body) }
	h.serveWriteBody(w, r, requestID, "updateVServerInfo", decode, func(ctx context.Context) (any, int, error) {
		if err := h.client.Topology().UpdateVServerInfo(ctx, refID, body.Info); err != nil {
			return nil, 0, err
		}
		return map[string]any{"ok": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveMoveVServer(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/vservers/{ref}/move", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindVServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body struct {
		NewParentGroup int `json:"new_parent_group"`
	}
	decode := func() bool { return h.decodeStrictBody(w, r, requestID, &body) }
	h.serveWriteBody(w, r, requestID, "moveVServer", decode, func(ctx context.Context) (any, int, error) {
		if err := h.client.Topology().MoveVServer(ctx, refID, body.NewParentGroup); err != nil {
			return nil, 0, err
		}
		return map[string]any{"ok": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveSetVServerPermissions(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/vservers/{ref}/permissions", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindVServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body struct {
		Permissions map[string]any `json:"permissions"`
		Protection  bool           `json:"protection"`
	}
	decode := func() bool { return h.decodeStrictBody(w, r, requestID, &body) }
	h.serveWriteBody(w, r, requestID, "setPermissions", decode, func(ctx context.Context) (any, int, error) {
		if err := h.client.Topology().SetVServerPermissions(ctx, refID, body.Permissions, body.Protection); err != nil {
			return nil, 0, err
		}
		return map[string]any{"ok": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveGetVServerPermissions(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/vservers/{ref}/permissions", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindVServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.serveReadNoBody(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Topology().GetVServerPermissions(ctx, refID)
	})
}

func (h *Handler) serveGetVServerStatistic(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/vservers/{ref}/statistic", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindVServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.serveReadNoBody(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Topology().GetVServerStatistic(ctx, refID)
	})
}

func (h *Handler) serveRecallCertAndCloseConnections(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/vservers/{ref}/recall-cert", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindVServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	decode := func() bool { return true }
	h.serveWriteBody(w, r, requestID, "recallCertAndCloseConnections", decode, func(ctx context.Context) (any, int, error) {
		if err := h.client.Topology().RecallCertAndCloseConnections(ctx, refID); err != nil {
			return nil, 0, err
		}
		return map[string]any{"ok": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveGetGroupSyncInfo(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/group-sync/{ref}", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body struct {
		Fields []string `json:"fields"`
	}
	if !h.decodeReadInput(w, r, requestID, &body) {
		return
	}
	h.serveReadResult(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Topology().GetGroupSyncInfo(ctx, refID, body.Fields)
	})
}

func (h *Handler) serveGetGroupSyncHostsInfo(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/group-sync/{ref}/hosts/find", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body struct {
		FieldsToReturn []string `json:"fields_to_return"`
		FieldsToOrder  []string `json:"fields_to_order"`
		LifeTime       int      `json:"life_time"`
	}
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	h.servePage(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Topology().GetGroupSyncHostsInfo(ctx, refID, body.FieldsToReturn, body.FieldsToOrder, body.LifeTime)
	})
}

func (h *Handler) serveGetGroupSyncDeliveryTime(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/topology/group-sync/{ref}/delivery-time", r.URL.Path)
	refID, ok := h.client.VerifyIntResourceRef(raw, adapter.RefKindServer)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body struct {
		HostID string `json:"host_id"`
	}
	if !h.decodeReadInput(w, r, requestID, &body) {
		return
	}
	h.serveReadResult(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Topology().GetGroupSyncDeliveryTime(ctx, refID, body.HostID)
	})
}

func (h *Handler) serverList(data any, field string, kind adapter.RefKind) (any, error) {
	items, ok := data.([]any)
	if !ok {
		return data, nil
	}
	for _, row := range items {
		item, ok := row.(map[string]any)
		if !ok {
			continue
		}
		if err := h.addItemRef(item, field, kind); err != nil {
			return nil, err
		}
	}
	return data, nil
}
