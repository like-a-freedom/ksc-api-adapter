package kscapi

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"net/http"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestDecodeLicenseObservationSubscriptionDates(t *testing.T) {
	limitedEnd := jsontext.Value(`{"type":"datetime","value":"2027-01-03T11:00:00Z"}`)
	for _, tc := range []struct {
		name         string
		subscription jsontext.Value
		endType      jsontext.Value
		state        jsontext.Value
		wantEnd      bool
		wantSubSet   bool
		wantSubValue bool
	}{
		{name: "non-subscription ignores native defaults", subscription: jsontext.Value(`false`), endType: jsontext.Value(`0`), state: jsontext.Value(`0`), wantSubSet: true},
		{name: "unknown subscription type suppresses metadata", endType: jsontext.Value(`2`), state: jsontext.Value(`0`)},
		{name: "limited active subscription keeps expiry", subscription: jsontext.Value(`true`), endType: jsontext.Value(`2`), state: jsontext.Value(`0`), wantEnd: true, wantSubSet: true, wantSubValue: true},
		{name: "undefined subscription has no expiry", subscription: jsontext.Value(`true`), endType: jsontext.Value(`0`), state: jsontext.Value(`0`), wantSubSet: true, wantSubValue: true},
		{name: "unlimited subscription has no expiry", subscription: jsontext.Value(`true`), endType: jsontext.Value(`1`), state: jsontext.Value(`0`), wantSubSet: true, wantSubValue: true},
		{name: "paused end type has no expiry", subscription: jsontext.Value(`true`), endType: jsontext.Value(`3`), state: jsontext.Value(`1`), wantSubSet: true, wantSubValue: true},
		{name: "paused state has no expiry", subscription: jsontext.Value(`true`), endType: jsontext.Value(`2`), state: jsontext.Value(`1`), wantSubSet: true, wantSubValue: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := map[string]jsontext.Value{
				"KLLIC_PROD_NAME":               jsontext.Value(`"Product"`),
				"KLLIC_SUBSCRINFO_ENDDATE":      limitedEnd,
				"KLLIC_LICTYPE_IS_SUBSCRIPTION": tc.subscription,
				"KLLIC_SUBSCRINFO_ENDDATETYPE":  tc.endType,
				"KLLIC_SUBSCRINFO_STATE":        tc.state,
			}
			observation, err := DecodeLicenseObservation(row)
			if err != nil {
				t.Fatalf("DecodeLicenseObservation: %v", err)
			}
			if (observation.Subscription != nil) != tc.wantSubSet {
				t.Fatalf("subscription is present = %t, want %t", observation.Subscription != nil, tc.wantSubSet)
			}
			if tc.wantSubSet && *observation.Subscription != tc.wantSubValue {
				t.Fatalf("subscription = %t, want %t", *observation.Subscription, tc.wantSubValue)
			}
			if (observation.SubscriptionEnd != nil) != tc.wantEnd {
				t.Fatalf("subscription end present = %t, want %t", observation.SubscriptionEnd != nil, tc.wantEnd)
			}
			if tc.wantEnd && !observation.SubscriptionEnd.Equal(time.Date(2027, 1, 3, 11, 0, 0, 0, time.UTC)) {
				t.Fatalf("subscription end = %v", observation.SubscriptionEnd)
			}
			if (!tc.wantSubSet || !tc.wantSubValue) && (observation.SubscriptionEndType != nil || observation.SubscriptionState != nil) {
				t.Fatal("non-subscription returned subscription metadata")
			}
		})
	}
}

func TestDecodeLicenseObservationSerialRequiresValue(t *testing.T) {
	valid := map[string]jsontext.Value{"KLLIC_SERIAL": jsontext.Value(`"synthetic-control-value"`)}
	if serial, err := licenseObservationSerial(valid); err != nil || serial != "synthetic-control-value" {
		t.Fatal("valid KSC lookup value was not decoded")
	}
	for _, raw := range []string{`{}`, `{"KLLIC_SERIAL":""}`, `{"KLLIC_SERIAL":null}`} {
		var row map[string]jsontext.Value
		if err := json.Unmarshal([]byte(raw), &row); err != nil {
			t.Fatalf("decode row fixture: %v", err)
		}
		if _, err := licenseObservationSerial(row); err == nil {
			t.Fatalf("licenseObservationSerial(%s) succeeded", raw)
		}
	}
}

func TestDecodeLicenseHostObservationAcceptsNumericGroupAndOptionalDetails(t *testing.T) {
	var row map[string]jsontext.Value
	if err := json.Unmarshal([]byte(`{"KLLICSRV_HOSTNAME":"host-fixture","KLLICSRV_HOST_GRPID":7,"KLLICSRV_HOST_CURRENT":true}`), &row); err != nil {
		t.Fatalf("decode host row fixture: %v", err)
	}
	got, err := DecodeLicenseHostObservation(row)
	if err != nil {
		t.Fatalf("DecodeLicenseHostObservation: %v", err)
	}
	if got.HostName != "host-fixture" || got.GroupID == nil || *got.GroupID != 7 || got.Current == nil || !*got.Current {
		t.Fatal("numeric group ID or required host fields were not preserved")
	}
	if got.DisplayName != "" || got.Expiration != nil || got.InstalledAt != nil || got.PendingSubscription != nil {
		t.Fatal("missing optional host details were not omitted")
	}
}

func TestLicenseObservationsWithSelectorsScrubsLookupField(t *testing.T) {
	const serial = "synthetic-control-value"
	var serialRequested bool
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "license-selector-session"),
		"LicenseKeys.EnumKeys": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			var request struct {
				Fields []string `json:"pFields"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode EnumKeys request: %v", err)
			}
			serialRequested = false
			for _, field := range request.Fields {
				if field == "KLLIC_SERIAL" {
					serialRequested = true
				}
			}
			recordsWorkflowWrite(t, w, `{"wstrIterator":"license-iter","lKeyCount":1}`)
		},
		"GroupSyncIterator.GetNextItems": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"PxgRetVal":1,"bEOF":true,"pData":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"KLLIC_PROD_NAME":"Product","KLLIC_SERIAL":"synthetic-control-value"}}]}}`)
		},
		"GroupSyncIterator.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{}`)
		},
	}, nil)
	defer closeTransport(t, c)

	window, selectors, err := c.LicenseObservationsWithSelectors(context.Background(), newBudget(), 0, 1, func(_ int, lookup string) (string, error) {
		if lookup != serial {
			t.Error("selector callback did not receive the synthetic lookup value")
		}
		return "opaque-test-selector", nil
	})
	if err != nil || len(window.Rows) != 1 || len(selectors) != 1 || selectors[0] != "opaque-test-selector" {
		t.Fatalf("selector observation window was incomplete: rows=%d selectors=%d err=%v", len(window.Rows), len(selectors), err)
	}
	if !serialRequested {
		t.Fatal("KSC lookup field was not requested")
	}
	if _, present := window.Rows[0]["KLLIC_SERIAL"]; present {
		t.Fatal("raw lookup field remained in the returned Go record")
	}
	if got := countMethod(peer, "/GroupSyncIterator.ReleaseIterator"); got != 1 {
		t.Fatalf("ReleaseIterator calls = %d, want one", got)
	}
}
