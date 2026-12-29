package kscapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestGroupTasksPinsSessionAndReadsRequestedRange(t *testing.T) {
	var rangeStart, rangeEnd int
	var releaseHandle string
	var iteratorSessions []string
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "records-session"),
		"SrvView.ResetIterator": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			iteratorSessions = append(iteratorSessions, call.Session)
			recordsWorkflowWrite(t, w, `{"wstrIteratorId":"view-iter"}`)
		},
		"SrvView.GetRecordCount": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			iteratorSessions = append(iteratorSessions, call.Session)
			recordsWorkflowWrite(t, w, `{"PxgRetVal":5}`)
		},
		"SrvView.GetRecordRange": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			iteratorSessions = append(iteratorSessions, call.Session)
			var request struct {
				Start int `json:"nStart"`
				End   int `json:"nEnd"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode range request: %v", err)
			}
			rangeStart, rangeEnd = request.Start, request.End
			recordsWorkflowWrite(t, w, `{"pRecords":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"row":2}},{"type":"params","value":{"row":3}},{"type":"params","value":{"row":4}}]}}`)
		},
		"SrvView.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			iteratorSessions = append(iteratorSessions, call.Session)
			var request map[string]string
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode release request: %v", err)
			}
			releaseHandle = request["wstrIteratorId"]
			recordsWorkflowWrite(t, w, `{}`)
		},
	}, nil)
	defer closeTransport(t, c)

	window, err := c.GroupTasks(context.Background(), newBudget(), TaskCriteria{}, 2, 3)
	if err != nil {
		t.Fatalf("GroupTasks: %v", err)
	}
	if window.Total != 5 || len(window.Rows) != 3 || window.CleanupErr != nil {
		t.Fatalf("window = total %d rows %d cleanup %v, want 5, 3, nil", window.Total, len(window.Rows), window.CleanupErr)
	}
	if rangeStart != 2 || rangeEnd != 4 {
		t.Errorf("range = [%d,%d], want [2,4]", rangeStart, rangeEnd)
	}
	if releaseHandle != "view-iter" {
		t.Errorf("released handle = %q, want view-iter", releaseHandle)
	}
	for i, session := range iteratorSessions {
		if session != "records-session" {
			t.Errorf("iterator call %d used session %q, want pinned session", i, session)
		}
	}
	if got := countMethod(peer, "/SrvView.ReleaseIterator"); got != 1 {
		t.Errorf("ReleaseIterator calls = %d, want 1", got)
	}
}

func TestGroupTasksReleasesIteratorAfterMalformedRange(t *testing.T) {
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "records-session"),
		"SrvView.ResetIterator": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"wstrIteratorId":"bad-range-iter"}`)
		},
		"SrvView.GetRecordCount": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"PxgRetVal":2}`)
		},
		"SrvView.GetRecordRange": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			// The requested window has two rows; a partial page must fail closed.
			recordsWorkflowWrite(t, w, `{"pRecords":{"KLCSP_ITERATOR_ARRAY":[{"row":0}]}}`)
		},
		"SrvView.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{}`)
		},
	}, nil)
	defer closeTransport(t, c)

	window, err := c.GroupTasks(context.Background(), newBudget(), TaskCriteria{}, 0, 2)
	if !errors.Is(err, ErrMalformedResponse) {
		t.Fatalf("GroupTasks error = %v, want malformed response", err)
	}
	if window.CleanupErr != nil {
		t.Errorf("cleanup error = %v, want nil", window.CleanupErr)
	}
	if got := countMethod(peer, "/SrvView.ReleaseIterator"); got != 1 {
		t.Errorf("ReleaseIterator calls = %d after range error, want 1", got)
	}
}

func TestGroupTasksDoesNotReplayExpiredIteratorCount(t *testing.T) {
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "records-session"),
		"SrvView.ResetIterator": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"wstrIteratorId":"expires-iter"}`)
		},
		"SrvView.GetRecordCount": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			w.Header().Set("WWW-Authenticate", `KSCBasic realm="KSC"`)
			w.WriteHeader(http.StatusUnauthorized)
			recordsWorkflowWrite(t, w, `{"PxgError":{"module":"KLSTD","code":1184,"subcode":0}}`)
		},
		"SrvView.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			if call.Session != "records-session" {
				t.Errorf("release session = %q, want original iterator session", call.Session)
			}
			recordsWorkflowWrite(t, w, `{}`)
		},
	}, nil)
	defer closeTransport(t, c)

	_, err := c.GroupTasks(context.Background(), newBudget(), TaskCriteria{}, 0, 1)
	if authKind(err) != AuthSessionExpired {
		t.Fatalf("GroupTasks error = %v, want session expired", err)
	}
	if got := countStartSessions(peer); got != 1 {
		t.Errorf("StartSession calls = %d, want 1; expired iterator request must not replay", got)
	}
	if got := countMethod(peer, "/SrvView.GetRecordCount"); got != 1 {
		t.Errorf("GetRecordCount calls = %d, want 1", got)
	}
	if got := countMethod(peer, "/SrvView.ReleaseIterator"); got != 1 {
		t.Errorf("ReleaseIterator calls = %d, want 1 after expiry", got)
	}
}

func TestLicenseObservationsUsesBoundedForwardPages(t *testing.T) {
	var nextIndex int
	var pageSizes []int
	var released string
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "license-session"),
		"LicenseKeys.EnumKeys": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			if call.Session != "license-session" {
				t.Errorf("EnumKeys session = %q", call.Session)
			}
			var request struct {
				Fields []string `json:"pFields"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode EnumKeys request: %v", err)
			}
			recordsWorkflowWrite(t, w, `{"wstrIterator":"license-iter","lKeyCount":160}`)
		},
		"GroupSyncIterator.GetNextItems": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			if call.Session != "license-session" {
				t.Errorf("next page session = %q", call.Session)
			}
			var request struct {
				Iterator string `json:"szwIterator"`
				Count    int    `json:"nCount"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode GetNextItems request: %v", err)
			}
			if request.Iterator != "license-iter" {
				t.Errorf("iterator = %q, want license-iter", request.Iterator)
			}
			pageSizes = append(pageSizes, request.Count)
			pageCount := min(request.Count, 160-nextIndex)
			var rows strings.Builder
			rows.WriteByte('[')
			for i := 0; i < pageCount; i++ {
				if i > 0 {
					rows.WriteByte(',')
				}
				fmt.Fprintf(&rows, `{"type":"params","value":{"KLLIC_PROD_NAME":"product-%03d"}}`, nextIndex+i)
			}
			rows.WriteByte(']')
			eof := nextIndex+pageCount >= 160
			nextIndex += pageCount
			recordsWorkflowWrite(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"bEOF":%t,"pData":{"KLCSP_ITERATOR_ARRAY":%s}}`, pageCount, eof, rows.String()))
		},
		"GroupSyncIterator.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			if call.Session != "license-session" {
				t.Errorf("release session = %q", call.Session)
			}
			var request map[string]string
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode release request: %v", err)
			}
			released = request["szwIterator"]
			recordsWorkflowWrite(t, w, `{}`)
		},
	}, nil)
	defer closeTransport(t, c)

	window, err := c.LicenseObservations(context.Background(), newBudget(), 48, 100)
	if err != nil {
		t.Fatalf("LicenseObservations: %v", err)
	}
	if window.Total != 160 || len(window.Rows) != 100 || window.CleanupErr != nil {
		t.Fatalf("window = total %d rows %d cleanup %v, want 160, 100, nil", window.Total, len(window.Rows), window.CleanupErr)
	}
	if len(pageSizes) != 3 || pageSizes[0] != 50 || pageSizes[1] != 50 || pageSizes[2] != 48 {
		t.Errorf("forward page sizes = %v, want [50 50 48]", pageSizes)
	}
	for i, row := range window.Rows {
		want := fmt.Sprintf("product-%03d", i+48)
		var got string
		if err := json.Unmarshal(row["KLLIC_PROD_NAME"], &got); err != nil {
			t.Errorf("row %d product decode: %v", i, err)
			continue
		}
		if got != want {
			t.Errorf("row %d product = %q, want %q", i, got, want)
		}
	}
	if released != "license-iter" {
		t.Errorf("released iterator = %q, want license-iter", released)
	}
	if got := countMethod(peer, "/GroupSyncIterator.GetNextItems"); got != 3 {
		t.Errorf("GetNextItems calls = %d, want 3", got)
	}
	for _, tc := range []struct {
		name   string
		offset int
		limit  int
	}{
		{name: "limit above bound", offset: 0, limit: 101},
		{name: "offset above bound", offset: math.MaxInt32 + 1, limit: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := len(peer.Calls())
			if _, err := c.LicenseObservations(context.Background(), newBudget(), tc.offset, tc.limit); !errors.Is(err, ErrMalformedResponse) {
				t.Fatalf("LicenseObservations error = %v, want malformed request", err)
			}
			if after := len(peer.Calls()); after != before {
				t.Errorf("invalid window made %d RPCs", after-before)
			}
		})
	}
}

func TestLicenseObservationsReleasesAfterPartialOpenAndBudgetFailure(t *testing.T) {
	t.Run("partial open envelope", func(t *testing.T) {
		c, peer := routesClient(t, map[string]ktest.HandlerFunc{
			"Session.StartSession": sessionStartHandler(t, "license-session"),
			"LicenseKeys.EnumKeys": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
				recordsWorkflowWrite(t, w, `{"wstrIterator":"partial-iter"}`)
			},
			"GroupSyncIterator.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
				var request map[string]string
				if err := json.Unmarshal(call.Body, &request); err != nil {
					t.Errorf("decode release request: %v", err)
				}
				if request["szwIterator"] != "partial-iter" {
					t.Errorf("released iterator = %q", request["szwIterator"])
				}
				recordsWorkflowWrite(t, w, `{}`)
			},
		}, nil)
		defer closeTransport(t, c)

		window, err := c.LicenseObservations(context.Background(), newBudget(), 0, 5)
		if !errors.Is(err, ErrMalformedResponse) {
			t.Fatalf("LicenseObservations error = %v, want malformed response", err)
		}
		if window.CleanupErr != nil || countMethod(peer, "/GroupSyncIterator.ReleaseIterator") != 1 {
			t.Errorf("cleanup error=%v release calls=%d, want nil and 1", window.CleanupErr, countMethod(peer, "/GroupSyncIterator.ReleaseIterator"))
		}
	})

	t.Run("budget preserves release reserve", func(t *testing.T) {
		c, peer := routesClient(t, map[string]ktest.HandlerFunc{
			"Session.StartSession": sessionStartHandler(t, "license-session"),
			"LicenseKeys.EnumKeys": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
				recordsWorkflowWrite(t, w, `{"wstrIterator":"budget-iter","lKeyCount":10}`)
			},
			"GroupSyncIterator.GetNextItems": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
				t.Error("page request should be rejected before reaching the peer")
				recordsWorkflowWrite(t, w, `{"PxgRetVal":1,"bEOF":true,"pData":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"KLLIC_PROD_NAME":"x"}}]}}`)
			},
			"GroupSyncIterator.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
				if call.Session != "license-session" {
					t.Errorf("release session = %q", call.Session)
				}
				recordsWorkflowWrite(t, w, `{}`)
			},
		}, nil)
		defer closeTransport(t, c)

		budget := &Budget{MaxRPCs: 4, MaxBytes: 1 << 20, ReserveRPCs: 2, ReserveBytes: 1 << 16}
		window, err := c.LicenseObservations(context.Background(), budget, 0, 1)
		if !errors.Is(err, ErrBudgetExceeded) {
			t.Fatalf("LicenseObservations error = %v, want budget exceeded", err)
		}
		if window.CleanupErr != nil || countMethod(peer, "/GroupSyncIterator.ReleaseIterator") != 1 {
			t.Errorf("cleanup error=%v release calls=%d, want nil and 1", window.CleanupErr, countMethod(peer, "/GroupSyncIterator.ReleaseIterator"))
		}
	})
}

func TestLicenseObservationsRejectsMalformedForwardPageAndReleases(t *testing.T) {
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "license-session"),
		"LicenseKeys.EnumKeys": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"wstrIterator":"broken-page-iter","lKeyCount":2}`)
		},
		"GroupSyncIterator.GetNextItems": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			// A count without pData is a partial native response, not an empty page.
			recordsWorkflowWrite(t, w, `{"PxgRetVal":1,"bEOF":false}`)
		},
		"GroupSyncIterator.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{}`)
		},
	}, nil)
	defer closeTransport(t, c)

	window, err := c.LicenseObservations(context.Background(), newBudget(), 0, 1)
	if !errors.Is(err, ErrMalformedResponse) {
		t.Fatalf("LicenseObservations error = %v, want malformed response", err)
	}
	if window.CleanupErr != nil || countMethod(peer, "/GroupSyncIterator.ReleaseIterator") != 1 {
		t.Errorf("cleanup error=%v release calls=%d, want nil and 1", window.CleanupErr, countMethod(peer, "/GroupSyncIterator.ReleaseIterator"))
	}
}

func TestDecodeRecordArrayRejectsNonconformingRows(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		n    int
	}{
		{name: "not an array", raw: `{"row":1}`, n: 1},
		{name: "wrong count", raw: `[{"row":1}]`, n: 2},
		{name: "scalar row", raw: `[1]`, n: 1},
		{name: "empty row", raw: `[{}]`, n: 1},
		{name: "wrapped scalar", raw: `[{"type":"params","value":1}]`, n: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeRecordArray([]byte(tc.raw), tc.n); !errors.Is(err, ErrMalformedResponse) {
				t.Fatalf("decodeRecordArray error = %v, want malformed response", err)
			}
		})
	}
}

func recordsWorkflowWrite(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("write workflow response: %v", err)
	}
}
