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

// omittedToolContent replaces copied content inside a tool response. Bytes and
// SHA256 describe the replaced string after redaction.
type omittedToolContent struct {
	Bytes   int    `json:"bytes"`
	Omitted string `json:"omitted"`
	SHA256  string `json:"sha256"`
}

// OmitCopiedToolContent replaces images and whole-file copies in a JSON tool
// response with their size and digest. Images are recognised by structure on
// every host; file copies by the fields of a known edit tool. A response that
// is not JSON, or that holds neither, is returned unchanged, and so is the
// output of a shell tool or of an audit without a host.
//
// output must not be redacted yet, because redaction can leave it invalid as
// JSON. redact is applied to each replaced string before it is digested, so a
// digest never depends on a redacted secret. The caller redacts the result.
func OmitCopiedToolContent(host Client, toolName string, output string, redact func(string) string) string {
	toolName = strings.TrimSpace(toolName)
	if _, shell := shellToolNames[strings.ToLower(toolName)]; shell || host == "" {
		return output
	}
	fields := copiedFileFieldsByHost[host][toolName]
	if len(fields) == 0 && !mayHoldImage(output) {
		return output
	}
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.UseNumber()
	var response any
	if err := decoder.Decode(&response); err != nil {
		return output
	}
	if _, err := decoder.Token(); err != io.EOF {
		return output
	}
	omitted := omitImages(response, redact)
	if object, ok := response.(map[string]any); ok {
		for _, field := range fields {
			omitted = omitString(object, field, omittedFileContent, redact) || omitted
		}
	}
	if !omitted {
		return output
	}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(response); err != nil {
		return output
	}
	return strings.TrimSuffix(encoded.String(), "\n")
}

// mayHoldImage avoids decoding the many responses that cannot match.
func mayHoldImage(output string) bool {
	return strings.Contains(output, `"image_url"`) || strings.Contains(output, `"image/`)
}

func omitImages(value any, redact func(string) string) bool {
	omitted := false
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			omitted = omitImages(item, redact) || omitted
		}
	case map[string]any:
		// Codex labels some images application/octet-stream, so the field name
		// decides, not the media type.
		if url, ok := typed["image_url"].(string); ok && isBase64DataURL(url) {
			omitted = omitString(typed, "image_url", omittedImageContent, redact)
		}
		if isImageMediaType(typed["media_type"]) || isImageMediaType(typed["mimeType"]) {
			// MCP image blocks use data, embedded MCP resources use blob.
			for _, field := range []string{"data", "blob"} {
				if content, ok := typed[field].(string); ok && isBase64(content) {
					omitted = omitString(typed, field, omittedImageContent, redact) || omitted
				}
			}
		}
		for _, item := range typed {
			omitted = omitImages(item, redact) || omitted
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

func omitString(object map[string]any, field string, kind string, redact func(string) string) bool {
	content, ok := object[field].(string)
	if !ok || content == "" {
		return false
	}
	content = redact(content)
	digest := sha256.Sum256([]byte(content))
	object[field] = omittedToolContent{
		Bytes: len(content), Omitted: kind, SHA256: hex.EncodeToString(digest[:]),
	}
	return true
}
