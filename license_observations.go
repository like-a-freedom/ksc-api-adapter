package kscapiadapter

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// LicenseObservation holds selected license facts without serial numbers.
type LicenseObservation = kscapi.LicenseObservation

const licenseSelectorDomain = "license-hosts-v1"

// LicenseHostObservation returns opaque adapter references for the host record
// and its group; native identifiers stay inside the adapter.
type LicenseHostObservation struct {
	RecordRef           ResourceRef `json:"record_ref"`
	GroupRef            GroupRef    `json:"group_ref"`
	DisplayName         string      `json:"display_name,omitempty"`
	GroupName           string      `json:"group_name,omitempty"`
	Current             *bool       `json:"current,omitempty"`
	Expiration          *time.Time  `json:"expiration,omitempty"`
	InstalledAt         *time.Time  `json:"installed_at,omitempty"`
	Product             string      `json:"product,omitempty"`
	Version             string      `json:"version,omitempty"`
	PendingSubscription *bool       `json:"pending_subscription,omitempty"`
}

// Search returns the visible KSC license records. Host assignments, capacity
// and functionality counts are distinct observations.
func (l *Licensing) Search(ctx context.Context, q PageRequest) (ListPage[LicenseObservation], error) {
	var page ListPage[LicenseObservation]
	if l == nil {
		return page, configError("licensing operations require a configured client", nil)
	}
	limit, err := q.size(l.client)
	if err != nil {
		return page, err
	}
	err = l.client.runExtOp(ctx, OpSearchLicenses, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		window, selectors, err := l.client.native.LicenseObservationsWithSelectors(ctx, b, q.Offset, limit, func(offset int, serial string) (string, error) {
			ref, err := l.client.licenseHostSelector(offset, serial)
			if err != nil {
				return "", err
			}
			return ref.String(), nil
		})
		if err != nil {
			return err
		}
		if len(selectors) != len(window.Rows) {
			return kscapi.ErrMalformedResponse
		}
		items := make([]LicenseObservation, 0, len(window.Rows))
		for i, row := range window.Rows {
			item, e := kscapi.DecodeLicenseObservation(row)
			if e != nil {
				return e
			}
			item.Ref = selectors[i]
			items = append(items, item)
		}
		page = listPage(items, q.Offset, window)
		return nil
	})
	if err != nil {
		return ListPage[LicenseObservation]{}, upstreamError("could not list license observations", err)
	}
	return page, nil
}

// AssignedHosts reads one bounded host range for a license selected from a
// prior Search result. The selector contains an offset and a non-reversible
// serial tag; the selected license row is re-read and verified before KSC is
// asked for host assignments.
func (l *Licensing) AssignedHosts(ctx context.Context, ref ResourceRef, q PageRequest) (ListPage[LicenseHostObservation], error) {
	var page ListPage[LicenseHostObservation]
	if l == nil || l.client == nil {
		return page, configError("licensing operations require a configured client", nil)
	}
	limit, err := q.size(l.client)
	if err != nil {
		return page, err
	}
	selector, ok := l.client.VerifyResourceRef(ref.String(), RefKindKey)
	if !ok {
		return page, apiError(ErrNotFound, "requested resource is unavailable", nil)
	}
	licenseOffset, expectedTag, ok := parseLicenseSelector(selector)
	if !ok {
		return page, apiError(ErrNotFound, "requested resource is unavailable", nil)
	}
	err = l.client.runExtOp(ctx, OpSearchLicenses, 0, func(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace) error {
		roots, err := l.client.readGroupRootIDs(ctx, b, tr.ID, "", nil)
		if err != nil {
			return err
		}
		window, err := l.client.native.LicenseObservationHosts(ctx, b, licenseOffset, q.Offset, limit, func(serial string) bool {
			actualTag, tagErr := l.client.licenseSerialTag(serial)
			if tagErr != nil {
				return false
			}
			return hmac.Equal(expectedTag, actualTag[:])
		})
		if err != nil {
			if errors.Is(err, kscapi.ErrLicenseSelectorMismatch) {
				return apiError(ErrNotFound, "requested resource is unavailable", err)
			}
			return err
		}
		observed := make([]kscapi.LicenseHostObservation, 0, len(window.Rows))
		for _, row := range window.Rows {
			item, e := kscapi.DecodeLicenseHostObservation(row)
			if e != nil {
				return e
			}
			if item.GroupID == nil || *item.GroupID < 0 {
				return apiError(ErrForbidden, "license host group scope cannot be resolved", nil)
			}
			if e = l.client.authorize(ctx, Intent{Operation: OpGetGroup, Impact: ImpactRead, TargetGeneration: l.client.generation, ResolvedGroupID: new(*item.GroupID)}); e != nil {
				return e
			}
			observed = append(observed, item)
		}
		items := make([]LicenseHostObservation, 0, len(observed))
		for _, item := range observed {
			groupRef, e := l.client.observedGroupWithRoots(ctx, OpGetGroup, *item.GroupID, roots)
			if e != nil {
				return e
			}
			if groupRef == nil {
				return kscapi.ErrMalformedResponse
			}
			recordRef, e := l.client.recordRef(item.HostName)
			if e != nil || recordRef == nil {
				return kscapi.ErrMalformedResponse
			}
			items = append(items, LicenseHostObservation{
				RecordRef: *recordRef, GroupRef: *groupRef, DisplayName: item.DisplayName, GroupName: item.GroupName,
				Current: item.Current, Expiration: item.Expiration, InstalledAt: item.InstalledAt,
				Product: item.Product, Version: item.Version, PendingSubscription: item.PendingSubscription,
			})
		}
		page = listPage(items, q.Offset, window)
		return nil
	})
	if err != nil {
		return ListPage[LicenseHostObservation]{}, upstreamError("could not list assigned license hosts", err)
	}
	return page, nil
}

func (c *Client) licenseSerialTag(serial string) ([sha256.Size]byte, error) {
	payload, err := json.Marshal([]string{licenseSelectorDomain, c.generation, serial})
	if err != nil {
		return [sha256.Size]byte{}, apiError(ErrInternalError, "cannot create license selector", err)
	}
	mac := hmac.New(sha256.New, c.key.value[:])
	// hash.Hash.Write is specified to never return an error.
	_, _ = mac.Write(payload)
	var tag [sha256.Size]byte
	copy(tag[:], mac.Sum(nil))
	return tag, nil
}

func (c *Client) licenseHostSelector(offset int, serial string) (ResourceRef, error) {
	if offset < 0 || offset > 2147483647 || strings.TrimSpace(serial) == "" {
		return ResourceRef{}, invalidReference()
	}
	tag, err := c.licenseSerialTag(serial)
	if err != nil {
		return ResourceRef{}, err
	}
	selector := licenseSelectorDomain + ":" + strconv.Itoa(offset) + ":" + base64.RawURLEncoding.EncodeToString(tag[:])
	return c.EncodeResourceRef(RefKindKey, selector)
}

func parseLicenseSelector(selector string) (int, []byte, bool) {
	parts := strings.Split(selector, ":")
	if len(parts) != 3 || parts[0] != licenseSelectorDomain {
		return 0, nil, false
	}
	offset, err := strconv.Atoi(parts[1])
	if err != nil || offset < 0 || offset > 2147483647 || strconv.Itoa(offset) != parts[1] {
		return 0, nil, false
	}
	tag, err := base64.RawURLEncoding.Strict().DecodeString(parts[2])
	if err != nil || len(tag) != sha256.Size || base64.RawURLEncoding.EncodeToString(tag) != parts[2] {
		return 0, nil, false
	}
	return offset, tag, true
}

// IsLicenseFunctionality checks the functionality codes accepted by KSC.
func IsLicenseFunctionality(code uint32) bool { return kscapi.IsValidLicenseFunctionality(code) }
