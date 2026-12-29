package kscapi

import (
	"context"
	jsontext "encoding/json/jsontext"
)

func (c *Client) CertPoolCtrlGetCertificateInfo(ctx context.Context, budget *Budget, params map[string]any) (jsontext.Value, error) {
	var out jsontext.Value
	err := c.CallEnvelope(ctx, budget, MethodCertPoolGetCertificateInfo, serverEnsureMap(params), func(env Envelope) error {
		out = env.PxgRetVal
		return nil
	})
	return out, err
}

func (c *Client) CertPoolCtrlSetCertificate(ctx context.Context, budget *Budget, params map[string]any) error {
	return c.CallAck(ctx, budget, MethodCertPoolSetCertificate, serverEnsureMap(params))
}

func (c *Client) CertPoolCtrl2GetCertificateInfoDetails(ctx context.Context, budget *Budget, params map[string]any) (jsontext.Value, error) {
	var out jsontext.Value
	err := c.CallEnvelope(ctx, budget, MethodCertPool2GetCertificateInfoDetails, serverEnsureMap(params), func(env Envelope) error {
		out = env.PxgRetVal
		return nil
	})
	return out, err
}

// PoolCertificate reads only the public leaf certificate for one pool function.
func (c *Client) PoolCertificate(ctx context.Context, b *Budget, server, fn int32) ([]byte, error) {
	raw, err := c.CertPoolCtrlGetCertificateInfo(ctx, b, map[string]any{"nFunction": fn, "nVServerId": server})
	if err != nil {
		return nil, err
	}
	attrs, err := serverUnwrapParams(raw)
	if err != nil {
		return nil, err
	}
	value := attrs["CPublic"]
	if len(value) == 0 || value.Kind() == 'n' {
		return nil, nil
	}
	return deliveryDecodeBinary(value)
}
