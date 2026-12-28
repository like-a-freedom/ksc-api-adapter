package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeProbeConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadProbeCoverage(t *testing.T) {
	ctx := context.Background()

	path := writeProbeConfig(t, `{"listen":"0.0.0.0:8443","tls_cert_file":"tls.crt"}`)
	address, certPath, err := LoadProbe(ctx, path)
	if err != nil {
		t.Fatalf("LoadProbe: %v", err)
	}
	if address != "127.0.0.1:8443" {
		t.Errorf("address = %q, want 127.0.0.1:8443", address)
	}
	if !strings.HasSuffix(certPath, filepath.Join(filepath.Dir(path), "tls.crt")) {
		t.Errorf("certPath = %q", certPath)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := LoadProbe(cancelled, path); err == nil {
		t.Error("LoadProbe cancelled: want error")
	}
	if _, _, err := LoadProbe(ctx, filepath.Join(filepath.Dir(path), "missing.json")); err == nil {
		t.Error("LoadProbe missing: want error")
	}
	noCert := writeProbeConfig(t, `{"listen":"127.0.0.1:8443"}`)
	if _, _, err := LoadProbe(ctx, noCert); err == nil {
		t.Error("LoadProbe without tls_cert_file: want error")
	}
	badListen := writeProbeConfig(t, `{"listen":"not-an-address","tls_cert_file":"tls.crt"}`)
	if _, _, err := LoadProbe(ctx, badListen); err == nil {
		t.Error("LoadProbe bad listen: want error")
	}
}
