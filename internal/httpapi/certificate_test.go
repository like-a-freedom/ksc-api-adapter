package httpapi

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestCertificateFunctionQuery(t *testing.T) {
	client, peer := newHTTPTestClient(t, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/CertPoolCtrl.GetCertificateInfo", "/api/v1.0/CertPoolCtrl2.GetCertificateInfoDetails":
			var param struct {
				Function int  `json:"nFunction"`
				Server   *int `json:"nVServerId"`
			}
			if err := json.Unmarshal(call.Body, &param); err != nil || param.Function != 2 || (param.Server != nil && *param.Server != -1) {
				t.Error("certificate request dropped or changed the numeric parameters")
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":{}}`)
			return true
		}
		return false
	})
	defer closeHTTPTestClient(t, client)
	h := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2)
	for _, path := range []string{"/v1/server/cert-pool/get_certificate_info", "/v1/server/cert-pool/details/get_certificate_info_details"} {
		t.Run(path, func(t *testing.T) {
			for _, test := range []struct {
				name, query, body string
				valid             bool
			}{
				{"current", "?nFunction=2", "", true},
				{"explicit", "?nVServerId=-1&nFunction=2", "", true},
				{"legacy JSON", "", "{\"nFunction\":2}", true},
				{"empty", "", "", false}, {"zero", "?nFunction=0", "", false},
				{"range", "?nFunction=6", "", false}, {"text", "?nFunction=other", "", false},
				{"repeated", "?nFunction=1&nFunction=2", "", false}, {"unknown", "?nFunction=2&extra=q", "", false},
				{"invalid server", "?nFunction=2&nVServerId=-2", "", false},
				{"too large", "?nFunction=2&nVServerId=2147483648", "", false},
				{"bad JSON type", "", "{\"nFunction\":\"2\"}", false},
				{"mixed", "?nFunction=2", "{\"nFunction\":2}", false},
			} {
				t.Run(test.name, func(t *testing.T) {
					before := len(peer.Calls())
					w := workflowRequest(h, http.MethodGet, path+test.query, test.body)
					if test.valid {
						if w.Code != 200 {
							t.Fatalf("certificate read HTTP %d", w.Code)
						}
						return
					}
					if len(peer.Calls()) != before {
						t.Error("invalid certificate query dispatched to KSC")
					}
					want := http.StatusUnprocessableEntity
					if test.name == "bad JSON type" {
						want = http.StatusBadRequest
					}
					assertProblem(t, w, want)
				})
			}
		})
	}
}

func TestCertificateMetadata(t *testing.T) {
	var public []byte
	client, peer := newHTTPTestClient(t, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		if call.Method != "/api/v1.0/CertPoolCtrl.GetCertificateInfo" {
			return false
		}
		values := map[string]any{"unrelated": "do-not-return"}
		switch {
		case bytes.Contains(call.Body, []byte(`"nFunction":4`)):
			values["CPublic"] = map[string]any{"type": "binary", "value": public}
		case bytes.Contains(call.Body, []byte(`"nFunction":5`)):
			values["CPublic"] = map[string]any{"type": "binary", "value": []byte("bad-certificate")}
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"PxgRetVal": values}); err != nil {
			t.Error(err)
		}
		return true
	})
	defer closeHTTPTestClient(t, client)
	public = peer.CertificatePEM()
	block, _ := pem.Decode(public)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	h := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2)
	const path = "/v1/server/cert-pool/metadata?nFunction="
	for _, test := range []struct {
		fn, state string
		code      int
	}{{"4", "observed", 200}, {"1", "unknown", 200}, {"5", "", 502}} {
		t.Run(test.fn, func(t *testing.T) {
			w := perform(h, http.MethodGet, path+test.fn, bearerCanary)
			if w.Code != test.code {
				t.Fatalf("status %d, want %d", w.Code, test.code)
			}
			for _, bad := range []string{"CPublic", "do-not-return", "bad-certificate", "BEGIN CERTIFICATE", "PRIVATE KEY"} {
				if strings.Contains(w.Body.String(), bad) {
					t.Error("included native content")
				}
			}
			if test.code != 200 {
				return
			}
			var meta struct {
				State   string     `json:"state"`
				Issuer  string     `json:"issuer"`
				Expires *time.Time `json:"not_after"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &meta); err != nil {
				t.Fatal(err)
			}
			if meta.State != test.state {
				t.Error("wrong presence state")
			}
			if meta.State == "observed" && (meta.Expires == nil || !meta.Expires.Equal(cert.NotAfter) || meta.Issuer != cert.Issuer.String()) {
				t.Error("incorrect expiry or issuer")
			}
			if meta.State == "unknown" && meta.Expires != nil {
				t.Error("manufactured expiry date")
			}
		})
	}
}
