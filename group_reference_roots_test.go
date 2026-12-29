package kscapiadapter

import (
	"bytes"
	"testing"
)

func TestGroupRootReferenceRoundTripsNoncanonicalNativeIDAndLegacyRole(t *testing.T) {
	key, err := NewReferenceKey(bytes.Repeat([]byte{0x71}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	for _, tc := range []struct {
		name string
		role RootRole
		id   int
	}{
		{name: "managed noncanonical", role: RoleManaged, id: 20},
		{name: "unassigned noncanonical", role: RoleUnassigned, id: 21},
		{name: "managed canonical", role: RoleManaged, id: 0},
		{name: "unassigned canonical", role: RoleUnassigned, id: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref, err := encodeGroupRootRefForID(key, "root-reference-generation", tc.role, tc.id)
			if err != nil {
				t.Fatalf("encode root ref: %v", err)
			}
			parsed, err := ParseGroupRef(ref.String())
			if err != nil || parsed != ref {
				t.Fatalf("ParseGroupRef = %v, %v; want %v", parsed, err, ref)
			}
			decodedRole, err := decodeGroupRootRef(key, "root-reference-generation", parsed)
			if err != nil || decodedRole != tc.role {
				t.Fatalf("decodeGroupRootRef = %q, %v; want %q", decodedRole, err, tc.role)
			}
			client := &Client{key: key, generation: "root-reference-generation"}
			if got, ok := client.ResolveGroupID(ref.String()); !ok || got != int64(tc.id) {
				t.Fatalf("ResolveGroupID = %d, %v; want %d", got, ok, tc.id)
			}
		})
	}
	legacy, err := encodeGroupRootRef(key, "root-reference-generation", RoleManaged)
	if err != nil {
		t.Fatalf("encode legacy root ref: %v", err)
	}
	parsed, err := ParseGroupRef(legacy.String())
	if err != nil || parsed != legacy {
		t.Fatalf("legacy root ParseGroupRef = %v, %v", parsed, err)
	}
	client := &Client{key: key, generation: "root-reference-generation"}
	if got, ok := client.ResolveGroupID(legacy.String()); !ok || got != 0 {
		t.Fatalf("legacy ResolveGroupID = %d, %v; want 0, true", got, ok)
	}
}
