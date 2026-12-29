package kscapi

import (
	stdjson "encoding/json"
	json "encoding/json/v2"
	"reflect"
	"testing"
)

func decodeTaskStatisticsTest(t *testing.T, payload string) (TaskStatistics, error) {
	t.Helper()
	env, err := DecodeEnvelope([]byte(payload))
	if err != nil {
		return TaskStatistics{}, err
	}
	return DecodeTaskStatisticsEnvelope(env)
}

func TestTaskStatisticsCounterAvailability(t *testing.T) {
	t.Run("absent and null differ from a genuine zero", func(t *testing.T) {
		got, err := decodeTaskStatisticsTest(t, `{"PxgRetVal":{"2":null,"4":0,"16":0,"KLTSK_NEED_RBT_CNT":null,"GNRL_COMPLETED_PERCENT":0}}`)
		if err != nil {
			t.Fatalf("DecodeTaskStatisticsEnvelope: %v", err)
		}
		if got.Running != 0 || got.Succeeded != 0 || got.Failed != 0 || got.NeedReboot != 0 || got.CompletedPercent != 0 {
			t.Fatalf("unexpected legacy counter values: %+v", got)
		}
		if got.HasCounter("Running") || got.HasCounter("NotDistributed") || got.HasCounter("NeedReboot") {
			t.Fatalf("absent or null counters reported available: %+v", got.AvailableCounters)
		}
		for _, name := range []string{"Succeeded", "Failed", "CompletedPercent"} {
			if !got.HasCounter(name) {
				t.Errorf("HasCounter(%q) = false for an explicit zero", name)
			}
		}
		if got.HasCounter("4") || got.HasCounter("Unknown") {
			t.Fatalf("HasCounter accepted a non-canonical name")
		}
		want := []string{"Succeeded", "Failed", "CompletedPercent"}
		if !reflect.DeepEqual(got.AvailableCounters, want) {
			t.Fatalf("AvailableCounters = %#v, want %#v", got.AvailableCounters, want)
		}

		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		var wire map[string]stdjson.RawMessage
		if err := stdjson.Unmarshal(encoded, &wire); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		for _, name := range []string{"Succeeded", "Failed", "CompletedPercent"} {
			raw, ok := wire[name]
			if !ok {
				t.Errorf("legacy counter field %q missing from JSON", name)
				continue
			}
			var value int64
			if err := stdjson.Unmarshal(raw, &value); err != nil || value != 0 {
				t.Errorf("legacy counter field %q = %s, err=%v", name, raw, err)
			}
		}
		var available []string
		if raw, ok := wire["available_counters"]; !ok {
			t.Fatal("available_counters missing from JSON")
		} else if err := stdjson.Unmarshal(raw, &available); err != nil {
			t.Fatalf("available_counters is not a string array: %v", err)
		}
		if !reflect.DeepEqual(available, want) {
			t.Fatalf("JSON available_counters = %#v, want %#v", available, want)
		}
	})

	t.Run("empty availability is a JSON array", func(t *testing.T) {
		got, err := decodeTaskStatisticsTest(t, `{"PxgRetVal":{}}`)
		if err != nil {
			t.Fatalf("DecodeTaskStatisticsEnvelope: %v", err)
		}
		if got.AvailableCounters == nil || len(got.AvailableCounters) != 0 {
			t.Fatalf("AvailableCounters = %#v, want a non-nil empty slice", got.AvailableCounters)
		}
		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		if string(encoded) == "" || !containsJSONField(encoded, "available_counters") {
			t.Fatalf("available_counters missing from JSON: %s", encoded)
		}
	})
}

func TestTaskStatisticsRejectsInvalidCounts(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "negative state count", body: `{"PxgRetVal":{"16":-1}}`},
		{name: "fractional state count", body: `{"PxgRetVal":{"2":1.5}}`},
		{name: "string state count", body: `{"PxgRetVal":{"4":"0"}}`},
		{name: "negative reboot count", body: `{"PxgRetVal":{"KLTSK_NEED_RBT_CNT":-1}}`},
		{name: "completion above one hundred", body: `{"PxgRetVal":{"GNRL_COMPLETED_PERCENT":101}}`},
		{name: "negative error reason class count", body: `{"PxgRetVal":{"KLTSK_ERR_REASONS_CNT":{"type":"params","value":{"5":-1}}}}`},
		{name: "malformed error reason params", body: `{"PxgRetVal":{"KLTSK_ERR_REASONS_CNT":{"type":"params","value":[]}}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeTaskStatisticsTest(t, tc.body); err == nil {
				t.Fatal("DecodeTaskStatisticsEnvelope succeeded for invalid counts")
			}
		})
	}
}

func TestTaskStatisticsErrorReasonParamsKeepClassCounts(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "plain object", body: `{"PxgRetVal":{"KLTSK_ERR_REASONS_CNT":{"5":2,"10":1}}}`},
		{name: "params wrapper", body: `{"PxgRetVal":{"KLTSK_ERR_REASONS_CNT":{"type":"params","value":{"5":2,"10":1}}}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeTaskStatisticsTest(t, tc.body)
			if err != nil {
				t.Fatalf("DecodeTaskStatisticsEnvelope: %v", err)
			}
			want := map[string]int64{"5": 2, "10": 1}
			if !reflect.DeepEqual(got.ErrorReasons, want) {
				t.Fatalf("ErrorReasons = %#v, want class counts %#v", got.ErrorReasons, want)
			}
			if got.HasCounter("Failed") || len(got.AvailableCounters) != 0 {
				t.Fatalf("error class counts were conflated with aggregate counters: %+v", got)
			}
		})
	}
}

func TestTaskSummaryAcceptsObjectAndParamsEnvelopes(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "object", body: `{"PxgRetVal":{"TASK_UNIQUE_ID":"100","TASK_NAME":"DoUpdate"}}`},
		{name: "params wrapper", body: `{"PxgRetVal":{"type":"params","value":{"TASK_UNIQUE_ID":"100","TASK_NAME":"DoUpdate"}}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env, err := DecodeEnvelope([]byte(tc.body))
			if err != nil {
				t.Fatalf("DecodeEnvelope: %v", err)
			}
			got, err := DecodeTaskSummaryEnvelope(env)
			if err != nil {
				t.Fatalf("DecodeTaskSummaryEnvelope: %v", err)
			}
			if got.ID != "100" || got.Name != "DoUpdate" {
				t.Fatalf("unexpected summary: %+v", got)
			}
		})
	}
}

func containsJSONField(raw []byte, name string) bool {
	var fields map[string]stdjson.RawMessage
	if err := stdjson.Unmarshal(raw, &fields); err != nil {
		return false
	}
	_, ok := fields[name]
	return ok
}
