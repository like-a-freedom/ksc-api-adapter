package kscapiadapter

import (
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
)

func TestProjectOSVersionUsesOnlySupportedKSCFormats(t *testing.T) {
	intValue := func(value int) *int { return &value }
	stringValue := func(value string) *string { return &value }
	cases := []struct {
		name string
		row  kscapi.HostRow
		want string
	}{
		{
			name: "Linux packed kernel tuple",
			row: kscapi.HostRow{HostAttributes: kscapi.HostAttributes{
				OS: stringValue("Linux"), PlatformType: intValue(kscapi.PlatformTypeLinux), OSVersionMajor: intValue(1284), OSVersionMinor: intValue(153), OSBuildNumber: intValue(999),
			}},
			want: "Linux kernel 5.4.0.153",
		},
		{
			name: "verified Linux tuple keeps encoded fourth component",
			row: kscapi.HostRow{HostAttributes: kscapi.HostAttributes{
				OS: stringValue("Linux"), PlatformType: intValue(kscapi.PlatformTypeLinux), OSVersionMajor: intValue(1795), OSVersionMinor: intValue(1792),
			}},
			want: "Linux kernel 7.3.7.0",
		},
		{
			name: "Windows version with build",
			row: kscapi.HostRow{HostAttributes: kscapi.HostAttributes{
				OS: stringValue("Windows Server"), PlatformType: intValue(2), OSVersionMajor: intValue(10), OSVersionMinor: intValue(0), OSBuildNumber: intValue(20348),
			}},
			want: "10.0.20348",
		},
		{
			name: "Windows version without build does not invent a component",
			row: kscapi.HostRow{HostAttributes: kscapi.HostAttributes{
				OS: stringValue("Windows"), PlatformType: intValue(2), OSVersionMajor: intValue(10), OSVersionMinor: intValue(0),
			}},
			want: "10.0",
		},
		{
			name: "unsupported platform remains unknown",
			row: kscapi.HostRow{HostAttributes: kscapi.HostAttributes{
				OS: stringValue("FreeBSD"), PlatformType: intValue(3), OSVersionMajor: intValue(13), OSVersionMinor: intValue(2),
			}},
		},
		{
			name: "Linux label with another platform type remains unknown",
			row: kscapi.HostRow{HostAttributes: kscapi.HostAttributes{
				OS: stringValue("Linux"), PlatformType: intValue(1), OSVersionMajor: intValue(1795), OSVersionMinor: intValue(1792),
			}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := projectOSVersion(tc.row)
			if tc.want == "" {
				if got != nil {
					t.Fatalf("version = %q, want unknown", *got)
				}
				return
			}
			if got == nil || *got != tc.want {
				t.Fatalf("version = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestProjectDeviceKeepsUnknownAndNullOptionalFieldsDistinct(t *testing.T) {
	minor := 153
	row := kscapi.HostRow{
		HostAttributes: kscapi.HostAttributes{
			OS: new("Linux"), PlatformType: new(1), OSVersionMinor: &minor,
			Null: map[string]bool{kscapi.AttrOSBuildNumber: true, kscapi.AttrInfoUpdatedAt: true},
		},
	}
	device := projectDevice(ReferenceKey{}, "generation", row, []DeviceField{OSVersion, InfoUpdatedAt})
	if device.OSVersion != nil || device.InfoUpdatedAt != nil || len(device.Issues) != 2 {
		t.Fatalf("projected device = %+v", device)
	}
	if device.Issues[0] != (FieldIssue{Field: OSVersion, Reason: IssueUnknown}) || device.Issues[1] != (FieldIssue{Field: InfoUpdatedAt, Reason: IssueNull}) {
		t.Fatalf("field issues = %+v", device.Issues)
	}

	row = kscapi.HostRow{HostAttributes: kscapi.HostAttributes{
		OS: new("Linux"), PlatformType: new(kscapi.PlatformTypeLinux), OSVersionMinor: &minor,
		Null: map[string]bool{kscapi.AttrOSVersionMajor: true},
	}}
	device = projectDevice(ReferenceKey{}, "generation", row, []DeviceField{OSVersion})
	if len(device.Issues) != 1 || device.Issues[0] != (FieldIssue{Field: OSVersion, Reason: IssueNull}) {
		t.Fatalf("explicitly null version input = %+v", device.Issues)
	}
}
