# Host Hook Coverage

[日本語](./host-coverage.ja.md)

This page tracks, per host AI agent, which Traceary [lifecycle events](./lifecycle-events.md) are wired to a real hook today, which hooks the host exposes but Traceary does not yet wire, and which are not supported by the host at all.

Legend:

- `●` wired in the packaged Traceary integration today
- `○` available in the host but not wired by Traceary yet
- `✕` not exposed by this host

### Status semantics

The statuses describe **Traceary's wiring state**, not the host's capability:

- **wired** — the packaged Traceary integration captures this lifecycle event today. By convention, wired cells are backed by a live-verified host contract (payload probed, fixtures committed), though the matrix itself only asserts the wiring. Wired events are the ones you can expect in the Traceary DB for that host; see `traceary list --kind <event>` in the Verification column.
- **available** — the host exposes a hook or signal for this event, but Traceary does not wire it (yet). This is **not** a capture claim: the event will not appear in the Traceary DB for that host. Examples: Grok `SessionEnd` (documented but not emitted in probes), Kimi `SessionEnd` (documented and still declared by the plugin, but not dispatched by 0.38.0 `-p`), Kimi `PreCompact`/`PostCompact` before v0.29.0.
- **unsupported** — the host does not expose a usable signal for this event (e.g. Codex/Antigravity session end; they end via `traceary session end` or stale GC instead).

Relationship to the machine-readable [host contract](./host-contract.json): contract events classified `supported` / `best_effort` with live fixtures back the **wired** cells; events the host documents or emits but Traceary does not wire (contract `unavailable` with a host-side signal, e.g. Grok `SessionEnd`) back the **available** cells; events with no usable host signal back the **unsupported** cells. The matrix itself lives in `application/hostcoverage/matrix.json` and this table is generated from it — do not edit the generated block below.

**Last verified: 2026-08-21 (Kimi Code 0.38.0 isolated `-p` probe on a throwaway store with plugin 0.46.0: `session_started`/`prompt`/`transcript` were recorded, but the host never dispatched SessionEnd, so the Kimi `session_ended` cell moves to `available` — last live capture 0.27.0. Grok Build 1.0.5 isolated `-p` with user-level `~/.grok/hooks/traceary.json` (#2252) recorded `session_started`/`prompt`/`command_executed`/`transcript` on a throwaway store; the plugin remains listing-only. Compact and SessionEnd stay `available`. Gemini CLI v0.46.0 dogfood `-p` probe on a throwaway store: the host account was rejected with `IneligibleTierError` (Gemini Code Assist for individuals ended) and only `session_started`/`session_ended` were recorded, so the Gemini `prompt` cell stays `wired` with an ineligible-tier caveat — the wiring is intact, and per-account eligibility is reported by the doctor `gemini-host-eligibility` check. Previously: Kimi Code 0.27.0 live hook probe and integration (#1393); Grok Build 0.2.101 re-probe for unobserved hooks + 0.2.99 fixtures; Antigravity CLI 1.1.1 and the current official hook contract; Gemini CLI re-verified 2026-06-10 against 0.43.0).** Refresh this page when bumping Traceary integration packages or when a host CLI release changes its hook surface.

> **v0.21.1 note:** Gemini CLI hook coverage in this matrix is **legacy compatibility only**. Gemini CLI is the legacy Google AI agent host; Antigravity (`/Applications/Antigravity.app`) is the active successor. As of **v0.21.1, Antigravity is a supported hook client** with a packaged plugin against the documented public hook surface (`integrations/antigravity-plugin/`). See the [Antigravity hooks and plugin guide](../integrations/antigravity.md).

## Lifecycle event → host hook matrix

<!-- host-coverage-matrix:begin -->
<!-- DO NOT EDIT: generated from application/hostcoverage/matrix.json via `go run ./cmd/repo-tooling docs generate-host-coverage`. -->
| Traceary lifecycle event | Claude Code (`claude-plugin`) | Codex CLI 0.145.0 (`plugins/traceary`) | Gemini CLI (`gemini-extension`) | Antigravity (`antigravity-plugin`) | Kimi Code 0.38.0 (`kimi-plugin`) | Grok Build 1.0.5 | Muse Code 1.0.3 (`muse-plugin`) | Verification |
|---|---|---|---|---|---|---|---|---|
| `session_started` | ● `SessionStart` | ● `SessionStart` | ● `SessionStart` | ● `PreInvocation` (idempotent, keyed by `conversationId`; Antigravity has no `SessionStart`) | ● `SessionStart` (`source` = startup|resume; resume re-fires with the same session_id, recorded idempotently) | ● `SessionStart` via user-level `~/.grok/hooks/traceary.json` on Grok Build 1.0.5 (isolated `-p` throwaway store, 2026-08-21, #2252). The native plugin remains listing-only (`hookType=file`). | ● `SessionStart` to `traceary hook muse session-start` | `traceary list --kind session_started --limit 5` |
| `prompt` | ● `UserPromptSubmit` | ● `UserPromptSubmit` | ● `BeforeAgent` — wired, but gated by account eligibility: on an account rejected with `IneligibleTierError` (Gemini Code Assist for individuals ended), `-p` aborts after `SessionStart` and no prompt is recorded (dogfood probe 2026-08-21); verify per-host with `traceary doctor --client gemini` (`gemini-host-eligibility`) | ● `Stop` (no direct prompt field; recovered from the latest `USER_INPUT` / `USER_EXPLICIT` row at `transcriptPath`) | ● `UserPromptSubmit` (`prompt` content-block array flattened to text) | ● `UserPromptSubmit` via user-level command hooks on Grok Build 1.0.5 (isolated `-p`, 2026-08-21, #2252) | ● `UserPromptSubmit` to `traceary hook muse user-prompt-submit` | `traceary list --kind prompt --limit 5` |
| `command_executed` | ● `PostToolUse` + `PostToolUseFailure` (Bash, `mcp__.*`, built-in tool matcher) | ● `PostToolUse` | ● `AfterTool` | ● `PreToolUse` + `PostToolUse` (`run_command`; command args paired across the two events by `conversationId + stepIdx`) | ● `PostToolUse` (`tool_output` string) + `PostToolUseFailure` (`error` object flattened; `PreToolUse` is validation-only) | ● `PostToolUse` via user-level command hooks on Grok Build 1.0.5 (isolated `-p` that ran `true`, 2026-08-21, #2252) | ○ `PostToolUse` + `PostToolUseFailure` declared in integrations/muse-plugin/hooks/hooks.json but no live tool-dispatch capture probe; not a wired claim | `traceary list --kind command_executed --limit 5` |
| `transcript` | ● `Stop` | ● `Stop` (`last_assistant_message`) | ● `AfterAgent` | ● `Stop` (`transcriptPath`, best-effort lenient JSONL scan) | ● `Stop` (best-effort: `session_index.jsonl` → session `wire.jsonl` last-turn `content.part` think/text blocks) | ● `Stop` via user-level command hooks on Grok Build 1.0.5 (isolated `-p`, 2026-08-21, #2252). `Stop` is a turn boundary. | ○ `Stop` is registered for the turn boundary; no transcript is recorded by the handler (#2426) | `traceary list --kind transcript --limit 5` |
| `compact_summary` | ● `PostCompact` (+ `PreCompact` marker, `SessionStart matcher=compact` resume) | ● `PreCompact` + `PostCompact` markers (`trigger` only; Codex exposes no compacted summary body) | ● `PreCompress` (marker only — Gemini exposes no post-compress hook with the resulting summary) | ✕ no documented compact hook | ● `PreCompact` + `PostCompact` (recorded as `trigger` markers — auto observed live, manual not yet probed; payload token counts are not persisted) | ○ `PreCompact`/`PostCompact` are in the user-level file, but the 2026-08-21 1.0.5 `-p` probes did not compact | ○ `PreCompact` + `PostCompact` declared; dispatch unobserved on exec/TUI/resume | `traceary list --kind compact_summary --limit 5` |
| `session_ended` | ● `SessionEnd` | ✕ no host session-end signal — Codex `Stop` is a per-response turn boundary, not a session end (#1170); ends via `traceary session end` or stale GC | ● `SessionEnd` | ✕ no host session-end signal — Antigravity `Stop` is a per-execution boundary, not a session end (#1170); ends via `traceary session end` or stale GC | ○ documented `SessionEnd`; the plugin still declares it, but an isolated 0.38.0 `-p` probe (2026-08-21) recorded `session_started`/`prompt`/`transcript` with no SessionEnd dispatch; last live capture on 0.27.0 | ○ documented `SessionEnd`; 1.0.5 dispatches it to user-level hooks (cmux), but the Traceary user file does not subscribe yet | ○ `SessionEnd` exists in binary HookEventKind but the packaged hooks.json does not subscribe; durable session.end is a log event not hook proof (#2350 findings §4) | `traceary list --kind session_ended --limit 5` |
| `consolidation_request` | ● `Stop` exit 2 | ● `Stop` exit 2 + `UserPromptSubmit` `additionalContext` | ● `BeforeAgent` `additionalContext` | ● `Stop` `{decision:continue,reason}` | ● `Stop` exit 2 | ○ `Stop` `{decision:block,reason}` shipped; host acceptance unverified (x.ai changelog v0.2.107, 2026-07-20) | ✕ no usable host signal; Stop-exit-2 equivalent explicitly unknown (#2350 §4) | `traceary doctor --json` → the `consolidation-conversion` check |
<!-- host-coverage-matrix:end -->

> **Antigravity headless `agy --print`:** the current CLI emits `PreInvocation`, `PreToolUse`/`PostToolUse` when needed, and `Stop` with `transcriptPath`. Traceary recovers prompt and transcript at Stop. `antigravity-event-coverage` detects runtime gaps from database evidence. Hook events are stored with `client=hook`, `agent=antigravity`, so verify them with `traceary list --agent antigravity`.

> **Codex headless `codex exec`:** local marker-only probes on Codex CLI 0.145.0 observed `SessionStart`, `UserPromptSubmit`, and `Stop` in both normal and `--ephemeral` runs, with text and `--json` output. `Stop.last_assistant_message` is the stable final-turn source in both modes; ephemeral payloads omit `transcript_path`. Traceary does not inspect another rollout to compensate for a missing `Stop`. `codex-capture` reports `final_turn_not_observed` until runtime evidence exists.

> **Grok Build contract (fixtures 0.2.99; re-probed 0.2.101 on 2026-07-16):** `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Stop`, `PreCompact`, and `PostCompact` were captured live in sanitized empty workspaces. Re-probe on 0.2.101 still did not emit standalone `PostToolUseFailure`, `PermissionDenied`, or `SessionEnd`; a missing-file Read returned `FileNotFound` nested under `PostToolUse`. Spawning a subagent used the `spawn_subagent` tool and produced tool audits only — no `SubagentStart`/`SubagentStop` hook payloads and no parent/child identity contract. Traceary does not synthesize those unobserved hooks. Field-level evidence is in [`host-contract.json`](./host-contract.json).

> **Grok native runtime:** `traceary hooks install --client grok` writes `.grok/hooks/traceary.json` (or `~/.grok/hooks/traceary.json` with `--global`). Core and compact events are stored with `client=hook`, `agent=grok`. `Stop` remains a turn boundary. Subagent capture remains unavailable (no dedicated parent/child hook payload observed on 0.2.101).

> **Grok Build 1.0.5 probe (2026-08-21, isolated store) and recording route (#2252):** a fresh headless `grok -p` run and a short TUI session with **plugin-only** install recorded **zero** Traceary events — the host dispatched only global/user-level command hooks (`~/.grok/hooks/*.json`), and the plugin appeared as `hookType=file` / event `(plugin)`. Capture on 1.0.5 is the user-level file `~/.grok/hooks/traceary.json` (`traceary hooks install --client grok --global`; `scripts/install-grok-plugin.sh` now installs it). Do not delete that file while the plugin is listing-only. Traceary does not synthesize `session_ended` (or any event) from process exit. A throwaway-store `-p` with that user-level file recorded `session_started`, `prompt`, `command_executed`, and `transcript` (those cells are wired). Compact and SessionEnd stay `available`.

> **Kimi Code 0.38.0 probe (2026-08-21, isolated store):** a headless `kimi -p` run (throwaway `TRACEARY_DB_PATH` / `TRACEARY_HOOK_STATE_DIR`, Homebrew Traceary 0.46.0, packaged plugin declaring `SessionEnd`) recorded `session_started`, `prompt`, and `transcript` for the run but **no** `session_ended`. `TRACEARY_HOOK_DEBUG=1` showed no session-end or suppressed-error lines, and the leftover `kimi-<pid>` hook-state file still held the session id after exit 0 — evidence the host did not fire SessionEnd, not a closer. The Kimi `session_ended` cell is therefore `available` (last live capture 0.27.0); the plugin keeps declaring SessionEnd, `Stop` remains a turn boundary, and un-ended Kimi sessions close via `traceary session end` or stale GC. Traceary does not synthesize `session_ended` from process exit or leftover hook state.

> **Gemini CLI v0.46.0 probe (2026-08-21, isolated store):** a headless `gemini -p "…" --approval-mode plan` run (throwaway `TRACEARY_DB_PATH`, project `.gemini/settings.json` hooks installed) was rejected on stderr with `IneligibleTierError` — "no longer supported for Gemini Code Assist for individuals" — and recorded only `session_started` and `session_ended`; `BeforeAgent`/`AfterAgent` never ran because the host aborts the run after `SessionStart` on an ineligible account. This is a Google account-tier rejection, not a Traceary wiring defect, so the Gemini `prompt` cell stays `wired` with the ineligible-tier caveat: eligible accounts (Gemini Code Assist Standard/Enterprise, paid API keys) still capture prompts. `traceary doctor --client gemini` reports the per-host state via the `gemini-host-eligibility` check (bounded re-run of this probe), and Traceary cannot change Google account eligibility.

### Token usage capture (measured 2026-08-16, live store)

This is not a lifecycle hook. It is the additive `usage_observations` path.

| Host | Additive source | Measured coverage | Decision |
|---|---|---|---|
| Codex | `rollout_jsonl` | Healthy / continuous | Keep |
| Claude | `transcript_calls` (Stop-hook transcript walk) | 25 additive rows vs 666 Claude sessions since Aug 1 | Extractor now also accepts camelCase `inputTokens`/`outputTokens`. Interactive transcripts often omit both snake_case and camelCase usage; those turns stay availability-only. Not a silent zero — `report` discloses excluded/unavailable rows (#2018). |
| Grok | `headless_stream` only | 3 additive rows, none since 2026-07-23; 287 Grok sessions since Jul 24 | Grok `Stop` does not expose per-turn token counters. `stop_hook` rows are availability-only. Additive usage is limited to headless stream capture. |
| Kimi | `main_wire` | Last row 2026-08-13 matches last Kimi session | Not a regression. Known-token `main_wire` rows are excluded to avoid double-count vs stop_hook. |

#### How transcripts are read (Codex and Claude)

Each `Stop` reads only what was appended since the previous one. The position is kept in the local `usage_source_cursors` table with counters and turn identities; transcript text and paths are not stored there.

- One `Stop` stops reading at the first line end after 64 MiB or 1,000 samples. The rest is read at the session's next `Stop`. A session that gets no further `Stop` does not catch up by itself.
- If the file shrank, or the bytes at its start or just before the saved position changed, reading restarts from the beginning. Samples that were already recorded are not counted twice; the first recorded value stays.
- A last line that is still being written is left for the next `Stop`.
- A single line over 8 MiB, or a line this version cannot parse, blocks the transcript: the position stays in front of it and usage after it is not recorded. In a Codex rollout, a line that is not JSON at all is skipped instead.
- `traceary doctor` lists sessions from the last 7 days that are pending or blocked, as the `usage-capture` check.
- Hook spool entries that older versions dead-lettered because the transcript exceeded the former whole-file limit can be requeued.

### Other host hooks Traceary does not wire today

This list excludes hooks that already appear in the lifecycle matrix above.

| Host | Hook | Status | Note |
|---|---|---|---|
| Claude Code | `SubagentStart` (`PreToolUse matcher=Task\|Agent`) | ● wired (subagent capture, not a lifecycle event) | recorded as `note` body marker, not in the six lifecycle kinds |
| Claude Code | `SubagentStop` | ● wired (subagent capture) | same |
| Claude Code | `Notification`, `PreToolUse` (other matchers), `StopFailure`, `UserPromptExpansion`, `PermissionRequest`, `PermissionDenied`, `PostToolBatch`, `TaskCreated`, `TaskCompleted`, `TeammateIdle`, `InstructionsLoaded`, `ConfigChange`, `CwdChanged`, `FileChanged`, `WorktreeCreate`, `WorktreeRemove`, `Elicitation`, `ElicitationResult` | ○ available | not in current packaged hooks |
| Codex CLI | `SubagentStart`, `SubagentStop` | ● wired (child-session capture) | correlated by `agent_id`; `agent_type` names the child agent |
| Codex CLI | `PreToolUse`, `PermissionRequest` | ○ available | not wired |
| Gemini CLI | `BeforeTool`, `BeforeToolSelection`, `BeforeModel`, `AfterModel`, `Notification` | ○ available | not wired |
| Antigravity | `PreToolUse` for non-`run_command` tools | ○ available | only `run_command` is audited |
| Grok Build | `PostToolUseFailure`, `PermissionDenied`, `SessionEnd`, `StopFailure` | ○ documented, not live-confirmed on 0.2.99 or re-probe 0.2.101 | unavailable to Traceary until a live payload is observed; missing-file and tool denial currently arrive through `PostToolUse` |
| Grok Build | `SubagentStart`, `SubagentStop` | ○ documented, not live-emitted on 0.2.101 | unavailable; spawn uses `spawn_subagent` tool audits only — no parent/child hook payload (#1299) |
| Grok Build | `Notification` | ○ documented, not probed | no Traceary lifecycle mapping; unavailable |

## Per-host references

- Claude Code: https://code.claude.com/docs/en/hooks · packaged config: [`integrations/claude-plugin/hooks/hooks.json`](../../integrations/claude-plugin/hooks/hooks.json)
- Codex CLI: official Codex CLI 0.145.0 hook reference (`SessionStart`, `SubagentStart`, `PreToolUse`, `PermissionRequest`, `PostToolUse`, `PreCompact`, `PostCompact`, `UserPromptSubmit`, `SubagentStop`, `Stop`). Packaged config: [`plugins/traceary/hooks.json`](../../plugins/traceary/hooks.json)
- Gemini CLI: hooks reference shipped with the local install at `/opt/homebrew/Cellar/gemini-cli/0.43.0/libexec/lib/node_modules/@google/gemini-cli/bundle/docs/hooks/reference.md` (no post-compress event in the documented hook surface; `PreCompress` is advisory-only and fires asynchronously before compression). Packaged config: [`integrations/gemini-extension/hooks/hooks.json`](../../integrations/gemini-extension/hooks/hooks.json)
- Antigravity: public hook surface documented at https://www.antigravity.google/docs/hooks and https://antigravity.google/assets/docs/editor/ide-hooks.md; plugin packaging at https://antigravity.google/assets/docs/cli/cli-plugins.md (verified 2026-06-20 JST). Packaged config: [`integrations/antigravity-plugin/hooks.json`](../../integrations/antigravity-plugin/hooks.json)
- Grok Build: official hook surface at https://docs.x.ai/build/features/hooks (last updated 2026-07-02); live 0.2.99 payload contract: [`host-contract.json`](./host-contract.json); sanitized fixtures: [`presentation/cli/testdata/grok_hooks/v0.2.99`](../../presentation/cli/testdata/grok_hooks/v0.2.99/)

## Maintenance

The lifecycle matrix table above is generated from the machine-readable source
[`application/hostcoverage/matrix.json`](../../application/hostcoverage/matrix.json).
Doctor host-capability and event-coverage expectations load the same embedded matrix.

To refresh:

1. Bump or re-install the host CLI you want to re-check.
2. Update `application/hostcoverage/matrix.json` (status, bilingual summaries, `last_verified`).
3. Run `go run ./cmd/repo-tooling docs generate-host-coverage` to rewrite the marked table sections.
4. For each `●` cell, run the verification command and confirm a recent row exists in `~/.config/traceary/traceary.db`.
5. Run `go run ./cmd/repo-tooling docs verify-host-coverage` (also enforced in CI).

A daily drift check is wired through `/schedule` (see #814).
