package kscapi

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"strings"
)

type TaskCriteria struct {
	Group               *int
	Name, Product, Kind string
}

func (c *Client) GroupTasks(ctx context.Context, b *Budget, query TaskCriteria, offset, limit int) (RecordWindow, error) {
	criteria := []string{"(nVServerId = 0)"}
	if query.Group != nil {
		criteria = append(criteria, fmt.Sprintf("(nGroupId = %d)", *query.Group))
	}
	if query.Name != "" {
		criteria = append(criteria, `(txtDisplayName = "*`+literal(query.Name)+`*")`)
	}
	if query.Product != "" {
		criteria = append(criteria, `(TASKID_PRODUCT_NAME = "`+literal(query.Product)+`")`)
	}
	if query.Kind != "" {
		criteria = append(criteria, `(TASK_NAME = "`+literal(query.Kind)+`")`)
	}
	filter := criteria[0]
	if len(criteria) > 1 {
		filter = "(&" + strings.Join(criteria, "") + ")"
	}
	fields := []string{"strGroupTaskId", "nGroupTaskId", "txtDisplayName", "TASK_NAME", "TASKID_PRODUCT_NAME", "TASKID_PRODUCT_VERSION", "nGroupId", "strGroupName", "nDestinationType", "bApplyToSlaves", "nVServerId", "nFinishedFailCount"}
	return c.view(ctx, b, "GroupTasksSrvView", filter, fields, []EventOrderField{{Name: "strGroupTaskId", Asc: true}}, map[string]any{"nGroupId": -1}, offset, limit)
}

type TaskListRow struct {
	ID, Name, Kind, Product, Version, GroupName string
	Number, Group, Assignment, Failed           *int
	IncludeSecondary                            *bool
}

// On KSC 17 strGroupTaskId is accepted by Tasks.GetTask. The strTask
// column identifies the provider task and is not interchangeable with it.
func DecodeTaskListRow(raw map[string]jsontext.Value) (TaskListRow, error) {
	r := rowReader{values: raw}
	t := TaskListRow{
		ID: r.text("strGroupTaskId"), Name: r.text("txtDisplayName"), Kind: r.text("TASK_NAME"), Product: r.text("TASKID_PRODUCT_NAME"), Version: r.text("TASKID_PRODUCT_VERSION"), GroupName: r.text("strGroupName"),
		Number: r.integer("nGroupTaskId"), Group: r.integer("nGroupId"), Assignment: r.integer("nDestinationType"), Failed: r.integer("nFinishedFailCount"), IncludeSecondary: r.boolean("bApplyToSlaves"),
	}
	server := r.integer("nVServerId")
	if r.err != nil || server == nil || *server != 0 || t.ID == "" || t.Group == nil || *t.Group < -1 || t.Failed != nil && *t.Failed < 0 {
		return TaskListRow{}, ErrMalformedResponse
	}
	return t, nil
}
