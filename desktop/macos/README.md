# Traceary Desktop (macOS) — read-only shell

Native SwiftUI shell for Traceary (D1, issue #2430). macOS 26 or later.
It shows History (events and session refinements), Audit (shell command
audits), Memory candidates and Quota (stored host quota windows) from a
local Traceary store. It is read-only:
it records nothing, accepts nothing and migrates nothing. The CLI, hooks and
store work the same whether the Desktop is installed or not.

Status: D1 implementation. The ADR
([desktop runtime observations](../../docs/adr/2026-10-18-desktop-runtime-observations.md))
records the framework decision. The SwiftUI spike measurements are still
pending, and this package does not pass any D0 gate.

## Layout

| Path | Role |
|---|---|
| `Sources/TracearyDesktopCore/` | Testable core: JSON contract decoding, distinct value states, read-only command allowlist, bounded process runner, CLI/store location, browser state model |
| `Sources/TracearyDesktop/` | SwiftUI app: three-pane `NavigationSplitView`, inspector, toolbar, search, settings |
| `Tests/TracearyDesktopCoreTests/` | Swift Testing component tests |
| `Tests/TracearyDesktopCoreTests/Fixtures/` | Immutable synthetic JSON and stderr fixtures (no real transcripts or store contents) |
| `Support/Info.plist` | Bundle metadata (`__VERSION__` comes from the repository `VERSION` file) |
| `scripts/build-app.sh` | Builds the ad-hoc signed `.app` into `build/` (gitignored) |

## How it reads data

The Desktop never opens SQLite. Every read runs the installed `traceary`
executable as a child process with JSON output:

| View | Command |
|---|---|
| History | `traceary list --json --limit 200 --db-path <store>` |
| Audit | `traceary list --json --limit 200 --kind command_executed --db-path <store>` |
| Event / audit detail | `traceary show --json --db-path <store> -- <event-id>` |
| Search (History / Audit) | `traceary search --json --limit 100 [--kind command_executed] --db-path <store> -- <query>` |
| Refinement session detail | `traceary list --json --limit 100 --session-id=<id> --db-path <store>` |
| Memory candidates | `traceary memory inbox list --json --limit 200 --db-path <store>` (search filters these rows locally) |
| Quota | `traceary report quota --json --db-path <store>` (search filters these rows locally) |
| Inspector version | `traceary -v` (does not open the store) |

These are the only command shapes in `ReadOnlyAllowlist`. Each argv is
checked again right before launch, and anything else is refused: writes,
`--follow`, `--fix`, unknown flags, or a missing or out-of-range `--limit`.
`report quota` has no `--limit` (it returns one row per stored host
window); its `--refresh-codex` and `--codex-timeout` flags are refused, and
the statusline capture hook (`traceary hook quota ...`) is a write and is
not allowlisted.
Event IDs are restricted to Traceary's ID characters and passed after `--`.
Session IDs can be any string, as in the CLI (paths, `parent:sub:tool`), so
they are only bounded (non-empty, at most 200 characters, no control
characters) and passed in the joined `--session-id=<id>` form, which the CLI
never reads as a flag.

Every read has these bounds:

- `--limit` is always explicit, at most 500.
- Timeout 5 s. The child gets SIGTERM, then SIGKILL after 0.5 s.
- stdout cap 8 MiB. Above it the child is killed and the partial output is
  thrown away. stderr cap 64 KiB.
- A read is cancelled when the section, selection or search changes, or on
  refresh.
- Nothing polls in the background. Reads happen at launch and on user
  actions only (including the Quota section).
- The child is launched with `Process` and an absolute executable path. No
  shell is involved. It runs in `/` with a fixed minimal environment
  (`HOME`, a system `PATH`, `TRACEARY_LANG=en`, `NO_COLOR=1`, `TMPDIR`).
  Inherited `TRACEARY_*` session and workspace variables are dropped.

### Executable and store location

- CLI: the `TracearyCLIPath` setting. When it is empty, `/opt/homebrew/bin/traceary`
  is tried, then `/usr/local/bin/traceary`. The Desktop never looks the
  CLI up through `PATH` or a login shell.
- Store: the `TracearyDBPath` setting, then `TRACEARY_DB_PATH`, then
  `~/.config/traceary/traceary.db`. This is the same order the CLI uses.
  The resolved path is always passed as `--db-path`.

Both can be set in Settings (⌘,) or for a single launch with
`-TracearyCLIPath /path` and `-TracearyDBPath /path`.

### No store creation

Every `traceary` read command (`list`, `search`, `memory inbox list`,
`doctor`) creates and migrates a store when the path does not exist or
holds a 0-byte file. This was checked against the repository build. So
before any command that opens the store, the Desktop checks that the
resolved path is an existing regular file, opens it read-only, and requires
a non-zero size and the 16-byte SQLite header (`SQLite format 3\0`). A
missing, empty or non-SQLite file gets its own error state ("No Traceary
store", "Store file is empty", "Store file is not a SQLite database") and no
process starts. `NoStoreInitializationTests` proves this with a stand-in CLI
and checks that no `-wal`, `-shm` or `.lock` file appears.

## Quota

The Quota section shows the quota snapshots the CLI already stored from
host-owned sources (#2512): Claude Code and Antigravity statusline capture
(opt-in) and Codex app-server. The Desktop never launches a host CLI and
never refreshes a source; refresh is manual (⌘R or the toolbar button),
and the window subtitle shows when the store was read. Rows re-render once
a minute only to keep the time remaining and the stale / expired states
true; that clock starts no process.

Rows:

- One row per stored window. Claude Code and Codex CLI rows are titled by
  provider. Antigravity buckets are separate rows titled by bucket family:
  "Gemini" for Gemini-model buckets and "Claude / GPT shared" for the
  shared bucket. A bucket whose ID names neither keeps its own ID. Nothing
  is summed across hosts or buckets.
- The window kind is the one the CLI reported: "Weekly window", "5-hour
  window", or "Window length not reported" (Antigravity buckets do not
  document a length). No row is relabeled as another window.
- Each row shows remaining %, next reset (local date-time and time
  remaining) and capture time, or the reason a value is not shown.
- Within a host the weekly window comes first, then the 5-hour window as
  its own row, then unclassified windows.
- "Binding" marks the CLI's binding window for Claude Code and Codex while
  that window is current. It is not shown across Antigravity's separate
  pools.
- Remaining % never rounds a nonzero value to 0 % or a value below 100 to
  100 % ("<1%", ">99%"). An unparseable reset time shows as "Reset time
  invalid", not as unknown.
- A host with no stored window is its own "Not captured" row with how its
  quota gets captured.

States (`QuotaRowState`), each labelled with text and a symbol: current,
partial (remaining not reported or reset time unknown), stale snapshot
(older than the CLI's `stale_after_seconds`), expired (the window reset
since the capture, re-evaluated while the app is open), bucket disabled,
not captured, and an unrecognized status from a newer CLI. A stale,
expired or disabled value is never shown as the current remaining %.

## Distinct states

Each case below is its own enum case. None of them becomes an empty string:

- Values: `TextValue` (missing, empty, redacted, value with inline
  redaction markers), `SentinelValue` (the CLI's `unknown`), `Truncation`
  (complete, truncated with the original size, unknown), `Reported`,
  `Timestamp` (missing, invalid, date) and `ReferenceList` (missing, empty,
  references).
- Audit output: retained text, or "Not retained (metadata only, N bytes)"
  when the CLI reports `output_metadata` for a read-only tool. Such output
  is never shown as empty.
- Lists: loading, empty (complete, or "no match in the first N; later
  items not checked" when a local memory filter ran over a limit-reached
  page), loaded (complete or limit reached), failed.
- Errors: CLI not found or not executable, store missing, not a file,
  empty or not a SQLite database,
  schema newer than the CLI, incompatible store, operator migration
  required, maintenance (upgrade or compaction lease), timeout, output too
  large, record not found, cancelled, launch failed, command failed,
  malformed output, request refused. An error never produces records.

## Validation

Run from `desktop/macos/`. Requires Xcode 27.2 / Swift 6.4 on macOS 26+.

```sh
swift build
swift test
./scripts/build-app.sh
codesign --verify --strict --verbose=2 build/Traceary.app
```

The Makefile has the same steps: `make desktop/test` and `make desktop/app`.
They are not part of `make ci`.

Launch smoke. Always use a throwaway store, never your real one:

```sh
SCRATCH="$(mktemp -d)"
(cd ../.. && go build -o "$SCRATCH/traceary" .)
TRACEARY_DB_PATH="$SCRATCH/traceary.db" "$SCRATCH/traceary" log "smoke note"
build/Traceary.app/Contents/MacOS/TracearyDesktop \
  -TracearyCLIPath "$SCRATCH/traceary" -TracearyDBPath "$SCRATCH/traceary.db"
```

Query outcomes go to the unified log without record content:
`log stream --level info --predicate 'subsystem == "dev.traceary.desktop"'`.

Checks a maintainer still has to do by hand: a real keyboard (⌃⌘S sidebar,
⌃⌘I inspector, ⌘R refresh, arrow-key selection), column resize, selection
and scroll after collapse and restore, VoiceOver, Increase Contrast and
Reduce Transparency, Dark mode, and the behaviour when the CLI is upgraded
while the app is open.

## Signing and sandbox

`build-app.sh` signs the app ad hoc with the hardened runtime. It does
**not** enable App Sandbox. A sandboxed app's child processes inherit its
sandbox, so the installed CLI could not reach the store in
`~/.config/traceary/`. App Sandbox, Developer ID signing and notarization
wait on the daemon IPC boundary (#2471) or another approved design.

## Rollback

Delete the app. Nothing else changes: the CLI, hooks, store and drafts stay
as they are.
