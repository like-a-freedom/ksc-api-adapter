package kscapi

import (
	"errors"
	"net/http"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestTargetRecordsFailClosed(t *testing.T) {
	for _, name := range []string{"foreign", "duplicate", "other-server", "unknown-group", "empty-chunk", "over-count", "cleanup", "missing"} {
		t.Run(name, func(t *testing.T) {
			n := 2
			if name == "over-count" {
				n = 3
			}
			if name == "missing" {
				n = 1
			}
			c, peer := routesClient(t, map[string]ktest.HandlerFunc{
				"Session.StartSession": sessionStartHandler(t, "sess-1"),
				"HostGroup.FindHosts":  func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) { writeFindHostsResult(t, w, n, "targets") },
				"ChunkAccessor.GetItemsChunk": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
					rows := []map[string]any{{AttrHostName: "one", AttrGroupID: 12, AttrVServerID: 0}, {AttrHostName: "two", AttrGroupID: 11, AttrVServerID: 0}}
					switch name {
					case "foreign":
						rows[1][AttrHostName] = "other"
					case "duplicate":
						rows[1][AttrHostName] = "one"
					case "other-server":
						rows[1][AttrVServerID] = 3
					case "unknown-group":
						delete(rows[1], AttrGroupID)
					case "missing":
						rows = rows[:1]
					case "empty-chunk":
						rows = nil
					case "over-count":
						rows = append(rows, rows[0])
					}
					ktest.WriteChunk(t, w, rows)
				},
				"ChunkAccessor.Release": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
					if name == "cleanup" {
						w.WriteHeader(503)
						return
					}
					if _, e := w.Write([]byte("{}")); e != nil {
						t.Error(e)
					}
				},
			}, time.Now)
			defer closeTransport(t, c)
			for _, hosts := range [][]string{nil, {"one", "one"}, {"*"}, {"a?"}, {"[a]"}, {" "}, make([]string, 101)} {
				if _, err := c.TargetRecords(t.Context(), newBudget(), trace(), hosts, nil); !errors.Is(err, ErrInvalidTransportCfg) {
					t.Fatalf("invalid hosts %v", err)
				}
			}
			rows, err := c.TargetRecords(t.Context(), newBudget(), trace(), []string{"one", "two"}, nil)
			if name == "missing" {
				if err != nil || len(rows) != 1 || rows["one"].HostName != "one" {
					t.Errorf("valid subset: %v", err)
				}
			} else if err == nil || rows != nil {
				t.Error("trusted unverifiable device rows")
			}
			if countMethod(peer, "/HostGroup.FindHosts") != 1 || countMethod(peer, "/ChunkAccessor.Release") != 1 {
				t.Error("unexpected request count")
			}
		})
	}
}
