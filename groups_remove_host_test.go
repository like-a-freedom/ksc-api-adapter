package kscapiadapter

import (
	"context"
	"errors"
	"testing"
)

func TestLegacyRemoveHostRequiresSignedDeviceReference(t *testing.T) {
	groups := &Groups{client: &Client{}}
	err := groups.RemoveHost(context.Background(), "device-guid-1")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != ErrInvalidRequest {
		t.Fatalf("legacy RemoveHost error = %v, want typed ErrInvalidRequest", err)
	}
	if apiErr.Message == "" {
		t.Fatal("legacy RemoveHost error does not describe the signed-reference migration")
	}
}
