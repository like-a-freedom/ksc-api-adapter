package kscapiadapter

import "sync"

// The registry is built once. Its slices and indexes never escape the package.
type descriptorIndex struct {
	all       []OperationDescriptor
	byID      map[Operation]int
	byOpenAPI map[string]int
}

var descriptors = sync.OnceValue(func() descriptorIndex {
	idx := descriptorIndex{byID: make(map[Operation]int), byOpenAPI: make(map[string]int)}
	for _, domain := range []func() []OperationDescriptor{
		BaselineDescriptors, CoreDescriptors, TagsRulesDescriptors, NetworkRulesDescriptors,
		TasksEventsPolicyDescriptors, TaskClosureDescriptors, PolicyClosureDescriptors,
		EventClosureDescriptors, DeliveryClosureDescriptors, AccessClosureDescriptors,
		ServerClosureDescriptors, GroupRemainderDescriptors, DeliveryAccessDescriptors, ServerDescriptors,
	} {
		for _, d := range domain() {
			if err := d.Validate(); err != nil {
				panic("invalid operation descriptor " + string(d.ID) + ": " + err.Error())
			}
			_, duplicateID := idx.byID[d.ID]
			_, duplicateRoute := idx.byOpenAPI[d.OpenAPIOperationID]
			if duplicateID || duplicateRoute {
				panic("duplicate operation descriptor " + string(d.ID))
			}
			idx.byID[d.ID], idx.byOpenAPI[d.OpenAPIOperationID] = len(idx.all), len(idx.all)
			idx.all = append(idx.all, d)
		}
	}
	return idx
})

// AllDescriptors returns an independent snapshot in domain order.
func AllDescriptors() []OperationDescriptor {
	all := descriptors().all
	out := make([]OperationDescriptor, len(all))
	for i, d := range all {
		out[i] = d.Clone()
	}
	return out
}

// AllDescriptors returns all registered operation descriptors for this client.
func (c *Client) AllDescriptors() []OperationDescriptor { return AllDescriptors() }

// LookupDescriptor resolves a canonical dotted operation ID.
func LookupDescriptor(op Operation) (OperationDescriptor, bool) {
	idx := descriptors()
	i, ok := idx.byID[op]
	if !ok {
		return OperationDescriptor{}, false
	}
	return idx.all[i].Clone(), true
}

// LookupDescriptorByOpenAPIID resolves a camelCase OpenAPI operationId.
func LookupDescriptorByOpenAPIID(openAPIID string) (OperationDescriptor, bool) {
	idx := descriptors()
	i, ok := idx.byOpenAPI[openAPIID]
	if !ok {
		return OperationDescriptor{}, false
	}
	return idx.all[i].Clone(), true
}
