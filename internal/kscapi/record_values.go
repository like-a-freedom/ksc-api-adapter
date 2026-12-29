package kscapi

import (
	"encoding/json/jsontext"
	"time"
)

// Read only selected fields. A malformed value invalidates the record, while
// missing and null optional attributes remain absent.
type rowReader struct {
	values map[string]jsontext.Value
	err    error
}

func (r *rowReader) text(key string) string {
	if r.err != nil {
		return ""
	}
	value, _, e := optionalString(r.values[key])
	r.err = e
	if value == nil {
		return ""
	}
	return *value
}
func (r *rowReader) integer(key string) *int {
	if r.err != nil {
		return nil
	}
	v, e := optionalInt(r.values[key])
	r.err = e
	return v
}
func (r *rowReader) boolean(key string) *bool {
	if r.err != nil {
		return nil
	}
	v, e := optionalBool(r.values[key])
	r.err = e
	return v
}
func (r *rowReader) instant(key string) *time.Time {
	if r.err != nil {
		return nil
	}
	v, _, e := optionalDateTime(r.values[key])
	r.err = e
	return v
}
