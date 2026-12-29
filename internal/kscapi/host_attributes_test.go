package kscapi

import (
	"encoding/json"
	"encoding/json/jsontext"
	"testing"
	"time"
)

func TestDecodeHostPlatformVersionAndInfoUpdate(t *testing.T) {
	var params map[string]jsontext.Value
	const raw = `{"KLHST_WKS_PTYPE":1,"KLHST_WKS_OS_NAME":"Linux","KLHST_WKS_OS_VER_MAJOR":1284,"KLHST_WKS_OS_VER_MINOR":153,"KLHST_WKS_OS_BUILD_NUMBER":999,"KLHST_WKS_LAST_INFOUDATE":{"type":"datetime","value":"2026-12-24T05:09:59Z"}}`
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		t.Fatal(err)
	}
	row, err := decodeHost(params)
	if err != nil {
		t.Fatal(err)
	}
	if row.PlatformType == nil || *row.PlatformType != 1 || row.OSVersionMajor == nil || *row.OSVersionMajor != 1284 || row.OSVersionMinor == nil || *row.OSVersionMinor != 153 || row.OSBuildNumber == nil || *row.OSBuildNumber != 999 {
		t.Fatalf("numeric OS attributes were lost: %+v", row.HostAttributes)
	}
	want := time.Date(2026, 12, 24, 5, 9, 59, 0, time.UTC)
	if row.InfoUpdatedAt == nil || !row.InfoUpdatedAt.Equal(want) {
		t.Fatalf("info update time = %v, want %s", row.InfoUpdatedAt, want)
	}

	params = nil
	if err := json.Unmarshal([]byte(`{"KLHST_WKS_PTYPE":null,"KLHST_WKS_OS_VER_MAJOR":null,"KLHST_WKS_LAST_INFOUDATE":null}`), &params); err != nil {
		t.Fatal(err)
	}
	row, err = decodeHost(params)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{AttrPlatformType, AttrOSVersionMajor, AttrInfoUpdatedAt} {
		if !row.Null[field] {
			t.Errorf("null marker lost for %s", field)
		}
	}
	if row.PlatformType != nil || row.OSVersionMajor != nil || row.InfoUpdatedAt != nil {
		t.Fatalf("null values decoded as data: %+v", row.HostAttributes)
	}
}
