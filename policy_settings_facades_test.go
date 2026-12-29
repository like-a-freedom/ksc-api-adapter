package kscapiadapter_test

import (
	"context"
	jsontext "encoding/json/jsontext"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
)

func assertLegacyPolicyFacadeSignatures(
	_ func(*adapter.Policies, context.Context, int64, int64) ([]string, error),
	_ func(*adapter.Policies, context.Context, int64, int64, int64, bool) (string, error),
	_ func(*adapter.Policies, context.Context, int64, int64, string) (kscapi.PolicyProfileAttrs, error),
	_ func(*adapter.Policies, context.Context, int64, int64, string, int64, bool) (string, error),
	_ func(*adapter.Policies, context.Context, int64, string, int64) (map[string]jsontext.Value, error),
) {
}

func TestLegacyPolicyFacadeSignaturesRemainAvailable(t *testing.T) {
	assertLegacyPolicyFacadeSignatures(
		(*adapter.Policies).ListProfiles,
		(*adapter.Policies).Contents,
		(*adapter.Policies).GetProfile,
		(*adapter.Policies).ProfileSettings,
		(*adapter.Policies).EffectiveContents,
	)
}
