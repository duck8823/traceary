# Weekly quota capture

[日本語](./weekly-quota.ja.md)

Traceary can record the weekly quota (remaining percentage and next reset time) that Claude Code, Codex, and Antigravity report through their own first-party surfaces. Read the latest snapshot with `traceary report quota`.

## Privacy boundary

- Traceary never reads cookies, tokens, Keychain items, or credential files. Each host keeps its own login.
- Each stored row contains only host, bucket, window kind (`weekly` / `unclassified`), remaining percentage, reset time, a disabled flag, capture time, and source. Raw payloads, account identifiers, plan type, and email are not stored.
- A malformed or oversized payload is rejected without echoing its contents.

## Sources

| Host | Source | Weekly window |
| --- | --- | --- |
| Claude Code | statusline stdin `rate_limits.seven_day.used_percentage` / `resets_at` ([docs](https://code.claude.com/docs/en/statusline)) | `seven_day` only. `five_hour` is ignored and never substituted. |
| Codex | `codex app-server` JSON-RPC `account/rateLimits/read` | A window whose `windowDurationMins` is `10080`, from `primary` or `secondary`. Position is not used. One row per `rateLimitsByLimitId` key (fallback: `rateLimits`). |
| Antigravity | agy CLI statusline stdin `quota` map ([docs](https://antigravity.google/docs/cli/statusline/)) | The payload has no window duration. A bucket is weekly only when its ID contains a `weekly` token (for example `gemini-weekly`). Other buckets, including the undocumented Claude/GPT shared bucket, are kept as separate `unclassified` rows and are not shown as weekly. |

Claude Code reports `rate_limits` only for Pro/Max/Ultra subscribers (or behind a gateway with a spend limit), only after the first API response in a session, and drops a window after its reset. Until then, the host is reported as `missing`.

For Antigravity, `remaining_fraction` becomes the percentage. `remaining_amount` has no documented unit, so a bucket that reports only an amount has no percentage and is reported as `partial`. `reset_time` is used when it parses as RFC 3339; otherwise `reset_in_seconds` is added to the capture time.

## Enable statusline capture (opt-in)

`traceary hook quota <claude|antigravity>` reads statusline stdin and writes **nothing** to stdout. Do not configure it as your only statusline command. Compose it with your existing renderer, for example in a wrapper script:

```bash
#!/usr/bin/env bash
tee >(traceary hook quota claude >/dev/null 2>&1) |
  "$HOME/.claude/my-statusline.sh"
```

Point Claude Code's `statusLine.command` in `~/.claude/settings.json` at that wrapper. For Antigravity, use `traceary hook quota antigravity` in a wrapper referenced from `~/.gemini/antigravity-cli/settings.json`. Antigravity's existing `traceary hook antigravity statusline` usage capture is separate and still ignores quota. You can chain both commands with two `tee` process substitutions.

Neither `traceary hooks install` nor any other command edits statusline settings. Errors are suppressed, so a store problem never breaks the host status line. Set `TRACEARY_HOOK_DEBUG=1` to print suppressed errors to stderr.

## Refresh Codex explicitly

```bash
traceary report quota --refresh-codex --codex-timeout 10s --json
```

`--refresh-codex` starts the host's own `codex app-server` over stdio, sends `initialize`, `initialized`, and `account/rateLimits/read`, and stops the process when the reply arrives or the timeout expires. Codex authenticates with its own stored login. Traceary discards the server's stderr and decodes only the rate-limit windows. A refresh failure appears as `refresh_error` on the `codex` entry (`timeout`, `spawn_failed`, `protocol_error`, `usage_unavailable`, `request_failed`). The previously stored Codex value and the other hosts are still reported.

## Reading the snapshot

`traceary report quota --json` returns one entry for each host in `hosts`, plus an `unclassified` list:

```json
{
  "generated_at": "2026-12-11T09:00:00Z",
  "stale_after_seconds": 21600,
  "hosts": [
    {"host": "claude", "status": "current", "buckets": [
      {"host": "claude", "bucket": "seven_day", "window": "weekly", "status": "current",
       "remaining_percent": 58.8, "resets_at": "2026-12-14T00:00:00Z",
       "captured_at": "2026-12-11T08:59:00Z", "age_seconds": 60, "source": "claude_statusline"}]},
    {"host": "codex", "status": "missing", "refresh_error": "timeout", "buckets": []},
    {"host": "antigravity", "status": "partial", "buckets": ["..."]}
  ],
  "unclassified": []
}
```

Bucket `status` values:

- `current`: percentage and reset are both known, the reset is in the future, and the capture is newer than `stale_after_seconds` (6 hours).
- `stale`: the capture is older than 6 hours, or the reset time has passed. The stored value no longer describes the window.
- `partial`: the host did not report a percentage or a reset time. Missing values are `null`, never `0` or `100`.
- `disabled`: the host marked the bucket disabled.

A host `status` is `missing` when it has no weekly bucket, the shared bucket status when all of its buckets agree, and `mixed` otherwise. One host failing never hides another.

Gemini CLI is out of scope.

## Storage

Snapshots live in the `quota_snapshots` table (migration `000088`, an additive, constant-time table creation). Each host bucket keeps only its latest row. An older capture that arrives late never replaces a newer one.
