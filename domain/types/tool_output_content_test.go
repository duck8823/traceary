package types_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/domain/types"
)

func omittedJSON(kind, content string) string {
	digest := sha256.Sum256([]byte(content))
	return fmt.Sprintf(`{"bytes":%d,"omitted":%q,"sha256":%q}`, len(content), kind, hex.EncodeToString(digest[:]))
}

func TestOmitCopiedToolContent(t *testing.T) {
	t.Parallel()
	const octetURL = "data:application/octet-stream;base64,iVBORw0KGgo="
	tests := []struct {
		name   string
		host   types.Client
		tool   string
		output string
		want   string
	}{
		{
			name: "codex image without an image media type", host: "codex", tool: "view_image",
			output: `[{"detail":"original","image_url":"` + octetURL + `","type":"input_image"}]`,
			want:   `[{"detail":"original","image_url":` + omittedJSON("image", octetURL) + `,"type":"input_image"}]`,
		},
		{
			name: "browser screenshot keeps the text beside it", host: "claude", tool: "mcp__browser__computer",
			output: `[{"text":"<b>done</b>","type":"text"},{"source":{"data":"aGk=","media_type":"image/jpeg","type":"base64"},"type":"image"}]`,
			want:   `[{"text":"<b>done</b>","type":"text"},{"source":{"data":` + omittedJSON("image", "aGk=") + `,"media_type":"image/jpeg","type":"base64"},"type":"image"}]`,
		},
		{
			name: "MCP image block", host: "gemini", tool: "any",
			output: `{"content":[{"data":"aGk=","mimeType":"image/png","type":"image"}],"id":12345678901234567890}`,
			want:   `{"content":[{"data":` + omittedJSON("image", "aGk=") + `,"mimeType":"image/png","type":"image"}],"id":12345678901234567890}`,
		},
		{
			name: "write drops both file copies", host: "claude", tool: "Write",
			output: `{"content":"new","filePath":"a.go","originalFile":"old","structuredPatch":[{"lines":["-old","+new"]}]}`,
			want: `{"content":` + omittedJSON("file", "new") + `,"filePath":"a.go","originalFile":` + omittedJSON("file", "old") +
				`,"structuredPatch":[{"lines":["-old","+new"]}]}`,
		},
		{
			name: "edit keeps the edited strings", host: "claude", tool: "Edit",
			output: `{"filePath":"a.go","newString":"new","oldString":"old","originalFile":"old"}`,
			want:   `{"filePath":"a.go","newString":"new","oldString":"old","originalFile":` + omittedJSON("file", "old") + `}`,
		},
		{
			name: "new file has no original", host: "claude", tool: "Edit",
			output: `{"filePath":"a.go", "originalFile":null}`,
			want:   `{"filePath":"a.go", "originalFile":null}`,
		},
		{
			name: "remote image link is not image data", host: "codex", tool: "view_image",
			output: `[{"image_url":"https://example.com/a.png"}]`,
			want:   `[{"image_url":"https://example.com/a.png"}]`,
		},
		{
			name: "attachment described without data", host: "claude", tool: "mail",
			output: `{"attachments":[{"mimeType":"image/png","name":"a.png"}]}`,
			want:   `{"attachments":[{"mimeType":"image/png","name":"a.png"}]}`,
		},
		{
			name: "same field on another host is not a file copy", host: "codex", tool: "Write",
			output: `{"content":"new"}`,
			want:   `{"content":"new"}`,
		},
		{
			name: "shell text that mentions an image is untouched", host: "claude", tool: "Bash",
			output: `"image_url": data:image/png;base64,aGk=`,
			want:   `"image_url": data:image/png;base64,aGk=`,
		},
		{
			name: "embedded MCP resource", host: "codex", tool: "mcp__browser__shot",
			output: `{"content":[{"resource":{"blob":"aGk=","mimeType":"image/gif","uri":"file:///shot.gif"},"type":"resource"}]}`,
			want:   `{"content":[{"resource":{"blob":` + omittedJSON("image", "aGk=") + `,"mimeType":"image/gif","uri":"file:///shot.gif"},"type":"resource"}]}`,
		},
		{
			name: "text beside an image media type is not image data", host: "codex", tool: "mcp__browser__shot",
			output: `{"data":"Screenshot saved to /tmp/shot.png","mimeType":"image/png"}`,
			want:   `{"data":"Screenshot saved to /tmp/shot.png","mimeType":"image/png"}`,
		},
		{
			name: "image JSON printed by a shell command is untouched", host: "codex", tool: "Bash",
			output: `{"image_url":"` + octetURL + `"}`,
			want:   `{"image_url":"` + octetURL + `"}`,
		},
		{
			name: "manual audit without a host is untouched", host: "", tool: "",
			output: `{"image_url":"` + octetURL + `"}`,
			want:   `{"image_url":"` + octetURL + `"}`,
		},
		{
			name: "several JSON values are untouched", host: "claude", tool: "mcp__any__tool",
			output: `{"data":"aGk=","mimeType":"image/png"} {"a":1}`,
			want:   `{"data":"aGk=","mimeType":"image/png"} {"a":1}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, types.OmitCopiedToolContent(tt.host, tt.tool, tt.output, func(value string) string { return value })); diff != "" {
				t.Fatalf("OmitCopiedToolContent() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
