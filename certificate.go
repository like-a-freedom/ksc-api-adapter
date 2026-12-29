package kscapiadapter

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// CertificateMetadata describes one observed pool certificate without its material.
// Unknown means KSC did not supply a certificate for this read.
type CertificateMetadata struct {
	Function  int32      `json:"function"`
	Server    int32      `json:"virtual_server_id"`
	State     string     `json:"state"`
	Issuer    string     `json:"issuer,omitempty"`
	NotBefore *time.Time `json:"not_before,omitempty"`
	NotAfter  *time.Time `json:"not_after,omitempty"`
}

// CertificateMetadata reads a certificate by function (1 to 5) and virtual server
// (-1 for current). It reports the validity interval, not a trust decision.
func (s *Server) CertificateMetadata(ctx context.Context, server, fn int32) (CertificateMetadata, error) {
	if server < -1 || fn < 1 || fn > 5 {
		return CertificateMetadata{}, apiError(ErrInvalidRequest, "invalid certificate selector", nil)
	}
	meta := CertificateMetadata{Function: fn, Server: server, State: "unknown"}
	err := s.client.runExtOp(ctx, OpCertificateMetadata, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		raw, err := s.client.native.PoolCertificate(ctx, b, server, fn)
		if err != nil || len(raw) == 0 {
			return err
		}
		if block, _ := pem.Decode(raw); block != nil {
			if block.Type != "CERTIFICATE" {
				return kscapi.ErrMalformedResponse
			}
			raw = block.Bytes
		}
		cert, err := x509.ParseCertificate(raw)
		if err != nil {
			return kscapi.ErrMalformedResponse
		}
		meta.State = "observed"
		meta.Issuer = cert.Issuer.String()
		meta.NotBefore = new(cert.NotBefore.UTC())
		meta.NotAfter = new(cert.NotAfter.UTC())
		return nil
	})
	if err != nil {
		return CertificateMetadata{}, upstreamError("could not read certificate metadata", err)
	}
	return meta, nil
}
