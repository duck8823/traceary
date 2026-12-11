# Host quota windows

[日本語](./quota.ja.md)

Traceary can record the quota windows (remaining percentage and next reset time) that Claude Code, Codex, and Antigravity report through their own first-party surfaces. Each host has its own windows and reset times: Claude Code and Codex report a five-hour and a weekly window, while Antigravity buckets do not document a window length. Read the latest snapshot with `traceary report quota`.

## Privacy boundary

- Traceary never reads cookies, tokens, Keychain items, or credential files. Each host keeps its own login.
- Each stored row contains only host, bucket, window kind (`five_hour` / `weekly` / `unclassified`), remaining percentage, reset time, a disabled flag, capture time, and source. Raw payloads, account identifiers, plan type, and email are not stored.
- A malformed or oversized payload is rejected without echoing its contents.

## Sources and window classification

| Host | Source | Windows |
| --- | --- | --- |
| Claude Code | statusline stdin `rate_limits.five_hour` / `rate_limits.seven_day` (`used_percentage`, `resets_at`) ([docs](https://code.claude.com/docs/en/statusline)) | `five_hour` → bucket `five_hour`, kind `five_hour`; `seven_day` → bucket `seven_day`, kind `weekly`. Each window is its own row; a missing window is never substituted by the other. |
| Codex | `codex app-server` JSON-RPC `account/rateLimits/read` | Classified by `windowDurationMins`, never by `primary` / `secondary` position: `10080` → `weekly`, `300` → `five_hour`, any other duration → `unclassified`. The bucket is `<limitId>:<label>` (for example `codex:weekly`, `codex:five_hour`, `codex:1440m`). A window without `windowDurationMins` is skipped. One `limitId` per `rateLimitsByLimitId` key (fallback: `rateLimits`, then `codex`). |
| Antigravity | agy CLI statusline stdin `quota` map ([docs](https://antigravity.google/docs/cli/statusline/)) | The payload has no window length, so every bucket is `unclassified`, one row per bucket ID, with its own reset time. |

Claude Code reports `rate_limits` only for Pro/Max/Ultra subscribers (or behind a gateway with a spend limit), only after the first API response in a session, and drops a window after its reset. Until then, the host is reported as `missing`.

For Antigravity, `remaining_fraction` becomes the percentage. `remaining_amount` has no documented unit, so a bucket that reports only an amount has no percentage and is reported as `partial`. `reset_time` is used when it parses as RFC 3339 and is after the Unix epoch (a zero time such as `0001-01-01T00:00:00Z` is a placeholder); otherwise `reset_in_seconds` is added to the capture time. Bucket IDs may contain letters, digits, and `. _ : / -` (up to 64 bytes). Each bucket is validated on its own: a bucket with an invalid ID or value is not recorded, the other buckets of the same payload still are, and the rejected bucket is reported as a suppressed hook error (an invalid ID is shown by its position, never echoed).

## Enable statusline capture (opt-in)

`traceary hook quota <claude|antigravity>` reads statusline stdin and writes **nothing** to stdout. Do not configure it as your only statusline command. Compose it with your existing renderer, for example in a wrapper script:

```bash
#!/usr/bin/env bash
tee >(traceary hook quota claude >/dev/null 2>&1) |
  "$HOME/.claude/my-statusline.sh"
```

Point Claude Code's `statusLine.command` in `~/.claude/settings.json` at that wrapper. For Antigravity, use `traceary hook quota antigravity` in a wrapper referenced from `~/.gemini/antigravity-cli/settings.json`. Antigravity's existing `traceary hook antigravity statusline` usage capture is separate and still ignores quota. You can chain both commands with two `tee` process substitutions.

Neither `traceary hooks install` nor any other command edits statusline settings. The hook reads stdin to the end before it opens the store, so a slow store never stalls the command it is composed with, and a payload without quota windows never opens the store. Errors are suppressed, so a store problem never breaks the host status line. Set `TRACEARY_HOOK_DEBUG=1` to print suppressed errors to stderr.

## Refresh Codex explicitly

```bash
traceary report quota --refresh-codex --codex-timeout 10s --json
```

`--refresh-codex` starts the host's own `codex app-server` over stdio, sends `initialize`, `initialized`, and `account/rateLimits/read`, and stops the process when the reply arrives or the timeout expires: it closes stdin, waits up to 0.5 seconds for the server to exit, then kills its process group (on macOS and Linux), so a server started through the npm `codex` shim does not outlive the read. Codex authenticates with its own stored login. Traceary discards the server's stderr and decodes only the rate-limit windows. A refresh failure appears as `refresh_error` on the `codex` entry (`timeout`, `spawn_failed`, `protocol_error`, `usage_unavailable`, `request_failed`). The previously stored Codex value and the other hosts are still reported.

## Reading the snapshot

`traceary report quota --json` returns one entry for each host in `hosts`. Each entry lists every stored window in `windows` and names its `binding` window:

```json
{
  "generated_at": "2026-12-11T09:00:00Z",
  "stale_after_seconds": 21600,
  "hosts": [
    {"host": "claude", "status": "current",
     "binding": {"host": "claude", "bucket": "five_hour", "window_kind": "five_hour", "status": "current",
       "remaining_percent": 18, "resets_at": "2026-12-11T11:00:00Z",
       "captured_at": "2026-12-11T08:59:00Z", "age_seconds": 60, "source": "claude_statusline"},
     "windows": [
       {"host": "claude", "bucket": "five_hour", "window_kind": "five_hour", "status": "current",
        "remaining_percent": 18, "resets_at": "2026-12-11T11:00:00Z",
        "captured_at": "2026-12-11T08:59:00Z", "age_seconds": 60, "source": "claude_statusline"},
       {"host": "claude", "bucket": "seven_day", "window_kind": "weekly", "status": "current",
        "remaining_percent": 58.8, "resets_at": "2026-12-14T00:00:00Z",
        "captured_at": "2026-12-11T08:59:00Z", "age_seconds": 60, "source": "claude_statusline"}]},
    {"host": "codex", "status": "missing", "refresh_error": "timeout", "binding": null, "windows": []},
    {"host": "antigravity", "status": "partial", "binding": null, "windows": ["..."]}
  ]
}
```

`binding` is the window that limits the host first: among the `current` windows, the one with the lowest `remaining_percent`; a tie goes to the earliest `resets_at`. Stale, partial, and disabled windows never bind. When no window is `current`, `binding` is `null`, so an unknown value is never shown as the host's remaining quota. The text output lists each host's binding window first (marked `binding`), then its other windows, with a `RESETS_IN` column.

Window `status` values:

- `current`: percentage and reset are both known, the reset is in the future, and the capture is newer than `stale_after_seconds` (6 hours).
- `stale`: the capture is older than 6 hours, or the reset time has passed. The stored value no longer describes the window.
- `partial`: the host did not report a percentage or a reset time. Missing values are `null`, never `0` or `100`.
- `disabled`: the host marked the window disabled.

A host `status` is `missing` when it has no window, the shared window status when all of its windows agree, and `mixed` otherwise. One host failing never hides another.

Gemini CLI is out of scope.

## Storage

Snapshots live in the `quota_snapshots` table (migration `000088`, an additive, constant-time table creation). Each host bucket keeps only its latest row, and each window of a host has its own bucket, so a five-hour and a weekly window are separate rows. An older capture that arrives late never replaces a newer one.

A statusline payload is the host's last API response, so an idle session can report old usage with a fresh capture time. Whether or not idle sessions redraw, a capture replaces the stored row only when it is not older information:

- Within one window (reset times within one minute of each other, to absorb a relative `reset_in_seconds`), the remaining percentage never increases, and a known percentage is never replaced by an unknown one.
- While the stored window is still open, a capture whose window had already reset (or whose reset is unknown) is ignored.
- A later reset time is a new window and replaces the row. An earlier reset that is still in the future means the host moved the reset, and also replaces it.
- An identical value is rewritten at most once a minute, only to refresh `captured_at`. `captured_at` is therefore the last time a host reported the value (at most a minute old while a host keeps redrawing), not the time of the host's API response.
