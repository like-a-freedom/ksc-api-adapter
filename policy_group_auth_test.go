package kscapiadapter

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestPolicyGroupReadsReauthorizeSignedGroupAfterLink(t *testing.T) {
	for _, tc := range []struct {
		name string
		read func(*Policies, context.Context, GroupRef) error
	}{
		{name: "direct assignments", read: func(p *Policies, ctx context.Context, group GroupRef) error {
			_, err := p.ListForGroup(ctx, group)
			return err
		}},
		{name: "effective assignments", read: func(p *Policies, ctx context.Context, group GroupRef) error {
			_, err := p.ListEffectiveForGroup(ctx, group)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, err := NewReferenceKey(bytes.Repeat([]byte{0x72}, 32))
			if err != nil {
				t.Fatalf("NewReferenceKey: %v", err)
			}
			group, err := encodeGroupRootRef(key, "policy-auth-generation", RoleManaged)
			if err != nil {
				t.Fatalf("encodeGroupRootRef: %v", err)
			}
			peer := kscapitest.NewPeer(t)
			policyCalls := 0
			peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
				switch call.Method {
				case "/api/v1.0/Session.StartSession":
					kscapitest.WriteSession(t, w, "policy-auth")
				case "/api/v1.0/Session.EndSession":
					if _, err := w.Write([]byte(`{}`)); err != nil {
						t.Errorf("write EndSession: %v", err)
					}
				case "/api/v1.0/HostGroup.GroupIdGroups":
					if _, err := w.Write([]byte(`{"PxgRetVal":1}`)); err != nil {
						t.Errorf("write GroupIdGroups: %v", err)
					}
				case "/api/v1.0/Policy.GetPoliciesForGroup", "/api/v1.0/Policy.GetEffectivePoliciesForGroup":
					policyCalls++
					if _, err := w.Write([]byte(`{"PxgRetVal":[]}`)); err != nil {
						t.Errorf("write policy list: %v", err)
					}
				default:
					t.Errorf("unexpected KSC call %s", call.Method)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			client, err := NewClient(Config{
				Endpoint: peer.Endpoint(), TargetGeneration: "policy-auth-generation", ReferenceKey: key,
				RootCAs: peer.CertPool(), Credentials: func(context.Context) (Credentials, error) {
					return PasswordCredentials("reader", "secret"), nil
				},
				Authorize: func(_ context.Context, intent Intent) error {
					if intent.RequestedGroup != nil && intent.ResolvedGroupID != nil {
						return ErrPolicyDenied
					}
					return nil
				},
			})
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			defer func() {
				if err := client.Close(context.Background()); err != nil {
					t.Errorf("Close: %v", err)
				}
			}()
			if err := tc.read(client.Policies(), context.Background(), group); err == nil {
				t.Fatal("expected group access revoked after the signed link was obtained")
			}
			if policyCalls != 0 {
				t.Fatalf("policy list calls = %d, want zero after authorization denial", policyCalls)
			}
		})
	}
}

func TestPolicyGroupReadDoesNotExposeDeniedChildAfterParentRead(t *testing.T) {
	key, err := NewReferenceKey(bytes.Repeat([]byte{0x73}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	parent, err := encodeGroupRootRef(key, "policy-r02-generation", RoleManaged)
	if err != nil {
		t.Fatalf("encodeGroupRootRef: %v", err)
	}
	child, err := encodeGroupChildRef(key, "policy-r02-generation", 42)
	if err != nil {
		t.Fatalf("encodeGroupChildRef: %v", err)
	}
	peer := kscapitest.NewPeer(t)
	policyCalls := 0
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "policy-r02")
		case "/api/v1.0/Session.EndSession":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v1.0/HostGroup.GroupIdGroups":
			_, _ = w.Write([]byte(`{"PxgRetVal":0}`))
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			_, _ = w.Write([]byte(`{"PxgRetVal":{"id":0,"parentId":-1,"name":"Managed devices","KLGRP_CHLDGRP_CNT":1,"KLGRP_CHLDHST_CNT":1}}`))
		case "/api/v1.0/Policy.GetPoliciesForGroup", "/api/v1.0/Policy.GetEffectivePoliciesForGroup":
			policyCalls++
			_, _ = w.Write([]byte(`{"PxgRetVal":[{"KLPOL_ID":7,"KLPOL_DN":"restricted child policy"}]}`))
		default:
			t.Errorf("unexpected KSC call %s", call.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	client, err := NewClient(Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "policy-r02-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(), Credentials: func(context.Context) (Credentials, error) {
			return PasswordCredentials("reader", "secret"), nil
		},
		Authorize: func(_ context.Context, intent Intent) error {
			if intent.RequestedGroup != nil && *intent.RequestedGroup == child {
				return ErrPolicyDenied
			}
			if intent.ResolvedGroupID != nil && *intent.ResolvedGroupID == 42 {
				return ErrPolicyDenied
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer func() {
		if err := client.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()
	if _, err := client.Groups().Get(context.Background(), parent); err != nil {
		t.Fatalf("authorized parent read failed: %v", err)
	}
	for _, read := range []struct {
		name string
		call func() error
	}{
		{name: "direct", call: func() error { _, err := client.Policies().ListForGroup(context.Background(), child); return err }},
		{name: "effective", call: func() error {
			_, err := client.Policies().ListEffectiveForGroup(context.Background(), child)
			return err
		}},
	} {
		if err := read.call(); err == nil {
			t.Errorf("%s child policy read was allowed", read.name)
		} else if strings.Contains(err.Error(), "restricted child policy") {
			t.Errorf("%s child policy read leaked response data", read.name)
		}
	}
	if policyCalls != 0 {
		t.Fatalf("denied child exposed %d policy reads", policyCalls)
	}
}
