package types_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/duck8823/traceary/domain/types"
)

func TestQuotaBucketOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		value string
		ok    bool
	}{
		{name: "documented gemini bucket", value: "gemini-weekly", ok: true},
		{name: "unknown shared bucket", value: "claude_gpt.shared:v2", ok: true},
		{name: "slash namespaced bucket", value: "gemini/pro-weekly", ok: true},
		{name: "empty", value: "", ok: false},
		{name: "too long", value: strings.Repeat("a", 65), ok: false},
		{name: "email-like", value: "user@example.com", ok: false},
		{name: "whitespace", value: "a b", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := types.QuotaBucketOf(tt.value)
			if tt.ok != (err == nil) {
				t.Fatalf("QuotaBucketOf(%q) error = %v", tt.value, err)
			}
			if err != nil && !errors.Is(err, types.ErrInvalidQuota) {
				t.Fatalf("error = %v, want ErrInvalidQuota", err)
			}
		})
	}
}

func TestQuotaSourceFor_MapsEachHost(t *testing.T) {
	t.Parallel()
	for _, host := range types.QuotaHosts() {
		source, err := types.QuotaSourceFor(host)
		if err != nil {
			t.Fatalf("QuotaSourceFor(%s) error = %v", host, err)
		}
		if _, err := types.QuotaSourceOf(source.String()); err != nil {
			t.Fatalf("QuotaSourceOf(%s) error = %v", source, err)
		}
	}
	if _, err := types.QuotaHostOf("gemini"); !errors.Is(err, types.ErrInvalidQuota) {
		t.Fatalf("QuotaHostOf(gemini) error = %v", err)
	}
}
