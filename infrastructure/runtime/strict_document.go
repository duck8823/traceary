package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"

	domain "github.com/duck8823/traceary/domain/runtime"
)

// strictDocument describes how one persisted or wire JSON document is
// admitted: valid UTF-8, unique lower-case object keys within a bounded
// shape, an optional version header, optionally no JSON null tokens, and
// exactly one document decoded with unknown fields rejected.
//
// Each format keeps its own error classification; the helper only removes
// the duplicated step ordering.
type strictDocument struct {
	// maxArray bounds every array during the duplicate-key walk.
	maxArray int
	// invalid classifies malformed UTF-8, a missing or malformed version
	// header, JSON null tokens and strict decode failures.
	invalid error
	// unsupported classifies a well-formed version that accepts rejects.
	unsupported error
	// uniqueErr maps a duplicate-key walk failure. Nil passes the walk's own
	// classification (domain.ErrInvalid or domain.ErrLimit) through.
	uniqueErr func(error) error
	// version reads the version header. Nil skips version discrimination.
	version func([]byte) *int
	// accepts reports whether a decoded version is supported.
	accepts func(int) bool
	// rejectNull refuses any JSON null token before the struct decode, so a
	// null cannot silently become a zero value.
	rejectNull bool
}

// defaultUniqueArrayBound is the registry-derived per-array bound used by
// formats without a larger schema bound.
const defaultUniqueArrayBound = domain.MaxWorktrees + domain.MaxProjects

// documentVersion reads the persisted metadata "version" header.
func documentVersion(data []byte) *int {
	var header struct {
		Version *int `json:"version"`
	}
	if json.Unmarshal(data, &header) != nil {
		return nil
	}
	return header.Version
}

// protocolVersion reads the runtime wire "protocol_version" header.
func protocolVersion(data []byte) *int {
	var header struct {
		Version *int `json:"protocol_version"`
	}
	if json.Unmarshal(data, &header) != nil {
		return nil
	}
	return header.Version
}

// acceptVersions returns an accepts predicate for an explicit version set.
func acceptVersions(versions ...int) func(int) bool {
	return func(v int) bool {
		for _, accepted := range versions {
			if v == accepted {
				return true
			}
		}
		return false
	}
}

// acceptVersionRange returns an accepts predicate for [low, high].
func acceptVersionRange(low, high int) func(int) bool {
	return func(v int) bool { return v >= low && v <= high }
}

// check applies the UTF-8, duplicate-key and version steps without decoding
// into a target, for formats that decode the body themselves.
func (f strictDocument) check(data []byte) error {
	if !utf8.Valid(data) {
		return f.invalid
	}
	if err := uniqueJSONValueBounded(json.NewDecoder(bytes.NewReader(data)), 0, f.maxArray); err != nil {
		if f.uniqueErr != nil {
			return f.uniqueErr(err)
		}
		return err
	}
	if f.version == nil {
		return nil
	}
	// Discriminate a well-formed version before applying version-specific
	// required/unknown field constraints.
	version := f.version(data)
	if version == nil {
		return f.invalid
	}
	if !f.accepts(*version) {
		return f.unsupported
	}
	return nil
}

// decode runs check, the optional null-token scan and a single strict decode
// of data into target.
func (f strictDocument) decode(data []byte, target any) error {
	if err := f.check(data); err != nil {
		return err
	}
	if f.rejectNull {
		tokens := json.NewDecoder(bytes.NewReader(data))
		for {
			token, err := tokens.Token()
			if err == io.EOF {
				break
			}
			if err != nil || token == nil {
				return f.invalid
			}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) {
		return f.invalid
	}
	return nil
}
