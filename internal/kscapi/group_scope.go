package kscapi

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"slices"
)

// GroupBranch contains only the paths below the requested group. The root
// itself has an empty relative path. The slice preserves the server's order.
type GroupBranch struct {
	IDs   []int
	Paths map[int][]string
}

const (
	maxBranchGroups = 1024
	maxBranchDepth  = 32
)

// SearchBranch refuses incomplete trees. Narrowing a search silently here
// would make an empty page or a count indistinguishable from a complete one.
func (c *Client) SearchBranch(ctx context.Context, b *Budget, id int, recursive bool) (GroupBranch, error) {
	branch := GroupBranch{IDs: []int{id}, Paths: map[int][]string{id: {}}}
	if !recursive {
		return branch, nil
	}
	raw, err := c.GetSubgroups(ctx, b, id)
	if err != nil {
		return GroupBranch{}, err
	}
	if err = branch.add(raw, nil); err != nil {
		return GroupBranch{}, err
	}
	return branch, nil
}

func (branch *GroupBranch) add(raw jsontext.Value, parent []string) error {
	if raw.Kind() == 'n' {
		return nil
	}
	var list []struct {
		Type  string `json:"type"`
		Value struct {
			ID       *int           `json:"id"`
			Name     *string        `json:"name"`
			Children jsontext.Value `json:"groups"`
		} `json:"value"`
	}
	if raw.Kind() != '[' || json.Unmarshal(raw, &list) != nil {
		return ErrMalformedResponse
	}
	for _, child := range list {
		v := child.Value
		if len(parent) >= maxBranchDepth || len(branch.IDs) >= maxBranchGroups {
			return ErrBudgetExceeded
		}
		if child.Type != "params" || v.ID == nil || *v.ID <= 0 || *v.ID > math.MaxInt32 || v.Name == nil {
			return ErrMalformedResponse
		}
		id := *v.ID
		if _, ok := branch.Paths[id]; ok {
			return ErrMalformedResponse
		}
		path := append(slices.Clone(parent), *v.Name)
		branch.IDs = append(branch.IDs, id)
		branch.Paths[id] = path
		if len(v.Children) != 0 {
			if err := branch.add(v.Children, path); err != nil {
				return err
			}
		}
	}
	return nil
}
