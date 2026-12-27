package types

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
)

const (
	omittedImageContent = "image"
	omittedFileContent  = "file"
)

// copiedFileFieldsByHost names the top-level response fields in which an edit
// tool echoes a whole file. The patch, the path and the edited strings are the
// record of the change and are never listed here.
var copiedFileFieldsByHost = map[Client]map[string][]string{
	Client("claude"): {
		"Edit":  {"originalFile"},
		"Write": {"content", "originalFile"},
	},
}

// shellToolNames are the lower-case names hosts give their shell tool. What a
// command prints is its own record, even when it happens to be image JSON.
var shellToolNames = map[string]struct{}{
	"bash": {}, "shell": {}, "exec_command": {}, "run_command": {},
	"run_shell_command": {}, "run_terminal_command": {},
}

// omittedToolContent replaces copied content inside a tool response. SHA256 is
// absent when it could depend on a secret.
type omittedToolContent struct {
	Bytes   int    `json:"bytes"`
	Omitted string `json:"omitted"`
	SHA256  string `json:"sha256,omitempty"`
}

// OmitCopiedToolContent redacts a tool response and replaces images and
// whole-file copies in it with their size and digest. Images are recognised by
// structure on every host; file copies by the fields of a known edit tool. A
// response that is not JSON, or that holds neither, is only redacted, and so is
// the output of a shell tool or of an audit without a host.
//
// JSON escapes can hide a secret from redaction, so decoded content that would
// still be redacted gets no digest.
//
// Redaction can leave the response invalid as JSON. The copies are then removed
// from the original response first, without a digest because it could depend on
// a secret, and the rest is redacted. That needs the original key order to be
// the encoded one: moving a key could move a secret out of a redacted range.
func OmitCopiedToolContent(host Client, toolName string, output string, redact func(string) string) string {
	redacted := redact(output)
	toolName = strings.TrimSpace(toolName)
	if _, shell := shellToolNames[strings.ToLower(toolName)]; shell || host == "" {
		return redacted
	}
	fields := copiedFileFieldsByHost[host][toolName]
	if len(fields) == 0 && !mayHoldImage(output) {
		return redacted
	}
	if response, ok := decodeToolResponse(redacted); ok {
		if !omitCopies(response, fields, func(content string) bool { return redact(content) == content }) {
			return redacted
		}
		if encoded, ok := encodeToolResponse(response, false); ok {
			return encoded
		}
		return redacted
	}
	response, ok := decodeToolResponse(output)
	if !ok {
		return redacted
	}
	if original, ok := encodeToolResponse(response, true); !ok || original != output {
		return redacted
	}
	if !omitCopies(response, fields, func(string) bool { return false }) {
		return redacted
	}
	if encoded, ok := encodeToolResponse(response, true); ok {
		return redact(encoded)
	}
	return redacted
}

func decodeToolResponse(output string) (any, bool) {
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.UseNumber()
	var response any
	if err := decoder.Decode(&response); err != nil {
		return nil, false
	}
	_, err := decoder.Token()
	return response, err == io.EOF
}

func encodeToolResponse(response any, escapeHTML bool) (string, bool) {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(escapeHTML)
	if err := encoder.Encode(response); err != nil {
		return "", false
	}
	return strings.TrimSuffix(encoded.String(), "\n"), true
}

func omitCopies(response any, fields []string, mayDigest func(string) bool) bool {
	omitted := omitImages(response, mayDigest)
	if object, ok := response.(map[string]any); ok {
		for _, field := range fields {
			omitted = omitString(object, field, omittedFileContent, mayDigest) || omitted
		}
	}
	return omitted
}

// mayHoldImage avoids decoding the many responses that cannot match.
func mayHoldImage(output string) bool {
	return strings.Contains(output, `"image_url"`) || strings.Contains(output, `"image/`)
}

func omitImages(value any, mayDigest func(string) bool) bool {
	omitted := false
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			omitted = omitImages(item, mayDigest) || omitted
		}
	case map[string]any:
		// Codex labels some images application/octet-stream, so the field name
		// decides, not the media type.
		if url, ok := typed["image_url"].(string); ok && isBase64DataURL(url) {
			omitted = omitString(typed, "image_url", omittedImageContent, mayDigest)
		}
		if isImageMediaType(typed["media_type"]) || isImageMediaType(typed["mimeType"]) {
			// MCP image blocks use data, embedded MCP resources use blob.
			for _, field := range []string{"data", "blob"} {
				if content, ok := typed[field].(string); ok && isBase64(content) {
					omitted = omitString(typed, field, omittedImageContent, mayDigest) || omitted
				}
			}
		}
		for _, item := range typed {
			omitted = omitImages(item, mayDigest) || omitted
		}
	}
	return omitted
}

func isBase64DataURL(url string) bool {
	header, _, found := strings.Cut(url, ",")
	return found && strings.HasPrefix(header, "data:") && strings.HasSuffix(header, ";base64")
}

func isBase64(content string) bool {
	if _, err := base64.StdEncoding.DecodeString(content); err == nil {
		return true
	}
	_, err := base64.RawStdEncoding.DecodeString(content)
	return err == nil
}

func isImageMediaType(value any) bool {
	mediaType, ok := value.(string)
	return ok && strings.HasPrefix(mediaType, "image/")
}

func omitString(object map[string]any, field string, kind string, mayDigest func(string) bool) bool {
	content, ok := object[field].(string)
	if !ok || content == "" {
		return false
	}
	replacement := omittedToolContent{Bytes: len(content), Omitted: kind}
	if mayDigest(content) {
		sum := sha256.Sum256([]byte(content))
		replacement.SHA256 = hex.EncodeToString(sum[:])
	}
	object[field] = replacement
	return true
}
