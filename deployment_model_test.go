package kscapiadapter

import (
	"encoding/json/jsontext"
	"strconv"
	"testing"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
)

func TestDeploymentScheduleOmitsEpochSentinel(t *testing.T) {
	info := map[string]any{
		"TASKSCH_FIRST_EXECUTION_TIME": jsontext.Value(`"1970-01-01T00:00:00Z"`),
	}
	got := taskSchedule(info, 2, "PRTS_EVENT_NONE")
	if got.FirstExecutionAt != nil {
		t.Fatalf("epoch sentinel was returned as a task date: %s", got.FirstExecutionAt)
	}
	if got.Mode != "unknown" {
		t.Fatalf("Mode = %q, want unknown for an unrecognized schedule", got.Mode)
	}
}

func TestDeploymentScheduleKeepsCredibleExecutionTime(t *testing.T) {
	want := time.Date(2026, time.December, 29, 10, 0, 0, 0, time.UTC)
	info := map[string]any{
		"klprts-TaskScheduleSubtype":   64,
		"TASKSCH_FIRST_EXECUTION_TIME": jsontext.Value(`"2026-12-29T10:00:00Z"`),
	}
	got := taskSchedule(info, jsontext.Value(`5`), "PRTS_EVENT_NONE")
	if got.FirstExecutionAt == nil || !got.FirstExecutionAt.Equal(want) {
		t.Fatalf("FirstExecutionAt = %v, want %s", got.FirstExecutionAt, want)
	}
}

func TestDeploymentTaskStatusPreservesUnknownCounters(t *testing.T) {
	unknown := deploymentTaskStatus(kscapi.TaskStatistics{AvailableCounters: []string{"Succeeded"}}, true)
	if unknown.State != "unknown" || unknown.Running != nil {
		t.Fatalf("missing running counter became a known state: %+v", unknown)
	}

	scheduled := deploymentTaskStatus(kscapi.TaskStatistics{
		Running: 0, Scheduled: 1, Paused: 0,
		AvailableCounters: []string{"Running", "Scheduled", "Paused"},
	}, true)
	if scheduled.State != "scheduled" || scheduled.Running == nil || *scheduled.Running != 0 {
		t.Fatalf("scheduled task status = %+v", scheduled)
	}
	pausedAndScheduled := deploymentTaskStatus(kscapi.TaskStatistics{
		Running: 0, Scheduled: 1, Paused: 1,
		AvailableCounters: []string{"Running", "Scheduled", "Paused"},
	}, true)
	if pausedAndScheduled.State != "paused" {
		t.Fatalf("paused instance was hidden by scheduled count: %+v", pausedAndScheduled)
	}

	unavailable := deploymentTaskStatus(kscapi.TaskStatistics{}, false)
	if unavailable.State != "unknown" || len(unavailable.AvailableCounters) != 0 {
		t.Fatalf("unavailable counters did not remain unknown: %+v", unavailable)
	}
}

func TestDeploymentTaskETagIgnoresLiveCounters(t *testing.T) {
	first := TaskDeployment{Effect: "installation", Status: DeploymentTaskStatus{State: "running"}}
	second := first
	second.Status = DeploymentTaskStatus{State: "no_active_instances"}
	if deploymentTaskETag(first) != deploymentTaskETag(second) {
		t.Fatal("live task counters changed the configuration ETag")
	}
}

func TestDeploymentTaskETagTracksAuthoritativeTaskGroupAndTargetGroups(t *testing.T) {
	base := TaskDeployment{
		Effect: "installation",
		Status: DeploymentTaskStatus{State: "running"},
		Assignment: DeploymentAssignment{
			Kind:           "fixed_devices",
			taskGroupID:    30,
			hasTaskGroup:   true,
			targetGroupIDs: []int{0},
		},
	}
	baseETag := deploymentTaskETag(base)

	movedCounter := base
	movedCounter.Status = DeploymentTaskStatus{State: "no_active_instances"}
	if got := deploymentTaskETag(movedCounter); got != baseETag {
		t.Fatalf("live task counters changed ETag: got %s, want %s", got, baseETag)
	}

	movedTaskGroup := base
	movedTaskGroup.Assignment.taskGroupID = 31
	if got := deploymentTaskETag(movedTaskGroup); got == baseETag {
		t.Fatalf("authoritative taskGroupID change 30 -> 31 did not change ETag: %s", got)
	}

	noTaskGroup := base
	noTaskGroup.Assignment.hasTaskGroup = false
	if got := deploymentTaskETag(noTaskGroup); got == baseETag {
		t.Fatalf("hasTaskGroup change true -> false did not change ETag: %s", got)
	}

	movedTargetGroup := base
	movedTargetGroup.Assignment.targetGroupIDs = []int{5}
	if got := deploymentTaskETag(movedTargetGroup); got == baseETag {
		t.Fatalf("targetGroupIDs change [0] -> [5] did not change ETag: %s", got)
	}
}

func TestDeploymentExactTargetComparisonUsesIdentitySets(t *testing.T) {
	selected := make([]string, 24)
	assigned := make([]string, 500)
	for i := range assigned {
		assigned[i] = string(rune(i + 1))
	}
	copy(selected, assigned[:len(selected)])
	got := compareResourceTargetRefs(selected, assigned)
	if !got.Valid || got.Equal || got.Additional != 476 || got.Missing != 0 {
		t.Fatalf("24 selected from 500 assigned = %+v", got)
	}

	selected = make([]string, 100)
	assigned = make([]string, 100)
	for i := range selected {
		selected[i] = "selected-" + strconv.Itoa(i)
		assigned[i] = "assigned-" + strconv.Itoa(i)
	}
	got = compareResourceTargetRefs(selected, assigned)
	if !got.Valid || got.Equal || got.Additional != 100 || got.Missing != 100 {
		t.Fatalf("equal-size distinct target sets = %+v", got)
	}
}

func TestDeploymentPlatformUsesKSCEnumValues(t *testing.T) {
	if got := deploymentPlatform(6, true); got != "linux" {
		t.Fatalf("platform 6 = %q, want linux", got)
	}
	if got := deploymentPlatform(2, true); got != "windows" {
		t.Fatalf("platform 2 = %q, want windows", got)
	}
	if got := deploymentPlatform(-1, true); got != "other" {
		t.Fatalf("unknown platform = %q, want other", got)
	}
	if targetPlatformCodesMatch(intPointer(2), []int{0}) {
		t.Fatal("Windows package incorrectly matched DOS/Windows 9x host enum")
	}
}

func TestDeploymentGroupCountDoesNotReportCappedTotalAsExact(t *testing.T) {
	request := deploymentGroupCountRequest(30, []int{31, 32})
	if !request.CountOnly || request.RowsLimit != kscapi.MaxHostWindow+1 || len(request.Descendants) != 2 {
		t.Fatalf("group count request = %+v", request)
	}

	withinWindow := DeploymentAssignment{Kind: "group", Coverage: "unknown"}
	applyDeploymentGroupCount(&withinWindow, 105)
	if withinWindow.VisibleDeviceCount == nil || *withinWindow.VisibleDeviceCount != 105 || withinWindow.Coverage != "current_account" {
		t.Fatalf("within-window count = %+v", withinWindow)
	}

	overWindow := DeploymentAssignment{Kind: "group", Coverage: "unknown"}
	applyDeploymentGroupCount(&overWindow, kscapi.MaxHostWindow+1)
	if overWindow.VisibleDeviceCount != nil || overWindow.Coverage != "truncated" || overWindow.Issue != "group_count_exceeds_supported_window" {
		t.Fatalf("capped count was reported as exact: %+v", overWindow)
	}
}

func TestDeploymentTargetObservationRejectsGroupDrift(t *testing.T) {
	first := kscapi.HostRow{
		HostName: "host-1", InstanceID: stringPointer("agent-1"), GroupID: intPointer(30), VServerID: intPointer(0),
	}
	second := first
	if !deploymentTargetObservationMatches(first, second) {
		t.Fatal("identical current target observations did not match")
	}
	second.GroupID = intPointer(31)
	if deploymentTargetObservationMatches(first, second) {
		t.Fatal("target moved between observations but remained eligible")
	}
}

func TestDeploymentPackageETagIncludesRawMetadataDrift(t *testing.T) {
	ref := ResourceRef{}
	first := map[string]jsontext.Value{
		"KLPKG_NPI_NAME":            jsontext.Value(`"marker"`),
		"KLPKG_NPI_PRODUCT_NAME":    jsontext.Value(`"Marker Product"`),
		"KLPKG_NPI_PRODUCT_VERSION": jsontext.Value(`"1.0"`),
		"KLPKG_NPI_EXTRA_DATA":      jsontext.Value(`{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1,"BUILD":1}`),
	}
	second := map[string]jsontext.Value{
		"KLPKG_NPI_NAME":            jsontext.Value(`"marker"`),
		"KLPKG_NPI_PRODUCT_NAME":    jsontext.Value(`"Marker Product"`),
		"KLPKG_NPI_PRODUCT_VERSION": jsontext.Value(`"1.0"`),
		"KLPKG_NPI_EXTRA_DATA":      jsontext.Value(`{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1,"BUILD":2}`),
	}
	firstView := parseDeploymentPackage(ref, first)
	secondView := parseDeploymentPackage(ref, second)
	if firstView.Product != secondView.Product || firstView.ProductVersion != secondView.ProductVersion || firstView.PlatformCode == nil || secondView.PlatformCode == nil || *firstView.PlatformCode != *secondView.PlatformCode {
		t.Fatal("fixture must keep the compact package fields equal")
	}
	if firstView.ETag == secondView.ETag {
		t.Fatal("raw KSC package metadata drift did not change the package ETag")
	}
}

func TestManualInstallationVerificationChecksSavedConfiguration(t *testing.T) {
	key, err := NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{key: key, generation: "test-generation"}
	target, err := encodeDeviceRef(key, client.generation, "host-1", "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	packageRef, err := client.EncodeIntResourceRef(RefKindPackage, 7)
	if err != nil {
		t.Fatal(err)
	}
	packageInfo := DeploymentPackage{Ref: packageRef, Platform: "linux", PlatformCode: intPointer(6), ETag: "package-etag"}
	preview := ManualInstallationPreview{Package: packageInfo, Name: "Manual"}
	input := ManualInstallationInput{PackageRef: packageRef, Name: "Manual", TargetRefs: []DeviceRef{target}}
	summary := kscapi.TaskSummary{Name: "Remote Installation", DisplayName: "Manual", ProductName: "Product", Version: "1.0"}
	preview.Package.Product = "Product"
	preview.Package.ProductVersion = "1.0"
	data := map[string]jsontext.Value{
		"TASKSCH_TYPE":           jsontext.Value(`0`),
		"TASK_INFO_PARAMS":       jsontext.Value(`{"DisplayName":"Manual","PRTS_TASK_GROUPID":-1,"PRTS_TASK_TARGET_COMPUTERS_TYPE":1,"klprts-TaskScheduleSubtype":256,"HostList":[{"type":"params","value":{"HostName":"host-1","Preliminary":false}}]}`),
		"TASK_ADDITIONAL_PARAMS": jsontext.Value(`{"KLTSKDPL_PACKAGE_PRODUCT":7,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`),
	}
	event := kscapi.TaskStartEvent{EventType: "PRTS_EVENT_NONE"}
	stats := kscapi.TaskStatistics{AvailableCounters: []string{"Running", "Scheduled", "Paused"}}
	if !manualInstallationMatchesSavedData(-1, summary, data, event, stats, packageInfo, 7, input, preview, []string{"host-1"}) {
		t.Fatal("verified manual task did not match its saved request")
	}
	data["TASK_ADDITIONAL_PARAMS"] = jsontext.Value(`{"KLTSKDPL_PACKAGE_PRODUCT":7,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":1}`)
	if manualInstallationMatchesSavedData(-1, summary, data, event, stats, packageInfo, 7, input, preview, []string{"host-1"}) {
		t.Fatal("saved forced reboot was accepted as an explicit no-reboot task")
	}
	data["TASK_ADDITIONAL_PARAMS"] = jsontext.Value(`{"KLTSKDPL_PACKAGE_PRODUCT":7,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`)
	stats.AvailableCounters = []string{"Scheduled", "Paused"}
	if manualInstallationMatchesSavedData(-1, summary, data, event, stats, packageInfo, 7, input, preview, []string{"host-1"}) {
		t.Fatal("task with unavailable running count was confirmed as not started")
	}
}

func TestManualInstallationRejectsSecondOrMalformedPackage(t *testing.T) {
	key, err := NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{key: key, generation: "test-generation"}
	target, err := encodeDeviceRef(key, client.generation, "host-1", "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	packageRef, err := client.EncodeIntResourceRef(RefKindPackage, 7)
	if err != nil {
		t.Fatal(err)
	}
	packageInfo := DeploymentPackage{Ref: packageRef, Product: "Product", ProductVersion: "1.0", Platform: "linux", PlatformCode: intPointer(6), ETag: "package-etag"}
	preview := ManualInstallationPreview{Package: packageInfo, Name: "Manual"}
	input := ManualInstallationInput{PackageRef: packageRef, Name: "Manual", TargetRefs: []DeviceRef{target}}
	summary := kscapi.TaskSummary{Name: "Remote Installation", DisplayName: "Manual", ProductName: "Product", Version: "1.0"}
	event := kscapi.TaskStartEvent{EventType: "PRTS_EVENT_NONE"}
	stats := kscapi.TaskStatistics{AvailableCounters: []string{"Running", "Scheduled", "Paused"}}

	cases := []struct {
		name             string
		additionalParams string
		wantMatch        bool
	}{
		{
			name:             "absent nagent package",
			additionalParams: `{"KLTSKDPL_PACKAGE_PRODUCT":7,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`,
			wantMatch:        true,
		},
		{
			name:             "nil nagent package",
			additionalParams: `{"KLTSKDPL_PACKAGE_PRODUCT":7,"KLTSKDPL_PACKAGE_NAGENT":null,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`,
			wantMatch:        true,
		},
		{
			name:             "zero nagent package",
			additionalParams: `{"KLTSKDPL_PACKAGE_PRODUCT":7,"KLTSKDPL_PACKAGE_NAGENT":0,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`,
			wantMatch:        true,
		},
		{
			name:             "positive nagent package conflicts",
			additionalParams: `{"KLTSKDPL_PACKAGE_PRODUCT":7,"KLTSKDPL_PACKAGE_NAGENT":20,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`,
			wantMatch:        false,
		},
		{
			name:             "negative nagent package conflicts",
			additionalParams: `{"KLTSKDPL_PACKAGE_PRODUCT":7,"KLTSKDPL_PACKAGE_NAGENT":-1,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`,
			wantMatch:        false,
		},
		{
			name:             "string malformed nagent package conflicts",
			additionalParams: `{"KLTSKDPL_PACKAGE_PRODUCT":7,"KLTSKDPL_PACKAGE_NAGENT":"20","KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`,
			wantMatch:        false,
		},
		{
			name:             "missing product package",
			additionalParams: `{"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`,
			wantMatch:        false,
		},
		{
			name:             "zero product package",
			additionalParams: `{"KLTSKDPL_PACKAGE_PRODUCT":0,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}`,
			wantMatch:        false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := map[string]jsontext.Value{
				"TASKSCH_TYPE":           jsontext.Value(`0`),
				"TASK_INFO_PARAMS":       jsontext.Value(`{"DisplayName":"Manual","PRTS_TASK_GROUPID":-1,"PRTS_TASK_TARGET_COMPUTERS_TYPE":1,"klprts-TaskScheduleSubtype":256,"HostList":[{"type":"params","value":{"HostName":"host-1","Preliminary":false}}]}`),
				"TASK_ADDITIONAL_PARAMS": jsontext.Value(tc.additionalParams),
			}
			got := manualInstallationMatchesSavedData(-1, summary, data, event, stats, packageInfo, 7, input, preview, []string{"host-1"})
			if got != tc.wantMatch {
				t.Fatalf("manualInstallationMatchesSavedData() = %v, want %v", got, tc.wantMatch)
			}
		})
	}
}

func TestDeploymentSingleInstallPackage(t *testing.T) {
	cases := []struct {
		name       string
		additional map[string]any
		wantID     int
		wantIssue  string
	}{
		{
			name:       "absent nagent package",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": 19},
			wantID:     19,
			wantIssue:  "",
		},
		{
			name:       "nil nagent package",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": 19, "KLTSKDPL_PACKAGE_NAGENT": nil},
			wantID:     19,
			wantIssue:  "",
		},
		{
			name:       "wrapped json null nagent package",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": 19, "KLTSKDPL_PACKAGE_NAGENT": map[string]any{"type": "params", "value": jsontext.Value(`null`)}},
			wantID:     19,
			wantIssue:  "",
		},
		{
			name:       "zero nagent package",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": 19, "KLTSKDPL_PACKAGE_NAGENT": 0},
			wantID:     19,
			wantIssue:  "",
		},
		{
			name:       "positive nagent package conflicts",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": 19, "KLTSKDPL_PACKAGE_NAGENT": 20},
			wantID:     0,
			wantIssue:  "multiple_install_packages_unsupported",
		},
		{
			name:       "negative nagent package conflicts",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": 19, "KLTSKDPL_PACKAGE_NAGENT": -1},
			wantID:     0,
			wantIssue:  "multiple_install_packages_unsupported",
		},
		{
			name:       "string malformed nagent package conflicts",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": 19, "KLTSKDPL_PACKAGE_NAGENT": "20"},
			wantID:     0,
			wantIssue:  "multiple_install_packages_unsupported",
		},
		{
			name:       "float malformed nagent package conflicts",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": 19, "KLTSKDPL_PACKAGE_NAGENT": 1.5},
			wantID:     0,
			wantIssue:  "multiple_install_packages_unsupported",
		},
		{
			name:       "extra conflict takes precedence over missing product",
			additional: map[string]any{"KLTSKDPL_PACKAGE_NAGENT": 20},
			wantID:     0,
			wantIssue:  "multiple_install_packages_unsupported",
		},
		{
			name:       "missing product package",
			additional: map[string]any{},
			wantID:     0,
			wantIssue:  "installation_package_unavailable",
		},
		{
			name:       "zero product package",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": 0},
			wantID:     0,
			wantIssue:  "installation_package_unavailable",
		},
		{
			name:       "negative product package",
			additional: map[string]any{"KLTSKDPL_PACKAGE_PRODUCT": -7},
			wantID:     0,
			wantIssue:  "installation_package_unavailable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotID, gotIssue := deploymentSingleInstallPackage(tc.additional)
			if gotID != tc.wantID || gotIssue != tc.wantIssue {
				t.Fatalf("deploymentSingleInstallPackage() = (%d, %q), want (%d, %q)", gotID, gotIssue, tc.wantID, tc.wantIssue)
			}
		})
	}
}

func TestManualInstallationExecutionHistory(t *testing.T) {
	cases := []struct {
		name        string
		stats       kscapi.TaskStatistics
		wantState   string
		wantHistory string
	}{
		{
			name: "all history counters explicitly zero",
			stats: kscapi.TaskStatistics{
				Running: 0, Scheduled: 0, Paused: 0,
				Succeeded: 0, Warning: 0, Failed: 0,
				AvailableCounters: []string{"Running", "Scheduled", "Paused", "Succeeded", "Warning", "Failed"},
			},
			wantState:   "created_not_started",
			wantHistory: "none_observed",
		},
		{
			name: "succeeded positive with all counters present",
			stats: kscapi.TaskStatistics{
				Succeeded: 1, Warning: 0, Failed: 0,
				AvailableCounters: []string{"Running", "Scheduled", "Paused", "Succeeded", "Warning", "Failed"},
			},
			wantState:   "created_with_past_execution",
			wantHistory: "observed",
		},
		{
			name: "failed positive with all counters present",
			stats: kscapi.TaskStatistics{
				Succeeded: 0, Warning: 0, Failed: 2,
				AvailableCounters: []string{"Running", "Scheduled", "Paused", "Succeeded", "Warning", "Failed"},
			},
			wantState:   "created_with_past_execution",
			wantHistory: "observed",
		},
		{
			name: "warning positive with all counters present",
			stats: kscapi.TaskStatistics{
				Succeeded: 0, Warning: 1, Failed: 0,
				AvailableCounters: []string{"Running", "Scheduled", "Paused", "Succeeded", "Warning", "Failed"},
			},
			wantState:   "created_with_past_execution",
			wantHistory: "observed",
		},
		{
			name: "succeeded positive with failed absent",
			stats: kscapi.TaskStatistics{
				Succeeded:         1,
				AvailableCounters: []string{"Running", "Scheduled", "Paused", "Succeeded"},
			},
			wantState:   "created_with_past_execution",
			wantHistory: "observed",
		},
		{
			name: "failed positive with succeeded absent",
			stats: kscapi.TaskStatistics{
				Failed:            1,
				AvailableCounters: []string{"Running", "Scheduled", "Paused", "Failed"},
			},
			wantState:   "created_with_past_execution",
			wantHistory: "observed",
		},
		{
			name: "warning positive with other history counters absent",
			stats: kscapi.TaskStatistics{
				Warning:           1,
				AvailableCounters: []string{"Running", "Scheduled", "Paused", "Warning"},
			},
			wantState:   "created_with_past_execution",
			wantHistory: "observed",
		},
		{
			name: "succeeded zero with failed absent",
			stats: kscapi.TaskStatistics{
				Succeeded:         0,
				AvailableCounters: []string{"Running", "Scheduled", "Paused", "Succeeded"},
			},
			wantState:   "created_history_unknown",
			wantHistory: "unknown",
		},
		{
			name: "all history counters omitted",
			stats: kscapi.TaskStatistics{
				AvailableCounters: []string{"Running", "Scheduled", "Paused"},
			},
			wantState:   "created_history_unknown",
			wantHistory: "unknown",
		},
		{
			name: "positive counter value ignored when counter not in AvailableCounters",
			stats: kscapi.TaskStatistics{
				Succeeded:         1,
				Failed:            1,
				Warning:           1,
				AvailableCounters: []string{"Running", "Scheduled", "Paused"},
			},
			wantState:   "created_history_unknown",
			wantHistory: "unknown",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotState, gotHistory := manualInstallationExecutionHistory(tc.stats)
			if gotState != tc.wantState || gotHistory != tc.wantHistory {
				t.Fatalf("manualInstallationExecutionHistory() = (%q, %q), want (%q, %q)", gotState, gotHistory, tc.wantState, tc.wantHistory)
			}
		})
	}
}

func intPointer(value int) *int { return &value }

func stringPointer(value string) *string { return &value }
