//go:build darwin || linux

package runtime

import (
	"strconv"
	"strings"
	"testing"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

type strictMetadataTarget struct {
	Version int     `json:"version"`
	Name    *string `json:"name"`
}

type strictProtocolTarget struct {
	Version int     `json:"protocol_version"`
	Name    *string `json:"name"`
}

func TestStrictDocumentClassification(t *testing.T) {
	t.Parallel()
	protocol := strconv.Itoa(RuntimeProtocolVersion)
	unsupportedProtocol := strconv.Itoa(RuntimeProtocolVersion + 1)
	tests := []struct {
		name   string
		decode func([]byte) error
		data   string
		want   error
	}{
		{name: "control accepts version 1", decode: decodeControlFixture, data: `{"version":1,"name":"a"}`},
		{name: "control rejects retained version 2", decode: decodeControlFixture, data: `{"version":2,"name":"a"}`, want: domain.ErrUnsupported},
		{name: "control rejects version 0", decode: decodeControlFixture, data: `{"version":0}`, want: domain.ErrUnsupported},
		{name: "control rejects invalid UTF-8", decode: decodeControlFixture, data: "{\"version\":1,\"name\":\"\xff\"}", want: domain.ErrInvalid},
		{name: "control rejects duplicate keys", decode: decodeControlFixture, data: `{"version":1,"version":1}`, want: domain.ErrInvalid},
		{name: "control rejects upper-case keys", decode: decodeControlFixture, data: `{"version":1,"Name":"a"}`, want: domain.ErrInvalid},
		{name: "control rejects a missing version", decode: decodeControlFixture, data: `{"name":"a"}`, want: domain.ErrInvalid},
		{name: "control rejects null tokens", decode: decodeControlFixture, data: `{"version":1,"name":null}`, want: domain.ErrInvalid},
		{name: "control rejects unknown fields", decode: decodeControlFixture, data: `{"version":1,"other":1}`, want: domain.ErrInvalid},
		{name: "control rejects a trailing document", decode: decodeControlFixture, data: `{"version":1} {}`, want: domain.ErrInvalid},
		{name: "control reports oversized arrays as limit", decode: decodeControlFixture, data: `{"version":1,"name":[` + strings.Repeat("1,", defaultUniqueArrayBound) + `1]}`, want: domain.ErrLimit},
		{name: "retained accepts version 2", decode: decodeRetainedFixture, data: `{"version":2,"name":"a"}`},
		{name: "retained rejects version 3", decode: decodeRetainedFixture, data: `{"version":3}`, want: domain.ErrUnsupported},
		{name: "retained walks arrays above the registry bound before rejecting the unknown field", decode: decodeRetainedFixture, data: `{"version":1,"items":[` + strings.Repeat("1,", defaultUniqueArrayBound) + `1]}`, want: domain.ErrInvalid},
		{name: "execution accepts version 2", decode: formatFixture(executionDocument), data: `{"version":2,"name":"a"}`},
		{name: "execution rejects version 3", decode: formatFixture(executionDocument), data: `{"version":3}`, want: domain.ErrUnsupported},
		{name: "execution admits null tokens for the caller to reject", decode: formatFixture(executionDocument), data: `{"version":1,"name":null}`},
		{name: "registry rejects version 2", decode: formatFixture(registryDocument), data: `{"version":2}`, want: domain.ErrUnsupported},
		{name: "registry wraps duplicate keys", decode: formatFixture(registryDocument), data: `{"version":1,"version":1}`, want: domain.ErrInvalid},
		{name: "recovery rejects version 2", decode: formatFixture(recoveryDocument), data: `{"version":2}`, want: domain.ErrUnsupported},
		{name: "recovery rejects unknown fields", decode: formatFixture(recoveryDocument), data: `{"version":1,"other":1}`, want: domain.ErrInvalid},
		{name: "native private skips the version header", decode: formatFixture(nativePrivateDocument), data: `{"name":"a"}`},
		{name: "native private rejects a trailing document", decode: formatFixture(nativePrivateDocument), data: `{"name":"a"} {}`, want: domain.ErrInvalid},
		{name: "native start event checks keys only", decode: checkFixture(nativeStartEventDocument), data: `{"other":"a"}`},
		{name: "native start event rejects duplicate keys", decode: checkFixture(nativeStartEventDocument), data: `{"a":1,"a":1}`, want: domain.ErrInvalid},
		{name: "protocol accepts the current version", decode: decodeProtocolFixture, data: `{"protocol_version":` + protocol + `,"name":"a"}`},
		{name: "protocol rejects another version as unsupported", decode: decodeProtocolFixture, data: `{"protocol_version":` + unsupportedProtocol + `}`, want: app.ErrRuntimeUnsupported},
		{name: "protocol rejects a missing version", decode: decodeProtocolFixture, data: `{"name":"a"}`, want: app.ErrRuntimeProtocol},
		{name: "protocol maps duplicate keys to protocol", decode: decodeProtocolFixture, data: `{"protocol_version":1,"protocol_version":1}`, want: app.ErrRuntimeProtocol},
		{name: "protocol maps oversized arrays to protocol", decode: decodeProtocolFixture, data: `{"protocol_version":1,"name":[` + strings.Repeat("1,", defaultUniqueArrayBound) + `1]}`, want: app.ErrRuntimeProtocol},
		{name: "protocol rejects null tokens", decode: decodeProtocolFixture, data: `{"protocol_version":` + protocol + `,"name":null}`, want: app.ErrRuntimeProtocol},
		{name: "protocol rejects invalid UTF-8", decode: decodeProtocolFixture, data: "{\"protocol_version\":1,\"name\":\"\xff\"}", want: app.ErrRuntimeProtocol},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, tt.decode([]byte(tt.data)), cmpopts.EquateErrors()); diff != "" {
				t.Fatalf("decode error mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRegistryDocumentKeepsLoadContextOnKeyWalkFailure(t *testing.T) {
	t.Parallel()
	err := registryDocument.check([]byte(`{"version":1,"version":1}`))
	if diff := cmp.Diff("load runtime registry: "+domain.ErrInvalid.Error(), err.Error()); diff != "" {
		t.Fatalf("message mismatch (-want +got):\n%s", diff)
	}
}

func decodeControlFixture(data []byte) error {
	var target strictMetadataTarget
	return decodeControlMetadata(data, &target)
}

func decodeRetainedFixture(data []byte) error {
	var target strictMetadataTarget
	return decodeRetainedMetadata(data, &target)
}

func decodeProtocolFixture(data []byte) error {
	var target strictProtocolTarget
	return decodeRuntimeJSON(data, &target)
}

func formatFixture(format strictDocument) func([]byte) error {
	return func(data []byte) error {
		var target strictMetadataTarget
		return format.decode(data, &target)
	}
}

func checkFixture(format strictDocument) func([]byte) error {
	return format.check
}
