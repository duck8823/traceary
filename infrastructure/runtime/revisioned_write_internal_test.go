//go:build unix

package runtime

import (
	"context"
	"errors"
	"math"
	"testing"

	domain "github.com/duck8823/traceary/domain/runtime"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestMarshalBounded(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		doc   any
		limit int64
		want  string
		err   error
	}{
		{name: "encodes within the limit", doc: map[string]int{"a": 1}, limit: 7, want: `{"a":1}`},
		{name: "rejects one byte over the limit", doc: map[string]int{"a": 1}, limit: 6, err: domain.ErrLimit},
		{name: "classifies marshal failure as invalid", doc: math.NaN(), limit: 64, err: domain.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := marshalBounded(tt.doc, tt.limit)
			if diff := cmp.Diff(tt.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Fatalf("error mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.want, string(data)); diff != "" {
				t.Fatalf("data mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestWriteRevisionedRefusesBeforeWriting(t *testing.T) {
	t.Parallel()
	encodeFailure := errors.New("encode failure")
	tests := []struct {
		name         string
		revision     uint64
		encodeErr    error
		wantRevision uint64
		wantEncoded  bool
		err          error
	}{
		{name: "saturated revision is a limit before encode", revision: math.MaxUint64, wantRevision: math.MaxUint64, err: domain.ErrLimit},
		{name: "encode failure returns after the bump", revision: 4, encodeErr: encodeFailure, wantRevision: 5, wantEncoded: true, err: encodeFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			revision := tt.revision
			var encodedAt *uint64
			err := (&RegistryStore{}).writeRevisioned(context.Background(), -1, "unused.json", nil, &revision, func() ([]byte, error) {
				seen := revision
				encodedAt = &seen
				return nil, tt.encodeErr
			})
			if diff := cmp.Diff(tt.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Fatalf("error mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantRevision, revision); diff != "" {
				t.Fatalf("revision mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantEncoded, encodedAt != nil); diff != "" {
				t.Fatalf("encode call mismatch (-want +got):\n%s", diff)
			}
			if encodedAt != nil && *encodedAt != tt.wantRevision {
				t.Fatalf("encode saw revision %d, want the bumped %d", *encodedAt, tt.wantRevision)
			}
		})
	}
}
