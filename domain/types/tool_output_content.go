package types

import (
	"bytes"
	"crypto/sha256"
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

// omittedToolContent replaces copied content inside a tool response. Bytes and
// SHA256 describe the replaced string as it appeared in the response.
type omittedToolContent struct {
	Bytes   int    `json:"bytes"`
	Omitted string `json:"omitted"`
	SHA256  string `json:"sha256"`
}

// OmitCopiedToolContent replaces images and whole-file copies in a JSON tool
// response with their size and digest. Images are recognised by structure on
// every host; file copies by the fields of a known edit tool. A response that
// is not JSON, or that holds neither, is returned unchanged.
func OmitCopiedToolContent(host Client, toolName string, output string) string {
	fields := copiedFileFieldsByHost[host][strings.TrimSpace(toolName)]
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
	omitted := omitImages(response)
	if object, ok := response.(map[string]any); ok {
		for _, field := range fields {
			omitted = omitString(object, field, omittedFileContent) || omitted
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

func omitImages(value any) bool {
	omitted := false
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			omitted = omitImages(item) || omitted
		}
	case map[string]any:
		// Codex labels some images application/octet-stream, so the field name
		// decides, not the media type.
		if url, ok := typed["image_url"].(string); ok && isBase64DataURL(url) {
			omitted = omitString(typed, "image_url", omittedImageContent)
		}
		if isImageMediaType(typed["media_type"]) || isImageMediaType(typed["mimeType"]) {
			omitted = omitString(typed, "data", omittedImageContent) || omitted
		}
		for _, item := range typed {
			omitted = omitImages(item) || omitted
		}
	}
	return omitted
}

func isBase64DataURL(url string) bool {
	header, _, found := strings.Cut(url, ",")
	return found && strings.HasPrefix(header, "data:") && strings.HasSuffix(header, ";base64")
}

func isImageMediaType(value any) bool {
	mediaType, ok := value.(string)
	return ok && strings.HasPrefix(mediaType, "image/")
}

func omitString(object map[string]any, field string, kind string) bool {
	content, ok := object[field].(string)
	if !ok || content == "" {
		return false
	}
	digest := sha256.Sum256([]byte(content))
	object[field] = omittedToolContent{
		Bytes: len(content), Omitted: kind, SHA256: hex.EncodeToString(digest[:]),
	}
	return true
}
