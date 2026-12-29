package kscapi

import "sync"

// methodPolicy defines transport safety and envelope decoding behavior for an
// allowlisted KSC OpenAPI v1.0 method path.
type methodPolicy struct {
	replayUnsafe bool
	ackOnly      bool // expects empty acknowledgement {}
	rawDecode    bool // calls rpc.decodeRaw(body) for non-PxgRetVal out-param envelopes
	allowNull    bool // passes envelope to rpc.decode even when PxgRetVal is empty or null
}

// Build the transport allowlist once. A duplicate with different replay or
// decoding semantics is a programming error, independent of registration order.
var methodRegistry = sync.OnceValue(func() map[string]methodPolicy {
	registry := make(map[string]methodPolicy)
	for _, domain := range []func() map[string]methodPolicy{
		baseMethodPolicies, groupsMethodPolicies, taskMethodPolicies, policyMethodPolicies, eventMethodPolicies, deliveryMethodPolicies, accessTopologyMethodPolicies, serverMethodPolicies, groupsMethodPoliciesRemainder,
	} {
		for method, policy := range domain() {
			if prior, ok := registry[method]; ok && prior != policy {
				panic("conflicting KSC method policies for " + method)
			}
			registry[method] = policy
		}
	}
	return registry
})

func lookupMethodPolicy(method string) (methodPolicy, bool) {
	p, ok := methodRegistry()[method]
	return p, ok
}

func baseMethodPolicies() map[string]methodPolicy {
	return map[string]methodPolicy{
		// Replay-safe reads (PxgRetVal).
		MethodGroupIdGroups:     {},
		MethodGroupIdUnassigned: {},
		MethodGetGroupInfoEx:    {},
		MethodGetHostInfo:       {},

		// Replay-unsafe accessor creation and mutations.
		MethodViewOpen:         {replayUnsafe: true, rawDecode: true},
		MethodViewCount:        {replayUnsafe: true},
		MethodViewRange:        {replayUnsafe: true, rawDecode: true},
		MethodViewClose:        {replayUnsafe: true, ackOnly: true},
		MethodFindHosts:        {replayUnsafe: true},
		MethodFindGroups:       {replayUnsafe: true},
		MethodAddGroup:         {replayUnsafe: true},
		MethodUpdateGroup:      {replayUnsafe: true, ackOnly: true},
		MethodRemoveGroup:      {replayUnsafe: true, allowNull: true},
		MethodMoveHostsToGroup: {replayUnsafe: true, ackOnly: true},
		MethodRemoveHosts:      {replayUnsafe: true, ackOnly: true},
		MethodUpdateHost:       {replayUnsafe: true, ackOnly: true},
		MethodSendWolSignal:    {replayUnsafe: true, ackOnly: true},
	}
}

// SupportsMutation reports whether a descriptor's primary method is registered
// and disallows automatic replay after a session or transport failure.
func SupportsMutation(qualifiedName string) bool {
	policy, ok := lookupMethodPolicy("/api/v1.0/" + qualifiedName)
	return ok && policy.replayUnsafe
}
