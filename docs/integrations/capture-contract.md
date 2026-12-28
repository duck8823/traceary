# Capture contract

[日本語](./capture-contract.ja.md)

Traceary records command and tool executions as `command_executed` events plus a `command_audits` row. This document is the operator-facing contract for **what is stored**.

## Classes

| Class | What is stored | Who |
| --- | --- | --- |
| Full capture | `command_text`, `input_text`, and `output_text` (each bounded by `audit.max_input_bytes` / `audit.max_output_bytes`, then redacted) | Mutating tools, shell, MCP (`mcp__*`), unrecognised tools, the manual `traceary audit` command, and **failed or denied** read-only tools |
| Metadata only | `command_text` and `input_text` as today; `output_text` empty; `output_metadata` JSON with access facts | Successful classified read / list / grep (and Claude `WebFetch`) |
| Full capture without copies | As full capture, but images and whole-file copies inside `output_text` are replaced by their size and digest | Any successful tool that returns an image; successful Claude `Edit` / `Write` |

There is no opt-in switch that restores full capture for read-only tools. `audit.max_output_bytes` does **not** apply to successful metadata-only rows: the row stores no output text. The metadata `truncated` flag still reports whether the redacted response **would have** exceeded the configured cap.

## Metadata JSON

```json
{"bytes":12345,"capture":"metadata_only","paths":["README.md"],"sha256":"…","truncated":false}
```

- `paths`: access targets taken from the tool input (at most 8, each at most 512 bytes). Omitted when empty.
- `bytes`: `len` of the **redacted** response.
- `sha256`: lower-case hex digest of that same redacted text (never of the pre-redaction secret).
- `truncated`: the full redacted response exceeded the configured cap.
- `output_original_bytes` on the row stays `0` for metadata-only captures. Size lives in `output_metadata.bytes`.

`show` prints the metadata instead of an empty `OUTPUT:` body. `list` text mode never rendered audit output; `list --json` stays an event envelope (no `command_audit` object). `show --json` carries `output_metadata` and keeps `"output": ""`.

## Copied images and files

An audit records what a tool did, not a second copy of an image or a file. In a successful JSON response, these strings are replaced before the output cap is applied:

| Content | Recognised by | Hosts |
| --- | --- | --- |
| Image | `image_url` holding a base64 `data:` URL, or base64 `data` / `blob` beside a `media_type` / `mimeType` starting with `image/` | All |
| Whole-file copy | `originalFile` (`Edit`), `content` and `originalFile` (`Write`) | Claude |

```json
{"bytes":123456,"omitted":"image","sha256":"…"}
```

`omitted` is `image` or `file`. `bytes` and `sha256` describe the replaced string after redaction; an image is measured in its base64 form. Everything else in the response stays: text next to a screenshot, the path, the patch, and the edited strings. The path of an image tool stays in `input_text`, and so does the text passed to `Write`. `output_truncated` is set only when the remaining text still exceeds the cap.

`sha256` is also absent when JSON escapes hid a value from redaction.

Redaction can leave a response invalid as JSON. The copies are then replaced before redaction: `sha256` is absent and `bytes` is the size before redaction. If the response also has unsorted keys, it is redacted but keeps the copy.

Failed calls, responses that are not a single JSON value, and image data printed by a shell command are not changed.

## Per-host read-only table

Classification is an exact, case-sensitive match on `(host, tool_name)` in `domain/types/tool_access.go`. Unknown host or unknown tool keeps full capture. Do not treat this table as a second source of truth.

| Host | Read-only tools | Notes |
| --- | --- | --- |
| Claude | `Read`, `NotebookRead`, `Grep`, `Glob`, `WebFetch` | Verified. `WebSearch`, `Bash` and `mcp__*` stay full, and so do `Edit`/`Write` apart from file copies. |
| Grok | `read_file`, `grep`, `list_dir` | Confirmed from a 30-day operator-store aggregate. Path key for `read_file` is `target_file`. |
| Kimi | `Read`, `Grep`, `Glob`, `ReadMediaFile` | Confirmed from the same aggregate. Kimi `Read` often uses `path`, not `file_path`. |
| Gemini | `read_file`, `read_many_files`, `list_directory`, `glob`, `search_file_content` | Classified for forward compatibility. Current `AfterTool` matcher is `run_shell_command` only, so these names never reach the audit hook today. |
| Codex | *(none)* | 30-day aggregates showed shell-like commands only (`read`/`grep`/`ls` as argv, not host tools). Guessing a Codex read-tool name would drop shell output. |
| Antigravity | *(none)* | The hook synthesises `run_command` only; that stays full capture. |

Failed / denied read-only calls keep full capture (bounded by `audit.max_output_bytes`). MCP tools keep full capture apart from images (Traceary's own read MCP tools are already skipped entirely by hook suppression).

## Historical rows

Existing `output_text` is never rewritten or purged. Older binaries ignore the nullable `output_metadata` column. Archive v1 segments cannot carry the column; archived metadata-only rows lose the access facts. Bundle export/import does carry the field.

## Search

New metadata-only rows are not full-text searchable by file contents (the contents remain on disk). `command_text` and `input_text` still index the tool name and the path.
