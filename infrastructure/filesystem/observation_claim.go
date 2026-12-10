package filesystem

import (
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"
)

// claimPayloadAdmissible bounds optional hook-claim parsing before any decode.
func claimPayloadAdmissible(payload string, limit int) bool {
	return len(payload) <= limit && utf8.ValidString(payload)
}

// claimField matches a top-level key against a host contract's exact claim
// field names. selected reports a case-folded match; exact is false when the
// key is only a case-folded alias, which every host rejects. Contract field
// names are distinct under case folding, so the first match decides.
func claimField(key string, fields []string) (selected, exact bool) {
	for _, name := range fields {
		if strings.EqualFold(key, name) {
			return true, key == name
		}
	}
	return false, false
}

// claimDocumentEnded reports that nothing follows the closed claim object.
func claimDocumentEnded(decoder *json.Decoder) bool {
	_, err := decoder.Token()
	return err == io.EOF
}

// claimObjectClosed consumes the closing brace of the top-level claim object
// and requires the payload to end there.
func claimObjectClosed(decoder *json.Decoder) bool {
	end, err := decoder.Token()
	return err == nil && end == json.Delim('}') && claimDocumentEnded(decoder)
}
