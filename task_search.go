package kscapiadapter

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// TaskSearch selects current tasks. Name matches a literal substring.
// Group narrows to tasks directly assigned to the specified group.
type TaskSearch struct {
	PageRequest
	Group   *GroupRef `json:"group,omitempty"`
	Name    string    `json:"name,omitempty"`
	Product string    `json:"product,omitempty"`
	Kind    string    `json:"kind,omitempty"`
}

// TaskItem is the list projection. Failed, when reported, is a task-level
// counter and cannot be attributed to an individual invocation.
type TaskItem struct {
	Ref              ResourceRef `json:"ref"`
	Number           *int        `json:"number,omitempty"`
	Name             string      `json:"name,omitempty"`
	Kind             string      `json:"kind,omitempty"`
	Product          string      `json:"product,omitempty"`
	Version          string      `json:"version,omitempty"`
	Assignment       string      `json:"assignment"`
	GroupRef         *GroupRef   `json:"group_ref,omitempty"`
	GroupName        string      `json:"group_name,omitempty"`
	IncludeSecondary *bool       `json:"include_secondary,omitempty"`
	Failed           *int        `json:"failed,omitempty"`
}

func taskDestination(code *int) string {
	if code != nil {
		switch *code {
		case 0:
			return "group"
		case 1:
			return "selection"
		case 2:
			return "secondary_servers"
		case 3:
			return "server"
		case 4:
			return "devices"
		}
	}
	return "unknown"
}

func searchText(values ...string) error {
	for _, s := range values {
		if s != "" && (!utf8.ValidString(s) || strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > maxFilterLength || !validLiteral.MatchString(s)) {
			return apiError(ErrInvalidRequest, "expected literal search text", nil)
		}
	}
	return nil
}

// Search lists visible tasks without returning task credentials, settings or
// session-owned handles.
func (t *Tasks) Search(ctx context.Context, q TaskSearch) (ListPage[TaskItem], error) {
	var page ListPage[TaskItem]
	if err := searchText(q.Name, q.Kind, q.Product); err != nil {
		return page, err
	}
	c := t.client
	limit, err := q.size(c)
	if err != nil {
		return page, err
	}
	err = c.runExtOp(ctx, OpSearchTasks, 0, func(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace) error {
		query := kscapi.TaskCriteria{Name: q.Name, Product: q.Product, Kind: q.Kind}
		if q.Group != nil {
			id, e := c.groupForRead(ctx, b, tr, OpSearchTasks, *q.Group)
			if e != nil {
				return e
			}
			query.Group = &id
		}
		var rootIDs groupRootIDs
		if q.Group == nil {
			roots, e := c.readGroupRootIDs(ctx, b, tr.ID, "", nil)
			if e != nil {
				return e
			}
			rootIDs = roots
		}
		window, e := c.native.GroupTasks(ctx, b, query, q.Offset, limit)
		if e != nil {
			return e
		}
		rows := make([]kscapi.TaskListRow, 0, len(window.Rows))
		for _, row := range window.Rows {
			data, e := kscapi.DecodeTaskListRow(row)
			if e != nil {
				return e
			}
			if query.Group != nil && (data.Group == nil || *data.Group != *query.Group) {
				return apiError(ErrNotFound, "unavailable group", nil)
			}
			if data.Group != nil && *data.Group >= 0 {
				if e = c.authorize(ctx, Intent{Operation: OpSearchTasks, Impact: ImpactRead, TargetGeneration: c.generation, ResolvedGroupID: new(*data.Group)}); e != nil {
					return e
				}
			}
			rows = append(rows, data)
		}
		items := make([]TaskItem, 0, len(rows))
		for _, data := range rows {
			ref, e := c.EncodeResourceRef(RefKindTask, data.ID)
			if e != nil {
				return kscapi.ErrMalformedResponse
			}
			item := TaskItem{Ref: ref, Name: data.Name, Number: data.Number, Kind: data.Kind, Product: data.Product, Version: data.Version, Failed: data.Failed, Assignment: taskDestination(data.Assignment), IncludeSecondary: data.IncludeSecondary}
			if data.Group != nil && *data.Group >= 0 {
				if q.Group != nil {
					item.GroupRef = new(*q.Group)
				} else {
					groupRef, refErr := groupRecordRefWithRoots(c.key, c.generation, *data.Group, rootIDs)
					if refErr != nil {
						return refErr
					}
					item.GroupRef = &groupRef
				}
				item.GroupName = data.GroupName
			}
			items = append(items, item)
		}
		page = listPage(items, q.Offset, window)
		return nil
	})
	if err != nil {
		return ListPage[TaskItem]{}, upstreamError("could not search tasks", err)
	}
	return page, nil
}
