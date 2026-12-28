package kscapi

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

func TestActionRunnerStopsBeforePollingReplacementConnection(t *testing.T) {
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		polls.Add(1)
		w.Header().Set("Connection", "close")
		_, err := io.WriteString(w, `{"bFinalized":false,"lNextCheckDelay":1}`)
		if err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	runner := NewAsyncActionRunner(AsyncActionConfig{Endpoint: srv.URL, HTTPClient: srv.Client()})
	defer runner.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result, err := runner.Poll(ctx, "session", "action", nil)
	if !errors.Is(err, errActionConnectionLost) || result.Outcome != ActionUnknown || polls.Load() != 1 {
		t.Fatalf("result=%+v err=%v polls=%d", result, err, polls.Load())
	}
}

func TestUploadRefusesRedirectWithSessionHeader(t *testing.T) {
	var redirected atomic.Bool
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		w.WriteHeader(http.StatusCreated)
	}))
	defer destination.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	_, err := UploadChunked(t.Context(), UploadConfig{UploadURL: origin.URL, SessionID: "private-session", HTTPClient: origin.Client(), Reader: bytes.NewReader([]byte("data")), ContentLength: 4})
	if err == nil || redirected.Load() {
		t.Fatalf("err=%v redirected=%v", err, redirected.Load())
	}
}

func TestUploadRejectsTruncatedSuccessfulResponse(t *testing.T) {
	var cancelled atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "10")
		w.WriteHeader(http.StatusCreated)
		_, err := io.WriteString(w, "short")
		if err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	_, err := UploadChunked(context.Background(), UploadConfig{UploadURL: srv.URL, HTTPClient: srv.Client(), Reader: bytes.NewReader([]byte("data")), ContentLength: 4, CancelUpload: func(context.Context) error { cancelled.Store(true); return nil }})
	if !errors.Is(err, io.ErrUnexpectedEOF) || !cancelled.Load() {
		t.Fatalf("err=%v cancelled=%v", err, cancelled.Load())
	}
}

func TestRemoveGroupCreatesAndPollsOnOriginatingSocket(t *testing.T) {
	var createdOn string
	var pollOn string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body string
		switch r.URL.Path {
		case MethodStartSession:
			body = `{"PxgRetVal":"session"}`
		case MethodEndSession:
			body = `{}`
		case MethodRemoveGroup:
			createdOn = r.RemoteAddr
			body = `{"strActionGuid":"action"}`
		case MethodCheckActionState:
			pollOn = r.RemoteAddr
			body = `{"bFinalized":true,"bSuccededFinalized":true}`
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	client, err := NewClient(TransportConfig{Endpoint: srv.URL, RootCAs: roots, IdleLimit: time.Minute, MaxSessionAge: time.Hour, CleanupTimeout: time.Second, Credentials: func(context.Context) (string, string, error) { return "account", "password", nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := client.Close(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	budget := &Budget{MaxRPCs: 10, MaxBytes: 1 << 20, ReserveRPCs: 1, ReserveBytes: 4096}
	guid, session, runner, err := client.StartRemoveGroupOnRunner(t.Context(), budget, [16]byte{1}, 42)
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	result, err := runner.Poll(t.Context(), session, guid, nil)
	if err != nil || result.Outcome != ActionSucceeded || createdOn == "" || createdOn != pollOn {
		t.Fatalf("result=%+v err=%v create socket=%s poll socket=%s", result, err, createdOn, pollOn)
	}
}

func TestActionPollUsesCumulativeBudgetAndTrace(t *testing.T) {
	var polls atomic.Int32
	var requestID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		polls.Add(1)
		requestID = r.Header.Get("X-KSC-RequestId")
		if _, err := io.WriteString(w, `{"bFinalized":false,"lNextCheckDelay":1}`); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	runner := NewAsyncActionRunner(AsyncActionConfig{Endpoint: srv.URL, HTTPClient: srv.Client()})
	defer runner.Close()
	runner.budget = &Budget{MaxRPCs: 2, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 2}
	ctx, trace := telemetry.Operation(t.Context())
	runner.traceID = trace.ID
	result, err := runner.Poll(ctx, "session", "action", nil)
	if !errors.Is(err, ErrBudgetExceeded) || result.Outcome != ActionUnknown || polls.Load() != 1 || trace.RPCs != 1 || runner.budget.UsedBytes == 0 || requestID == "" {
		t.Fatalf("result=%+v err=%v polls=%d trace RPCs=%d budget=%+v requestID=%q", result, err, polls.Load(), trace.RPCs, runner.budget, requestID)
	}
}
