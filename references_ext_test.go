package kscapiadapter

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResourceRefRoundTripAndKindIsolation(t *testing.T) {
	key, err := NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{key: key, generation: "gen-test"}

	ref, err := c.EncodeResourceRef(RefKindTask, "task-guid-1")
	if err != nil {
		t.Fatalf("EncodeResourceRef: %v", err)
	}
	if !strings.HasPrefix(ref.String(), "tsk_1_") {
		t.Fatalf("unexpected prefix: %s", ref.String())
	}
	if id, ok := c.VerifyResourceRef(ref.String(), RefKindTask); !ok || id != "task-guid-1" {
		t.Fatalf("VerifyResourceRef(task) = (%q, %v)", id, ok)
	}
	if _, ok := c.VerifyResourceRef(ref.String(), RefKindPolicy); ok {
		t.Fatal("task ref must not verify as policy ref")
	}

	raw, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	var decoded ResourceRef
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded != ref {
		t.Fatalf("decoded = %+v, want %+v", decoded, ref)
	}

	intRef, err := c.EncodeIntResourceRef(RefKindMoveRule, 42)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := c.VerifyIntResourceRef(intRef.String(), RefKindMoveRule); !ok || id != 42 {
		t.Fatalf("VerifyIntResourceRef = (%d, %v)", id, ok)
	}
	other := &Client{key: key, generation: "gen-other"}
	if _, ok := other.VerifyIntResourceRef(intRef.String(), RefKindMoveRule); ok {
		t.Fatal("ref signed under different generation must not verify")
	}
}

func TestEncodeResourceRefRejectsOversizedTokenAndRoundTripsMaximum(t *testing.T) {
	key, err := NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{key: key, generation: "ref-limit-generation"}

	maxIDLength := 0
	for n := 1; n <= maxReferenceLength; n++ {
		encoded, err := encodeRef(key, string(RefKindSoftware), c.generation, []string{strings.Repeat("x", n)})
		if err != nil {
			t.Fatalf("encode boundary selector length %d: %v", n, err)
		}
		if len(encoded) <= maxReferenceLength {
			maxIDLength = n
		}
	}
	if maxIDLength == 0 {
		t.Fatal("no software identifier fits the reference limit")
	}

	maxRef, err := c.EncodeResourceRef(RefKindSoftware, strings.Repeat("x", maxIDLength))
	if err != nil || len(maxRef.String()) > maxReferenceLength {
		t.Fatalf("maximum fitting software ref length=%d err=%v", len(maxRef.String()), err)
	}
	parsed, err := ParseResourceRef(maxRef.String())
	if err != nil || parsed != maxRef {
		t.Fatalf("ParseResourceRef(maximum) = %q, %v", parsed.String(), err)
	}
	if id, ok := c.VerifyResourceRef(parsed.String(), RefKindSoftware); !ok || id != strings.Repeat("x", maxIDLength) {
		t.Fatalf("VerifyResourceRef(maximum) = id length %d, valid %t", len(id), ok)
	}

	tooLong := strings.Repeat("x", maxIDLength+1)
	encodedTooLong, err := encodeRef(key, string(RefKindSoftware), c.generation, []string{tooLong})
	if err != nil || len(encodedTooLong) <= maxReferenceLength {
		t.Fatalf("test boundary did not exceed limit: encoded length=%d err=%v", len(encodedTooLong), err)
	}
	if ref, err := c.EncodeResourceRef(RefKindSoftware, tooLong); err == nil {
		t.Fatalf("oversized software ref was issued with length %d", len(ref.String()))
	}
	if _, err := c.EncodeResourceRef(RefKindSoftware, strings.Repeat("x", 800)); err == nil {
		t.Fatal("800-character software ID produced an unusable reference")
	}
}
