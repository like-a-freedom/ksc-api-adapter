package kscapi

import (
	"encoding/json/jsontext"
	"testing"
)

func TestDecodeHostPlatformType(t *testing.T) {
	got, err := decodeHost(map[string]jsontext.Value{
		AttrHostName:     jsontext.Value(`"host-1"`),
		AttrPlatformType: jsontext.Value("6"),
	})
	if err != nil {
		t.Fatalf("decodeHost: %v", err)
	}
	if got.PlatformType == nil || *got.PlatformType != 6 {
		t.Fatalf("PlatformType = %v, want Linux enum value 6", got.PlatformType)
	}
}
