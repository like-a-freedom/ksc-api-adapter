package kscapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestGetPackageInfoFromArchiveRequestAndResponse(t *testing.T) {
	var request map[string]any
	c, _ := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-package-archive-info"),
		"PackagesApi.GetPackageInfoFromArchive": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode request: %v", err)
				writeRPCJSON(w, map[string]any{"PxgError": map[string]any{"module": "KLSTD", "code": 1187}})
				return
			}
			writeRPCJSON(w, map[string]any{"PxgRetVal": map[string]any{
				"type": "params",
				"value": map[string]any{
					"KLPKG_FILES":          []string{"install.sh", "marker-1.0.deb"},
					"KLPKG_KPD":            "",
					"KLPKG_EULA":           "",
					"KLPKG_PRIVACY_POLICY": false,
				},
			}})
		},
	}, time.Now)
	defer func() { _ = c.Close(context.Background()) }()

	got, err := c.GetPackageInfoFromArchive(context.Background(), newBudget(), "uploaded-archive-id")
	if err != nil {
		t.Fatalf("GetPackageInfoFromArchive() error = %v", err)
	}

	if request["wstrFileId"] != "uploaded-archive-id" {
		t.Errorf("wstrFileId = %v, want uploaded-archive-id", request["wstrFileId"])
	}
	options, ok := request["pOptions"].(map[string]any)
	if !ok {
		t.Fatalf("pOptions = %T (%v), want serialized params map", request["pOptions"], request["pOptions"])
	}
	if len(options) != 0 {
		t.Errorf("pOptions = %#v, want an empty params map", options)
	}

	wantResponse := map[string]string{
		"KLPKG_FILES":          `["install.sh","marker-1.0.deb"]`,
		"KLPKG_KPD":            `""`,
		"KLPKG_EULA":           `""`,
		"KLPKG_PRIVACY_POLICY": `false`,
	}
	for key, want := range wantResponse {
		if got[key].String() != want {
			t.Errorf("response %s = %s, want %s", key, got[key], want)
		}
	}
}
