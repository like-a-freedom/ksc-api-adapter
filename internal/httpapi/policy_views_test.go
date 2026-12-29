package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestPolicyReadViewsExcludeRawAttributesAndExposeInheritance(t *testing.T) {
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "policy-view")
		case "/api/v1.0/Session.EndSession":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v1.0/HostGroup.GroupIdGroups":
			_, _ = w.Write([]byte(`{"PxgRetVal":1}`))
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			_, _ = w.Write([]byte(`{"PxgRetVal":2}`))
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			kscapitest.WriteGroupInfo(t, w, call, "Managed devices")
		case "/api/v1.0/Policy.GetEffectivePoliciesForGroup":
			_, _ = w.Write([]byte(`{"PxgRetVal":[{"KLPOL_ID":7,"KLPOL_DN":"Network Agent","KLPOL_PRODUCT":"1103","KLPOL_VERSION":"1.0.0.0","KLPOL_GROUP_ID":1,"KLPOL_GROUP_NAME":"Managed devices","KLPOL_INHERITED":true,"KLPOL_ACTIVE":true,"KLPOL_PROFILES_NUM":2,"SECRET":"must-not-escape"}]}`))
		case "/api/v1.0/PolicyProfiles.EnumProfiles":
			_, _ = w.Write([]byte(`{"PxgRetVal":{"type":"params","value":{"Site policy":{"type":"params","value":{"KLSSPOL_PRF_ENABLED":true,"KLSSPOL_PRF_PROTECTED":false,"EXPRESSION":"unexposed native expression"}}}}}`))
		default:
			t.Errorf("unexpected KSC call %s", call.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	key, err := adapter.NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "policy-view-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(), Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("reader", "secret"), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close(context.Background()) }()
	h, err := NewHandler(HandlerConfig{Client: client, BearerToken: "policy-view-token", MaxInFlight: 2, MaxQueue: 2})
	if err != nil {
		t.Fatal(err)
	}
	call := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer policy-view-token")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	roots := call("/v1/groups/roots")
	if roots.Code != http.StatusOK {
		t.Fatalf("list roots = %d: %s", roots.Code, roots.Body.String())
	}
	var rootPage struct {
		Items []struct {
			Ref string `json:"ref"`
		} `json:"items"`
	}
	if err := json.Unmarshal(roots.Body.Bytes(), &rootPage); err != nil || len(rootPage.Items) == 0 {
		t.Fatalf("decode roots: err=%v body=%s", err, roots.Body.String())
	}
	assignment := call("/v1/groups/" + rootPage.Items[0].Ref + "/policy-assignments/effective")
	if assignment.Code != http.StatusOK || strings.Contains(assignment.Body.String(), "must-not-escape") {
		t.Fatalf("effective policy summary = %d: %s", assignment.Code, assignment.Body.String())
	}
	if !strings.Contains(assignment.Body.String(), `"membership":"inherited"`) || !strings.Contains(assignment.Body.String(), `"inherited":true`) {
		t.Fatalf("effective policy summary lost inheritance: %s", assignment.Body.String())
	}
	policyRef, err := client.EncodeIntResourceRef(adapter.RefKindPolicy, 7)
	if err != nil {
		t.Fatal(err)
	}
	profiles := call("/v1/policies/" + policyRef.String() + "/profile-summaries?revision=1")
	if profiles.Code != http.StatusOK || strings.Contains(profiles.Body.String(), "unexposed native expression") {
		t.Fatalf("profile summary = %d: %s", profiles.Code, profiles.Body.String())
	}
	if !strings.Contains(profiles.Body.String(), `"condition_configured":true`) || !strings.Contains(profiles.Body.String(), `"enabled":true`) {
		t.Fatalf("profile summary lost safe metadata: %s", profiles.Body.String())
	}
}

func TestEffectivePolicyViewKeepsServerValueWhenHostStorageOmitsSetting(t *testing.T) {
	exerciseEffectivePolicyView(t, nil)
}

func exerciseEffectivePolicyView(t *testing.T, record func(string, string, *httptest.ResponseRecorder, string)) {
	var policyMissing, staleAgent, denyDevice bool
	fixture := httpSearchFixture{
		count: 1,
		rows:  []httpSearchRow{httpSearchDevice("host-a", "agent-a", 1)},
		override: func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
			switch call.Method {
			case "/api/v1.0/HostGroup.GetHostInfo":
				instance := "agent-a"
				if staleAgent {
					instance = "agent-replaced"
				}
				writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"host-a","KLHST_INSTANCEID":"`+instance+`","KLHST_WKS_GROUPID":1,"KLVSRV_ID":0}}`)
				return true
			case "/api/v1.0/Policy.GetEffectivePoliciesForGroup":
				if policyMissing {
					writeHTTPResponse(t, w, `{"PxgRetVal":[]}`)
				} else {
					writeHTTPResponse(t, w, `{"PxgRetVal":[{"KLPOL_ID":7,"KLPOL_DN":"Network Agent","KLPOL_PRODUCT":"1103","KLPOL_VERSION":"1.0.0.0","KLPOL_GROUP_ID":0,"KLPOL_GROUP_NAME":"Managed devices","KLPOL_INHERITED":true,"KLPOL_ACTIVE":true}]}`)
				}
				return true
			case "/api/v1.0/Policy.GetPolicyData":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"KLPOL_ID":7,"KLPOL_PRODUCT":"1103","KLPOL_VERSION":"1.0.0.0"}}`)
				return true
			case "/api/v1.0/PolicyProfiles.GetEffectivePolicyContents":
				writeHTTPResponse(t, w, `{"PxgRetVal":"effective-policy-settings"}`)
				return true
			case "/api/v1.0/SsContents.SS_GetNames":
				writeHTTPResponse(t, w, `{"PxgRetVal":["86"]}`)
				return true
			case "/api/v1.0/SsContents.Ss_Read":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLEVP_NF_EVENTS_TO_SERVER_PERIOD":{"type":"params","value":{"KLPRSS_Val":15}}}}}`)
				return true
			case "/api/v1.0/SsContents.Ss_Release":
				writeHTTPResponse(t, w, `{}`)
				return true
			case "/api/v1.0/SrvView.ResetIterator":
				writeHTTPResponse(t, w, `{"wstrIteratorId":"active-policy-profiles"}`)
				return true
			case "/api/v1.0/SrvView.GetRecordCount":
				writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
				return true
			case "/api/v1.0/SrvView.ReleaseIterator":
				writeHTTPResponse(t, w, `{}`)
				return true
			case "/api/v1.0/HostGroup.SS_Read":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{}}}`)
				return true
			default:
				return false
			}
		},
	}
	client, peer, group := newSearchHTTPTestClient(t, fixture, func(_ context.Context, intent adapter.Intent) error {
		if denyDevice && intent.Operation == adapter.OpGetDevice {
			return adapter.ErrPolicyDenied
		}
		return nil
	})
	defer closeHTTPTestClient(t, client)
	handler := newSearchHTTPTestHandler(t, client, 1<<20)
	searchBody := `{"group":"` + group.String() + `","fields":["display_name"],"limit":1}`
	search := performSearch(handler, "application/json", searchBody)
	if search.Code != http.StatusOK {
		t.Fatalf("device search = %d: %s", search.Code, search.Body.String())
	}
	var page struct {
		Items []struct {
			Ref adapter.DeviceRef `json:"ref"`
		} `json:"items"`
	}
	if err := json.Unmarshal(search.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0].Ref.IsZero() {
		t.Fatalf("decode searched device: err=%v body=%s", err, search.Body.String())
	}
	policyRef, err := client.EncodeIntResourceRef(adapter.RefKindPolicy, 7)
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/policies/" + policyRef.String() + "/effective-contents?view=network-agent-reporting-period&device_ref=" + page.Items[0].Ref.String()
	read := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer "+bearerCanary)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	response := read()
	if response.Code != http.StatusOK {
		t.Fatalf("effective policy view = %d: %s; KSC calls=%+v", response.Code, response.Body.String(), peer.Calls())
	}
	var result struct {
		Items struct {
			HostStorage struct {
				Setting struct {
					Known         bool   `json:"known"`
					UnknownReason string `json:"unknown_reason"`
				} `json:"setting"`
			} `json:"host_storage"`
			ServerCalculated struct {
				Setting struct {
					Known bool   `json:"known"`
					Value *int64 `json:"value"`
				} `json:"setting"`
			} `json:"server_calculated"`
		} `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode effective policy view: %v", err)
	}
	if !result.Items.ServerCalculated.Setting.Known || result.Items.ServerCalculated.Setting.Value == nil || *result.Items.ServerCalculated.Setting.Value != 15 {
		t.Fatalf("server-calculated value was lost: %s", response.Body.String())
	}
	if result.Items.HostStorage.Setting.Known || result.Items.HostStorage.Setting.UnknownReason != "not_returned" {
		t.Fatalf("host storage should remain unknown: %s", response.Body.String())
	}
	if record != nil {
		record(http.MethodGet, "/v1/policies/{ref}/effective-contents", response, "")
	}

	policyMissing = true
	before := countHTTPCalls(peer.Calls(), "/api/v1.0/Policy.GetPolicyData")
	response = read()
	assertProblem(t, response, http.StatusNotFound)
	if got := countHTTPCalls(peer.Calls(), "/api/v1.0/Policy.GetPolicyData") - before; got != 0 {
		t.Fatalf("inapplicable policy was read %d times", got)
	}
	policyMissing = false

	staleAgent = true
	before = countHTTPCalls(peer.Calls(), "/api/v1.0/Policy.GetEffectivePoliciesForGroup")
	response = read()
	assertProblem(t, response, http.StatusNotFound)
	if got := countHTTPCalls(peer.Calls(), "/api/v1.0/Policy.GetEffectivePoliciesForGroup") - before; got != 0 {
		t.Fatalf("replaced agent reached policy lookup %d times", got)
	}
	staleAgent = false

	denyDevice = true
	before = len(peer.Calls())
	response = read()
	assertProblem(t, response, http.StatusForbidden)
	if got := len(peer.Calls()) - before; got != 0 {
		t.Fatalf("revoked device access made %d KSC calls", got)
	}
}

func exercisePolicyContractViews(t *testing.T, record func(string, string, *httptest.ResponseRecorder, string)) {
	t.Helper()
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "policy-contract")
		case "/api/v1.0/Session.EndSession", "/api/v1.0/SsContents.Ss_Release":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v1.0/HostGroup.GroupIdGroups":
			_, _ = w.Write([]byte(`{"PxgRetVal":0}`))
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			_, _ = w.Write([]byte(`{"PxgRetVal":1}`))
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			kscapitest.WriteGroupInfo(t, w, call, "Managed devices")
		case "/api/v1.0/Policy.GetPoliciesForGroup":
			_, _ = w.Write([]byte(`{"PxgRetVal":[{"KLPOL_ID":7,"KLPOL_DN":"Network Agent","KLPOL_PRODUCT":"1103","KLPOL_VERSION":"1.0.0.0","KLPOL_GROUP_ID":1,"KLPOL_GROUP_NAME":"Managed devices","KLPOL_ACTIVE":true,"KLPOL_PROFILES_NUM":1}]}`))
		case "/api/v1.0/Policy.GetEffectivePoliciesForGroup":
			_, _ = w.Write([]byte(`{"PxgRetVal":[{"KLPOL_ID":7,"KLPOL_DN":"Network Agent","KLPOL_PRODUCT":"1103","KLPOL_VERSION":"1.0.0.0","KLPOL_GROUP_ID":0,"KLPOL_GROUP_NAME":"Managed devices","KLPOL_INHERITED":true,"KLPOL_ACTIVE":true,"KLPOL_PROFILES_NUM":1}]}`))
		case "/api/v1.0/PolicyProfiles.EnumProfiles":
			_, _ = w.Write([]byte(`{"PxgRetVal":{"Network Agent profile":{"type":"params","value":{"KLSSPOL_PRF_ENABLED":true,"KLSSPOL_PRF_PROTECTED":false,"EXPRESSION":"user-group-condition"}}}}`))
		case "/api/v1.0/Policy.GetPolicyData":
			_, _ = w.Write([]byte(`{"PxgRetVal":{"KLPOL_ID":7,"KLPOL_PRODUCT":"1103","KLPOL_VERSION":"1.0.0.0"}}`))
		case "/api/v1.0/Policy.GetPolicyContents":
			_, _ = w.Write([]byte(`{"PxgRetVal":"policy-settings"}`))
		case "/api/v1.0/SsContents.SS_GetNames":
			_, _ = w.Write([]byte(`{"PxgRetVal":["86"]}`))
		case "/api/v1.0/SsContents.Ss_Read":
			_, _ = w.Write([]byte(`{"PxgRetVal":{"type":"params","value":{"KLEVP_NF_EVENTS_TO_SERVER_PERIOD":{"type":"params","value":{"KLPRSS_Val":15}}}}}`))
		default:
			t.Errorf("unexpected KSC call %s", call.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	key, err := adapter.NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "policy-contract-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(), Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("reader", "secret"), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeHTTPTestClient(t, client)
	h, err := NewHandler(HandlerConfig{Client: client, BearerToken: bearerCanary, MaxInFlight: 2, MaxQueue: 2})
	if err != nil {
		t.Fatal(err)
	}
	call := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer "+bearerCanary)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	roots := call("/v1/groups/roots")
	if roots.Code != http.StatusOK {
		t.Fatalf("list roots = %d: %s", roots.Code, roots.Body.String())
	}
	var rootPage struct {
		Items []struct {
			Ref string `json:"ref"`
		} `json:"items"`
	}
	if err := json.Unmarshal(roots.Body.Bytes(), &rootPage); err != nil || len(rootPage.Items) != 2 {
		t.Fatalf("decode roots: err=%v body=%s", err, roots.Body.String())
	}
	policyRef, err := client.EncodeIntResourceRef(adapter.RefKindPolicy, 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, examplePath string
	}{
		{path: "/v1/groups/" + rootPage.Items[0].Ref + "/policy-assignments", examplePath: "/v1/groups/{ref}/policy-assignments"},
		{path: "/v1/groups/" + rootPage.Items[0].Ref + "/policy-assignments/effective", examplePath: "/v1/groups/{ref}/policy-assignments/effective"},
		{path: "/v1/policies/" + policyRef.String() + "/profile-summaries?revision=1", examplePath: "/v1/policies/{ref}/profile-summaries"},
		{path: "/v1/policies/" + policyRef.String() + "/contents?view=network-agent-reporting-period&revision=1", examplePath: "/v1/policies/{ref}/contents"},
	} {
		response := call(tc.path)
		if response.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", tc.path, response.Code, response.Body.String())
		}
		record(http.MethodGet, tc.examplePath, response, "")
	}
	exerciseEffectivePolicyView(t, record)
}

func TestPolicyContractViewsReturnTypedExamples(t *testing.T) {
	count := 0
	exercisePolicyContractViews(t, func(method, path string, response *httptest.ResponseRecorder, request string) {
		if method != http.MethodGet || response.Code != http.StatusOK || request != "" {
			t.Errorf("unexpected contract example %s %s status=%d request=%q", method, path, response.Code, request)
		}
		count++
	})
	if count != 5 {
		t.Fatalf("recorded %d policy examples, want 5", count)
	}
}
