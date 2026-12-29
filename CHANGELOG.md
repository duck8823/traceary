# Changelog

[日本語](./CHANGELOG.ja.md)

This file summarizes what changed in each Traceary release in chronological order.
It mirrors the same level of detail as the GitHub release notes, but keeps the history in the repository.

## [Unreleased]

## [v0.55.4] - 2026-12-30

v0.55.4 fixes how failed hook records are kept and saved. Records that could not be saved are no longer deleted, can be restored with their original time, and are retried when the store was busy. Recording is also much faster on a large store. The store schema does not change (#2622).

### Fixed

- **Records saved by a later retry keep their original time.** When a hook could not save a record, the retry stored it with the time of the retry, so old work appeared in today's history. It now uses the time the hook received the record. A retry also no longer changes which session the running process belongs to, and a retried Claude reply is the reply from that turn, not the newest one in the transcript file (#2623).
- **Recording no longer gets slower as the store grows.** For every recorded prompt and command, Traceary read the whole attestation file (`traceary.db.attest`), which gains a line per event. It now reads only the end of it. With 1.1 million events the step took about 1.2 seconds per event and now takes about 5 milliseconds. `traceary doctor` still checks the whole file, and its format does not change (#2627).
- **`doctor --fix` no longer deletes records that were never saved.** It used to delete up to 200 failed hook records older than 14 days in each run, whatever the reason for the failure. It now deletes only files that contain nothing to save and exact copies of another failed record. Records that failed because the store was waiting for a data migration can also be saved again, in batches; run the command again while it reports `dead_recoverable`. While the store still needs a migration or is under maintenance, retries stop instead of using up their attempts. Two hooks that retried at the same moment could also leave a record twice; this no longer happens (#2624).
- **Records that failed because the store was busy are retried automatically.** Three attempts could be used up within seconds, and only a manual `doctor --fix` brought the record back. Such a record now waits and is retried after 10 minutes, 1 hour, 6 hours, and then daily for about a week. Waiting records add no work to a hook, and a hook stops retrying older records at the first sign of a busy store (#2625).

## [v0.55.3] - 2026-12-29

v0.55.3 fixes session summaries in Codex. A summary that Traceary asks for is now much less likely to be declined for lack of evidence. The store schema and the stored data do not change (#2617).

### Fixed

- **Codex can store the session summaries it is asked for.** Codex usually declined the write, because its approval reviewer cannot see the text a hook sends and so could not confirm which session and range the request named. The request now starts with the new `traceary session refine <session-id> --show-request`, which prints the open request from the store. It works inside the Codex sandbox, needs no approval and stores nothing, and the reviewer can see its output. No sandbox or approval setting changes. `doctor` now also names declined approvals as a possible cause when summaries are missing (#2616).

## [v0.55.2] - 2026-12-29

v0.55.2 fixes the script that checks recording after an upgrade. It can now confirm that Codex records commands. The recorder, the store schema and the stored data do not change (#2610).

### Fixed

- **The post-upgrade check can confirm that Codex records commands.** `verify-post-upgrade-live-capture.sh --require-command codex` always failed, because it never ran a command. It now runs one in a second read-only probe. This check cannot run a command in Muse or Gemini, so requiring one there is now rejected with a clear message. Recording itself was not affected (#2611).

## [v0.55.1] - 2026-12-29

v0.55.1 fixes three defects in how Claude Code sessions are recorded. Work of the main session goes to the main session again after a subagent finished, internal agents leave no empty sessions, and a session can be resumed from another directory. The store schema is unchanged, and the store grows more slowly because the empty sessions are gone (#2601).

### Fixed

- **Records of the main Claude Code session no longer go to a finished subagent.** Prompts, commands and transcripts were filed under the latest subagent until the session ended or 24 hours passed. Each event now goes to the session that sent it, also with parallel subagents, and a subagent's stop ends its own child session. Existing records are not rewritten (#2600).
- **Claude Code's internal agents no longer create empty child sessions.** Claude Code reports the end of agents it runs for itself, such as for prompt suggestions. Each one added a child session with only a start and an end. They are now ignored, so the store grows more slowly. Subagents you start are recorded as before (#2602).
- **A session can be resumed from another directory.** The start was rejected because the directory differed from the recorded one, retried and finally discarded. A resumed session now keeps its recorded identity (#2603).

## [v0.55.0] - 2026-12-29

v0.55.0 makes it easier to continue work in another app. A new session always gets the essentials of the latest work, a handoff shows the last real work session and other candidates, and search also reads what Claude Code and Codex remember about the repository. Codex receives summary requests again. Memories are no longer extracted automatically by default; the agent can ask once whether to remember a fact instead. The macOS Desktop and two deprecated flags are removed. The store schema is unchanged. In a replay of 12 recorded sessions, the store did not grow larger than with v0.54.0 (#2567).

### Added
- **`search` and `context --handoff` show what other hosts remember (#2580).** In a Git repository, both also read the memory files that Claude Code and Codex keep for that repository, so a fact learned in one app can be found from the other. Matches are a separate `HOST MEMORY` group and a `host_memory` object in JSON, with the host, file and last update of each entry. Nothing is stored and the files are never changed. The calling app still records what is printed, so the group is limited to 3 entries per host and 2 KiB, and in a handoff it only uses what is left of the 16 KiB.
- **The agent can ask once whether to remember a fact (#2583).** When it writes a session summary, it may offer at most three facts with `session refine --ask` and ask you about them at the end of its reply. A yes stores the fact as accepted; a no or no answer stores nothing, and the same fact is not asked again. "Remember this" now also stores the fact as accepted, through `memory store propose --user-confirmed`. Subagents, `claude -p` and `codex exec` do not ask. The questions are kept as short lines in the existing summary, so no table, index or extra row is added.
- **`context --handoff --json` (#2577).** Returns the session, the other recent sessions and the number of omitted entries.

### Changed
- **Hooks no longer extract memories by default (#2581).** This applies to every host, and to `traceary session --end`. In one large store almost all of about 91,000 memories were extracted automatically, and none of those was accepted. Set `memory.auto_extract` to `true` in `~/.config/traceary/config.json` to keep the old behavior, which includes picking up "remember this:" phrases from prompts. Existing memories are kept, `traceary memory admin extract` and session summaries work as before, and extraction requests still waiting in the queue are discarded.
- **`context --handoff` without a session ID shows the latest work (#2577).** It used to show the session that started last, often a nearly empty subagent. It now shows the top-level session with the latest activity and useful content, leaves out the calling Claude Code or Codex session, and lists up to three other recent sessions with their host, last activity and a one-line description. The output is at most 16 KiB. With `--session-id`, the text output is unchanged.
- **A new session always gets the essentials of the latest work (#2582).** A summary over the 2 KB budget used to be dropped whole, which left most large workspaces with nothing. It is now shortened to its purpose, change and remaining work, with the command that shows the full text. Sessions are ordered by latest activity instead of start time. No AI call is made and the text is not stored.

### Fixed
- **`search` stops when the page is complete (#2579).** It used to read every event in range before it applied the limit. It now reads newest first and stops once no older event can change the page, with the same results, order and paging. On an 18 GB store with a busy disk, a word with enough recent matches went from 37–68 seconds to 1–4. A word with fewer matches than the page still reads the whole range. No index was added.
- **`context --handoff` is fast on a large store (#2577).** Reading one session's recent commands and latest compact summary went through every such event in the store. On an 18 GB store the first run went from about 19 seconds to 2.
- **Codex never received the refinement request (#2578).** The request starts with `[Traceary]`, and Codex parses prompt-hook output that starts with `[` or `{` as JSON, so it dropped the text while Traceary recorded it as delivered. The request is now sent as a `UserPromptSubmit` `additionalContext` envelope. `doctor` `consolidation-conversion` also warns when a host was sent at least 5 requests in 30 days and none produced a refinement.

### Removed
- **macOS Desktop (#2584).** The read-only SwiftUI app, its `make desktop/test` and `make desktop/app` targets, and the plan to measure an interactive app are gone. The app was source only and never part of a release. `traceary daemon` and `traceary runtime` stay as experimental commands, and their default directory is unchanged. `traceary report quota` and the details in `doctor --json` stay too.
- **`context --allow-stale` / `--stale-after` (#2593).** Both were no-ops since v0.53. They now fail as unknown flags, so drop them from scripts. Session selection and output are unchanged.

## [v0.54.0] - 2026-12-28

v0.54.0 records usage for sessions of any size, keeps images and whole-file copies out of audits, shows host quota windows, and accepts new host versions by contract instead of an exact version list. It also introduces an **experimental**, opt-in local daemon that can launch, stream and stop agent CLIs, and explicitly resume Claude Code conversations. Nothing starts the daemon for you, and recording works the same without it. The interactive Desktop moved to v0.55.0 (#2567).

### Added
- **Host quota windows (#2512, #2533).** `traceary report quota` shows remaining %, next reset and capture time per host window. Claude Code and Antigravity values come from the statusline input through the opt-in `traceary hook quota <claude|antigravity>`; Codex values come from `--refresh-codex`, which runs the host's own `codex app-server`. Hosts are never summed, missing values are shown as missing, and Traceary never reads credentials.
- **Experimental local daemon and managed runs (#2460–#2467, #2472, #2478).** `traceary daemon serve` opens an owner-only Unix socket in the foreground. `traceary runtime` registers projects, worktrees and host profiles, then launches an agent CLI in a daemon-owned PTY, streams its output with reconnect, sends explicit input, resizes, stops, and, for Claude Code only, explicitly resumes the same native conversation. There is no public TCP port, no wrapper or PATH shim, and no automatic start, stop or resume. Stopping the daemon can end the agents it owns, so shutdown asks for confirmation. Commands and formats may still change; physical sleep/wake and full native qualification are not done.
- **Read-only macOS Desktop, source only (#2430, #2513).** `make desktop/app` builds a SwiftUI app (macOS 26 or later) that shows history, audits, memory candidates and quota through the installed CLI. It is not part of the release archives or the Homebrew formula.

### Changed
- **Images and file copies are left out of audits (#2560).** Base64 images in tool responses, and the full file copies in Claude `Edit` / `Write` responses, are replaced by their size, plus a SHA-256 when it cannot depend on a redacted value. Text next to them, tool input, shell output and failed calls are kept as before. Existing rows are unchanged.
- **Hosts are accepted by contract, not exact version (#2516, #2531, #2543).** A host in the same major version, at or above the contract's minimum version, is accepted without a Traceary release; an unknown contract still fails closed. `doctor` adds a `<client>-host-contract` check and warns when Codex drifts far past the verified versions.
- **Stale-context flags stay until v0.55 (#2568).** `context --allow-stale` / `--stale-after` remain deprecated no-ops. The announced removal target moved from v0.54 to v0.55.
- **Dependencies and toolchain (#2502, #2504, #2517).** Releases are built with Go 1.26.12, which includes standard-library security fixes.

### Fixed
- **Usage capture stopped on large transcripts (#2557).** Claude transcripts and Codex rollouts are read from the last saved position instead of from the start at every `Stop`, so a session above the former size limit is recorded again. A large backlog catches up over several `Stop` hooks. `doctor` adds a `usage-capture` check for pending or blocked sources.
- **Subagent compaction rejected as a conflicting start (#2558).** A compact continues the recorded session instead of registering it again, so it no longer ends in the dead-letter queue.
- **Root usage missing while a subagent is active (#2559).** Usage is bound to the session named by the host, for Claude and Codex, on the live path and on replay.
- **Codex hook coverage in doctor (#2555).** Doctor accepts the packaged passive hooks and no longer suggests a Codex command that does not exist.
- **Muse transcript capability (#2426).** Muse transcript capture is reported as available rather than wired.

### Upgrade notes
- The first command or hook that opens the store, including `list`, `search`, `report` and `doctor`, migrates it from schema 87 to 89. Both migrations only add tables and indexes, and existing rows are not touched. In a test, v0.53.0 could still list and record into an upgraded store, but downgrading is not a supported path; if you may need to go back, run `traceary store backup create` before any other command or hook of the new version.
- Update the host plugins together with the binary, then restart the host sessions. See [post-upgrade plugin refresh](./docs/release/post-upgrade-plugins.md).

## [v0.53.0] - 2026-10-16

v0.53.0 treats sessions as log grouping identities instead of managed running/ended objects: recording, resume, late logs, and handoff no longer depend on session end or age, and supervisor-owned one-shot results stay protected. It also pins the hook workspace at capture time, keeps metadata-only `list --follow` body-free, and adds machine-readable `doctor --json` details for host capabilities and Codex capture.

### Added
- **Structured doctor diagnostics (#2415).** `doctor --json` adds an optional, language-independent `details` object to `<client>-host-capabilities` (matrix `wired` / `available` / `unsupported`, source, verified date) and `codex-capture` (inspection state, reason, boundary states, usage state, window, counts). Uninspected states omit counts instead of zero-filling, and the bounded large-store path reports `codex-capture` as an explicit `not_inspected` skip. Existing check fields and exit codes are unchanged. These fields are recorded-hook evidence, not process liveness.
- **Passive lifecycle notes (#2393).** Codex SessionEnd/Interrupt, Claude StopFailure, and Kimi Interrupt are captured as minimized passive fixed notes without control output; Antigravity completion handling is guarded when `fullyIdle` is false or invalid.

### Changed
- **Log-only ordinary grouping (#2401).** Start reuses the original boundary for matching identity metadata; conflicts fail closed. End records a distinct explicit boundary and supplied covered refinement, without terminalization or descendant cascade. Manual/context/extraction lookup and Active/ActiveOnly compatibility select recorded groups independently of lifecycle; doctor/GC no longer synthesize stale closure. Host-local end markers cannot suppress capture. Existing native receipts and new optional local spool receipts preserve real retry dedup; empty inferred close notes are removed, useful failure/interrupt records remain. Legacy storage/history and supervisor-only one-shot outcomes remain unchanged.
- **Log-only context and handoff (#2399).** Handoff and compact-only no longer reject old unended sessions; the generated `STATUS` header is removed. Identity selection, recorded content, human summaries, and the raw context JSON object remain unchanged.

### Deprecated
- **Context stale compatibility flags (#2399).** `--allow-stale` and `--stale-after` are accepted no-ops with no replacement through v0.53, with removal target v0.54. Explicit use emits one aggregate `DEPRECATED:` stderr notice per invocation. No functionality is lost because content selection no longer depends on lifecycle eligibility. Actual flag removal requires a separate approved PR/checkpoint.

### Fixed
- **Supervisor-only one-shot outcomes (#2400).** Ordinary end, stale GC/doctor, parent cascade, and conflicting bundle imports cannot change stored one-shot results or wrapper bindings. Host end/replay drains ownership refusal without inventing outcomes. Process exit/usage behavior and historical raw metadata remain unchanged; automatic completion refinements are no longer generated.
- **Hook workspace pinned at capture (#2410).** A spooled hook delivery keeps the workspace resolved when it was captured, so a later replay cannot record it under a different workspace.
- **Body-free metadata-only follow (#2416).** `list --follow` in metadata-only mode stays body-free on the initial read and every poll; NDJSON shape, filters, and cursor semantics are unchanged.
- **Test isolation (#2403, #2419).** Bounded large-store doctor fixtures and `doctor --fix` tests no longer write host config into the repository checkout.
- **Isolated SQLite test timing (#2395).** The contended hook write timing test runs serially within its package, and attestation verification tests start their caller deadlines after fixture initialization. Timeout values, assertions, and production contention retries are unchanged.

### Docs
- **Sessions as log grouping identities (#2394).** A bilingual ADR records the log-only direction: Traceary records logs, events, and refinements; a session groups them and is not a running/ended managed object.
- **Log-only migration validation and recovery (#2402).** Operations docs record the isolated CLI/native-host/recovery validation, the Gemini/Kimi fixture-only and Muse echo-only limits, and full-store backup recovery guidance.

## [v0.52.0] - 2026-09-10

v0.52.0 makes Codex consolidation requests non-blocking when explicitly enabled, strengthens the hook and pre-commit safety boundaries around that workflow, and reduces the default wake-injection output budget from 8 KiB to 2 KiB.

### Added
- **Non-blocking Codex consolidation prompts (#2379).** The opt-in `consolidation.codex_prompt_only` mode records a due request at Stop without returning a consolidation-caused blocking exit, then delivers one bounded refinement action on the next prompt. Pending requests remain available for manual refinement when no later prompt arrives.

### Fixed
- **Trusted Codex plugin hook ownership (#2378).** Hook installation preserves the trusted Codex plugin route instead of registering a duplicate competing route.
- **Pre-commit Git environment isolation (#2380).** Staged selection and formatting retain the committing worktree context, while test subprocesses clear Git-local variables so fixture repositories cannot mutate the real checkout.

### Changed
- **Automatic summary output no longer fills the agent UI (#2376).** Wake injection now defaults to a 2 KiB output budget instead of 8 KiB, while explicit operator-configured budgets keep their existing meaning. Consolidation reminders collapse and cap the previous-refinement preview at 240 runes without changing the stored summary.

## [v0.51.0] - 2026-09-07

v0.51.0 bounds the offline-upgrade transient footprint so a real-sized store no longer aborts late at VACUUM, and makes the test loop faster and staged (parallel safe tests, commit-scoped selection, wave E2E evidence).

### Fixed
- **Offline upgrade exhausts disk and memory on real-sized stores (#2347).** Preflight reserves source + migrated candidate + `VACUUM INTO` output (3x source plus spool and margin) and refuses before the copy when it does not fit. The apply loop folds the candidate WAL with a `TRUNCATE` checkpoint after every migration, compaction uses `VACUUM INTO` with an `O_TRUNC` copy-back over the candidate (publication inode fences unchanged), and the dedupe-archive restore commits in rowid-ordered 200-row pages. `doctor --fix` prints the measured footprint (`source`, `peak_owned`/`peak_wal`, `build_ms`) and the large-store doc records the per-release disk budget.

### Changed
- **Parallel-safe unit tests and sharded CI jobs (#2340).** Safe tests run in parallel and CI shards the test jobs for faster feedback.
- **Staged commit/PR/wave test strategy (#2341).** Commits run the staged selector (owning packages plus reverse deps), PRs keep the full unit suite on the final head, and wave E2E binds evidence to wave ID, SHA, and timestamp.

## [v0.50.1] - 2026-09-07

v0.50.1 is a patch release. Real-sized dogfood runs are not release gates; the per-release guarantee is three scripted gates (plugin refresh identity, live capture, and the new synthetic record/search/refine matrix).

### Fixed
- **Compact rollback guard (#2329).** `store compact rollback` now refuses the swap when the published store holds records the retained rollback inode never saw, naming the at-risk count instead of discarding acknowledged events silently.
- **Doctor muse-plugin shape (#2362).** The `muse-plugin` check reads identity, enabled state, version, and package root from the record-nested `plugins list --json` shape.

### Changed
- **Dogfooding policy (#2349).** Policy docs state plainly that real-sized runs are not gates and point at the three scripted gates. New `scripts/verify-record-search-refine.sh` proves record/search/session-refine/memory on a bounded throwaway store.
- **Dependencies.** actions/deploy-pages 5.0.0 to 5.0.1; go_modules group with 7 updates including modernc.org/sqlite 1.58.0 and anthropic-sdk-go 1.69.0 (#2337, #2338).

## [v0.50.0] - 2026-09-06

v0.50.0 pins the Traceary CLI and every packaged host plugin to **0.50.0**. It adds Muse Code as a native host and keeps the per-host plugin-version guarantee. Dogfooding a real-sized operator store is **not** a release gate (owner decision 2026-09-06). Post-merge work (git tag, GitHub Release workflow watch, Homebrew formula PR, live plugin refresh) is listed here with owners and is **not** performed in the release-preparation PR.

### Added
- **Muse Code plugin (#2352, #2353).** Traceary ships `integrations/muse-plugin/` with SessionStart / UserPromptSubmit / PreToolUse / PostToolUse / PostToolUseFailure / Stop / PreCompact / PostCompact hooks and the four shared skills. `traceary doctor --client muse` reports `muse-plugin` (version alignment), plus `muse-cli` / `muse-hooks` / `muse-skills`. SessionEnd is not subscribed; compact and tool dispatch are declared but unobserved — those cells stay available/unsupported, not wired claims. See [Muse Code plugin](./docs/integrations/muse.md) and the host coverage matrix.

### Changed
- **Per-host plugin guarantee.** After upgrading the 0.50.0 binary, every supported host (Claude, Codex, Gemini legacy, Antigravity, Grok, Kimi, Muse) must report a version-aligned plugin check, or the host must be an explicit unused-host skip. `scripts/verify-post-upgrade-plugin-refresh.sh` now includes Muse. Grok still uses the `grok-plugin` check name; Muse uses `muse-plugin` (not `muse-plugin-version`). Only Antigravity keeps pass+skip dual-path tolerance. A stale installed package (`warn`) fails the gate.

### Docs
- **Unsupported and unknown stay fail-closed.** Hosts, flags, and commands that this release does not wire or no longer ships remain unknown (non-zero, no hidden no-op). Matrix cells marked unsupported/available are not capture claims. Pin CLI **0.50.0** with the matching plugin manifests; mixing an older plugin against this binary (or the reverse) is a doctor WARN and a plugin-refresh gate FAIL.

### Release operations (not in this PR)
- Tag `v0.50.0` and push — release workflow owner after merge.
- Watch the tagged release workflow and verify `gh release view v0.50.0` — same owner.
- Merge the Homebrew formula PR (`maintenance/homebrew-v0.50.0`) and confirm `brew upgrade traceary` reports 0.50.0 — same owner.
- Live plugin refresh after the published binary is on PATH — same owner.

## [v0.49.0] - 2026-09-06

v0.49.0 is a removal release. User-visible behaviour changes in search, archive/retention-plan, the memory graph, degraded refinements, and the flags those removals take with them. Store upgrades run only on the explicit offline path (`traceary doctor --fix` on a reviewed copy): candidate rewrite, catalog-order suffixes 078–086, verification, atomic publish, rollback retained. A normal store open reports pending work and returns; it never performs this work.

### Removed
- **The durable search index is removed.** Phrase search now works, including hyphenated terms, which the old index could not do. Results come from session refinements first and from an unindexed scan of raw records second. A search over a large store may take a second or two (#2318, #2319).
- **The archive package and retention-plan feature are gone (#2326).** `store compact --archive` / `--archive-verify` / `--archive-restore`, the twenty archive/retention flags, `hook archive_auto`, and `config.json` `retention.mode=archive_then_gc` are unknown flags/commands, not hidden no-ops. Retrieve existing archive packages with Traceary 0.48.2; this binary has no converter.
- **The memory graph is gone (#2327).** Domain model, usecase, datasource, GC target `memory_edges`, and the bundle export writer are deleted. `bundle import --orphan-edges` is an unknown flag. Pin 0.48.2 to retrieve remaining edges.
- **Degraded refinements are gone (#2325).** Orphan consolidation produced them mechanically; that path is removed with the discard machinery, so refinements are now only what an agent wrote.
- **`store compact` removed flags**: `--projection-rebuild`, `--projection-abort`, `--index-family-bytes`, `--decoded-bytes`, `--recent-age`, `--lock-time` (#2319, #2320). The remaining compact surface is `--db-path` and `--work-dir`.
- **Usage reports lose lineage attribution (#2317).** Repository, ticket, pull-request number, batch id, packet bytes and tool-output bytes disappear from the usage report; the observations themselves and their host / run id remain.
- **New bundles omit the `run_lineages` and `memory_edges` entries.** A legacy bundle carrying a zero-row entry still imports; one carrying rows is refused atomically, with the row count and the 0.48.2 retrieval procedure printed.
- **The leftover compatibility surface is removed (#2322).** Offline migration 86 drops `event_metadata_projection.legacy_source_hook` (and its CHECK) after refusing non-NULL values, recreates both `event_metadata_projection_events_after_insert` and `event_metadata_projection_events_after_update` without the column, and raises `minimum_reader_version` to 42. Runtime capability probes whose subjects initialize already guarantees are gone (event-delivery `hook_delivery_attempts` / `session_workspace_observations` table skips, workspace identity catch-up, attestation codec). The `observation_count` write-path probe stays: 076 is data-dependent offline, so live open still writes the pre-collapse row until `doctor --fix`. Canonical event/audit codec probes stay on the 082 source-read path (the source still has `body_codec` until 082 applies). `session_workspace_aliases` stays: named readers still require it. The migration-032 search-index retire path stays with its doctor caller. `maximum_payload_format` was already dropped in #2323. Missing `store_format_state` is fail-closed except for the pre-36 lineage (and empty bootstrap).

### Changed
- **The store shrinks, but only through the explicit upgrade.** A drop moves pages to the freelist; the file itself shrinks when the candidate is rewritten and published. A normal open never performs this work — it reports that the upgrade is pending and returns. Size figures in the release PR are measured on a copy of the operator store (freelist reclamation vs physical file size, plus growth from removing the payload codec). No size figure is a promise.
- **Deleting rows from a live store needs an explicit, bound approval.** Where a removal would destroy data that is present, `traceary doctor --fix` stops and prints what would be lost; it proceeds only after `--approve-drop N:<hex>` and/or `--approve-unavailable-retention M:<hex>` recorded against that store, run and set digest.
- **Downgrade is not supported.** `minimum_reader_version` is raised; an older binary refuses the store rather than mis-reading it.
- **The search-projection subsystem is deleted (#2319).** Offline migration 80 drops the thirteen projection tables plus unread `search_projection_recent_fts`, raises `minimum_reader_version` to 36, and runs on the #2328 verified candidate — never at store open. `event_metadata_projection` stays. Search uses the two-tier read path from #2318.
- **Report usage no longer joins `run_lineages` for repository/ticket/PR/batch attribution or packet/tool byte facts (#2317).** Groups are `{provider,engine,model}` and `{engine}`. `run_host`/`run_id` on observations survive.
- **Forward migration 079 drops `run_lineages` after rebuilding `usage_observation_runs` without that FK, and raises `minimum_reader_version` to 35 (#2317).** Empty stores keep inline bootstrap. Non-empty stores apply it on a #2328 candidate via `traceary doctor --fix`. Remaining rows stop without `--approve-drop N:<hex>`.
- **Archive packages and the retention-plan surface are removed (#2326).** Offline migration 84 drops an empty `archive_segments` on a #2328 candidate, raises `minimum_reader_version` to 40, and refuses a non-empty table with the row count plus the 0.48.2 restore/export procedure.
- **The memory graph is removed (#2327).** Offline migration 85 drops an empty `memory_edges` table on a #2328 candidate, raises `minimum_reader_version` to 41, and refuses a non-empty table with the row count plus the 0.48.2 `bundle export` procedure.

## [v0.48.2] - 2026-08-30

### Fixed
- **Post-compact search-projection complete no longer charges store-open to the 1s batch WallTime (#2304).** Resume inspect stays on the caller context. Each Select/Apply starts WallTime after ping via `StoreWorkContext`, so a multi-GiB open cannot expire Query/Apply. Default WallTime stays 1s. No new store subcommand. Leaves parent #2307 open.
- **Large-store `doctor` reports `consolidation-conversion` on the bounded path (#2305).** The 7-day asked-versus-refined check runs in `mode=metadata_only_large_store` (`pass`/`warn`, or explicit skip if unconfigured) instead of being dropped by the 2 GiB early return. The read is O(1) `mode=ro` (`busy_timeout(0)`, no coordinated lease). Other inspects after that early return become explicit skips. No schema change. Leaves parent #2307 open.
- **Plugin-cache WARN tells operators to restart hosts before removing old cache versions (#2306).** Both locales, and both `docs/release/post-upgrade-plugins` files, sequence restart then remove so a live session cannot keep recording into a deleted snapshot. Leaves parent #2307 open.

## [v0.48.1] - 2026-08-29

### Fixed
- **`store compact` still prints `compact_strategy` JSON after a successful rewrite when post-rewrite search-projection complete times out (#2298).** `Compact()` returns the rewrite result together with the projection error. Resume inspect pings the parent context instead of the 1s batch `WallTime`, which is too short to open a multi-GiB read-only store. No new store subcommand. Leaves parent #2300 open.
- **In-place `store compact` skips orphan candidates whose earliest `events.created_at` is empty (#2296).** Empty is not NULL, so discovery used to fail RFC3339 parse and abort mechanical cover. No schema change. No new store subcommand. Leaves parent #2300 open.
- **In-place compact errors after replica space refusal are wrapped, not discarded (#2293).** Operators see both the in-place failure and the replica space context. No new store subcommand. Leaves parent #2300 open.

### Docs
- **Converting the session-keyword and fingerprint projection tables to `WITHOUT ROWID` (#2266) is closed as a measured no-go.** The #2265 completion gate never reached `state=complete` on an operator-store copy, so the conversion is not shipped (the filed go/no-go, not a scope cut). Recorded FAILs: `docs/release/v0.48.0-projection-completion-evidence.json` (cleanup leftover-page timeout; family 10,481,233,920 B = 6.83× the 1,464 MiB target) and the later copy run (iteration 61, `inspect projection before resume: failed to ping read-only SQLite DB: context deadline exceeded`; family 8,427,220,992 B = 5.49×). No schema change. No new store subcommand. Leaves parent #2300 open.

## [v0.48.0] - 2026-08-29

### Added
- **A due refinement request is delivered on Gemini, Antigravity, and Grok, plus a Codex prompt-time second channel (#2276).** The work-based trigger (`min_commands` 20 / `stop_cadence` 8) and the #2273 ledger are unchanged. Claude / Codex / Kimi `Stop` still exit 2. Codex `UserPromptSubmit` also writes plain text (exit 0). Gemini `BeforeAgent` writes one `additionalContext` JSON object. Antigravity `Stop` writes `{decision:continue,reason}` only after the ledger row is saved. Grok `Stop` writes `{decision:block,reason}` and always exits 0 (docs.x.ai still calls `Stop` passive; changelog v0.2.107, 2026-07-20, and the local user guide name the envelope — host acceptance is unverified). Stop-envelope and prompt-context rows share the `additional_context` token; the channel is `(client, delivery)`. No schema, no SKILL.md edit, no new store subcommand. Rollback is `consolidation.min_commands: 0` or `consolidation.stop_cadence: 0`. Leaves parent #2263 open.
- **Consolidation requests persist as a metadata-only ledger (#2273).** Each ask records session, client, pressure, threshold, re-request flag, and delivery path. `traceary session refine` stamps the most recent request. `doctor` reports per-host asked-versus-refined over the last 7 days. No new store subcommand. Leaves parent #2263 open.
- **The projection-rebuild completion release gate records body-free JSON on an operator copy (#2265).** `scripts/verify-projection-completion.sh` drives bounded `store compact --projection-rebuild` (it refuses `~/.config/traceary/`) and records `wall_seconds`, lifecycle transitions, `family_bytes.by_table`, and doctor rows. A rebuild that does not complete is recorded as FAIL with lifecycle state and reason, never skipped. Family bytes versus the 1,464 MiB target are recorded, not gated. Leaves parent #2263 open.

### Changed
- **Stop-hook consolidation is work-based (`min_commands` 20 / `stop_cadence` 8); body-byte pressure no longer fires (#2274).** A main session is asked when `command_executed` events after `covers_to` reach 20. The first ask needs no cadence window; a later ask waits for 8 `transcript` rows after the last request (whatever its refine outcome). Sub-agent sessions (`parent_session_id`, `subagent_kind`, or `agent` containing `/`) are never asked. `stop_hook_active` still suppresses. `consolidation.threshold_bytes` is parsed, ignored, and warned once per process when set; it is removed next minor. Cadence/count lookup failures fail closed (no ask); ledger insert still fails open (ask delivered). No schema change. Leaves parent #2263 open.
- **Default `store compact` covers unrefined discardable-age sessions with mechanical summaries and discards those bodies (#2268).** `--force` is removed (unknown flag; scripts that pass it fail). Opt-out is `--refuse-unrefined` only. A partly-folded store now has its remainder covered in the same run, not left behind. JSON keeps every existing counter and adds `covered_sessions`, `discarded_body_bytes`, and `steps.mechanical_cover` (`bytes_reclaimed` is 0: cover authorizes, discard frees). `unrefined_remaining` is measured after cover instead of assumed zero. `discarded_body_bytes` is the authorized-to-discard body set measured before discard, not `bytes_before - bytes_after`. No schema change. Leaves parent #2263 open.
- **Read-only tool audits store access metadata, not output text (#2267).** Successful classified file-read / list / grep tools (Claude `Read`/`Grep`/`Glob`/`NotebookRead`/`WebFetch`, Grok `read_file`/`grep`/`list_dir`, Kimi `Read`/`Grep`/`Glob`/`ReadMediaFile`) persist `{paths, bytes, sha256, truncated}` in `command_audits.output_metadata` and leave `output_text` empty. Mutating tools, shell, MCP, failed/denied reads, and the manual `traceary audit` command keep today's full capture. Codex read tools are not allowlisted (unconfirmed vs shell). Gemini names are classified for forward compatibility but the current AfterTool matcher never delivers them. `audit.max_output_bytes` does not apply to successful read-only tools. Historical rows are not rewritten. Archive v1 segments drop the new column. Leaves parent #2263 open.

### Fixed
- **The stop-hook consolidation ask fires once per session and honours `stop_hook_active` (#2275).** A Stop whose payload carries `stop_hook_active: true` — the continuation a hook itself caused — no longer exits 2, and a session with an open `consolidation_requests` row is not asked again until a refinement stamps it (#2272 measured 4.8 further Stops per unrefined session, max 31). The reason now names the `traceary-session-refine` skill and carries one runnable `traceary session refine <id> --covers-to <event-id> --summary "…" --produced-by agent` line, resolved from the same latest event id the ledger records. Kimi's payload normalization keeps `stop_hook_active` so the native `hook kimi stop` path is covered. Every ledger failure still fails open with the ask delivered. The host comment and the `consolidation.threshold_bytes` doc row now state the real mechanism (exit 2 + stderr for all three hosts, no `decision` envelope) and the real exclusions (Gemini, Antigravity, Grok). No schema change. Leaves parent #2263 open.
- **The reclaim trailer reads free pages, not file size (#2270).** `TRACEARY: store can reclaim …` now fires only when `PRAGMA freelist_count × page_size` — the same O(1) signal `doctor` reports as `reclaimable=` — is at least `compact.reclaim_warn_bytes` (default 1 GiB) and at least 10 % of the store, and it prints the figure. A 14 GiB store with an empty freelist no longer contradicts `doctor`'s `reclaimable=0 B` PASS in the same session. Stores whose recoverable space is discardable transcript bodies rather than free pages are no longer nudged by the trailer; `traceary store compact --dry-run` and `doctor` remain the surfaces for that estimate. Doctor's thresholds, messages, and dbstat path are unchanged. Leaves parent #2263 open.
- **`session_workspace_observations` collapses to one row per attribution key (`doctor --fix` applies offline migration 76) (#2269).** Runtime writes UPSERT `observation_count`; exact consecutive redelivery of the same delivery+fingerprint does not increment (A→B→A does). Catch-up walks a descending event frontier instead of a per-event anti-join. `CoveredEvents` / `MissingEvents` become frontier bookkeeping, not a per-event join. Upgrade writes stop until `traceary doctor --fix` (same as 035 / 045). GC deletes observations with neither a session nor event row. Leaves parent #2263 open.
- **`store compact` drops compact-internal `event_content_dedupe_archive` rows (`compact-copy-filter-*`) from the committed candidate, reports `steps.dedupe_archive`, inventories remaining runs as doctor `dedupe-archive-runs`, and skips internal dedupe on in-place fallback (no rollback inode). Operator quarantine still ages out by instant, not RFC3339 text (#2262).** Leaves parent #2263 open.
- **`store compact` encodes remaining `command_audits` text columns with the payload codec and reports `steps.audit_encode`; the unreachable `PayloadBackfillDatasource` is removed (its migration-054 table stays, unused) (#2264).** Leaves parent #2263 open.
- **Terminal search-projection generations reclaim derived rows (#2261)** — `failed` / `abandoned` generations no longer keep keyword and fingerprint rows until a later rebuild completes. `traceary doctor --fix` and default `store compact` page-delete those rows under lock/wall budgets, status/doctor report terminal counts separately from active-only zeros, and compact JSON includes `steps.projection_reclaim`. Leaves parent #2263 open.
- **Post-upgrade live-capture gate probes Claude and Antigravity (#2259)** — `scripts/verify-post-upgrade-live-capture.sh` now runs `claude --print --permission-mode plan` and `agy --mode plan --print …` into a throwaway store and requires `session_started` / `prompt`. The canned `--skip …='no headless probe in this gate'` reasons are gone. Gemini stays skip-with-reason on `IneligibleTierError`. Leaves parent #2263 open.

### Docs
- **Converting the session-keyword and fingerprint projection tables to `WITHOUT ROWID` (#2266) is deferred as a measured no-go.** The completion gate added in #2265 does not reach `state=complete` on a 14 GiB operator-store copy: the rebuild exits during cleanup (`query cleanup leftover page: context deadline exceeded`), leaving the index family at roughly 9.4 GiB against the 1,464 MiB target. `docs/release/v0.48.0-projection-completion-evidence.json` carries the measurement. No conversion shipped; #2266 stays open.

## [v0.47.1] - 2026-08-21

### Fixed
- **Grok 1.0.5 records via user-level command hooks (#2252)** — Grok inspect listing of the plugin (`hookType=file`, event `(plugin)`) is not dispatch. The installer and doctor now keep `~/.grok/hooks/traceary.json` (`traceary hooks install --client grok --global`). Isolated throwaway-store `grok -p` records `session_started` / `prompt` (and `command_executed` when a tool ran). `session_ended` is not synthesized. Leaves parent #2251 open.

### Added
- **Post-upgrade live-capture gate (#2253)** — plugin-version PASS is not capture. `scripts/verify-post-upgrade-live-capture.sh` re-runs identity then requires `session_started` and `prompt` from an isolated throwaway `TRACEARY_DB_PATH`. Gemini `IneligibleTierError` is skip-with-reason, not a silent pass. Leaves parent #2251 open.

## [v0.47.0] - 2026-08-21

### Fixed
- **Large-store `doctor --fix` honors one shared 45s wall (#2231)** — requeue and drain no longer take a fresh 45s deadline each; the wall is checked before every record claim (an in-flight replay still finishes: one-record slack), the action always reports `remaining=`, and once the apply wall is spent later auto-fixes print `skip: doctor --fix wall exhausted` instead of silently overrunning to ~451s. Leaves parent #2230 open.
- **`grok-transcript` `doctor --fix` reports leftover jobs (#2232)** — the Action re-scans the queue after drain and prints `remaining=` / `failed=` (attempts>0); failed jobs stay on disk for operator attention instead of a successful relaunch looking like a clean drain. Leaves parent #2230 open.
- **`grok-hooks` no longer PASSes on a listed-but-undispatched plugin (#2233)** — the Grok 1.0.5 `inspect --json` `hooks[]` entry for the plugin manifest (`hookType=file`, event `(plugin)`) is a listing, not a dispatched hook, and dispatching only user-level hooks now WARNs that the plugin hooks are installed but absent from the dispatched list. Leaves parent #2230 open.
- **`kimi-hooks` WARNs that SessionEnd is unobserved on Kimi Code 0.38.0 `-p` (#2234)** — the manifest declares all ten events, but `-p` sessions record `session_started`/`prompt`/`transcript` and never `session_ended`; doctor no longer claims verified 10-event coverage, and the support matrix keeps SessionEnd available, not verified. Leaves parent #2230 open.
- **Claude SessionEnd cancellation markers resolve when the session already ended (#2235)** — the large-store filesystem inspect no longer passes a nil session lookup; a bounded `EndedSessionInspector` (`mode=ro`, session-id keyed against the `sessions` primary key, no event bodies or dbstat) classifies such markers Resolved so the existing `--fix` cleanup applies; markers without an ended session row stay actionable. Leaves parent #2230 open.
- **Gemini ineligible-tier accounts no longer look like a verified prompt capture (#2237)** — `gemini-host-eligibility` WARNs on `IneligibleTierError` (no FixCommand); the Gemini `prompt` cell stays `wired` with an ineligible-tier caveat. Eligible accounts still capture; Traceary cannot change Google account eligibility. Leaves parent #2230 open.
- **Leftover Claude `--scope local` installs get an operator-guided FixCommand (#2236)** — the `claude-plugin-local-leftovers` WARN now prints `traceary doctor --fix --dry-run --client claude`; the dry-run lists every leftover path and apply is a print-only no-op. Claude's inventory is still never rewritten, and user-scope / marketplace installs are untouched. Leaves parent #2230 open.
- **Codex `codex exec` probes documented as requiring a trusted git directory (#2238)** — docs now name the exact host error ("Not inside a trusted directory and --skip-git-repo-check was not specified.") and the working probe shape: `-C <git-root>` with a throwaway `TRACEARY_DB_PATH`, no `--skip-git-repo-check` or `-a never`. The smoke runtime probe keeps its git-root `-C` and now isolates hook writes in a throwaway store; `session_ended` is still never synthesized for Codex. Leaves parent #2230 open.

### Docs
- **Markdown and landing HTML aligned with the current CLI and the 2026-08-21 probes (#2239)** — verification commands are `traceary list --kind …` / `--failures` (no `list events` subcommand); the host-coverage matrix Verification column regenerates from `matrix.json`; Grok/Kimi probe notes say plugin 0.46.0; the landing matrix marks Grok 1.0.5 cells available (no plugin-hook dispatch) and drops unobserved SessionEnd claims for Kimi; integration guides call the Grok/Kimi hook sets declared, not live-verified, and `doctor --fix` spool drain is documented as 200-record rounds under the shared 45s wall. No runtime or doctor behavior changed. Leaves parent #2230 open.

## [v0.46.0] - 2026-08-21

### Fixed
- **Large-store `doctor --fix` drains the hook spool after requeueing dead letters (#2207)** — requeued records are drained in the same run instead of being left pending; `doctor --inspect` stays filesystem metadata (no dbstat). Leaves parent #2208 open.
- **Grok doctor FAILs a missing local plugin Source and coverage marks Grok 1.0.5 plugin hooks as available, not wired (#2209)** — a deleted source no longer PASSes doctor; no `session_ended` synthesis is attempted. Leaves parent #2208 open.
- **`memory inbox cleanup` / `list --quality low --limit N` selects up to N hygiene hits (#2210)** — cleanup no longer returns 0 while hygiene lists candidates. Leaves parent #2208 open.
- **Kimi `session_ended` is demoted to available on 0.38.0 `-p` (#2206)** — the plugin still declares SessionEnd, but no synthesis records a boundary the host never fires. Leaves parent #2208 open.
- **Stale-process WARNs get a 15-minute age floor for stale binaries, including `version=unknown` (#2211)** — hook-duration children no longer warn; the retired `mcp-server` process has no floor. Leaves parent #2208 open.
- **Codex runtime smoke probe uses `exec -s read-only` (#2213)** — the rejected `-a never` flag is gone; the probe stays opt-in. Leaves parent #2208 open.
- **Doctor FixCommand and hints match the post-upgrade docs (#2214)** — Claude suggests `claude plugin update traceary@traceary-plugins`; Gemini points at the install script instead of `gemini extensions update`. Leaves parent #2208 open.
- **Gemini install script skips the hooks install when already present and pins `--project-dir` to the repo root (#2215)** — tracked `.gemini/settings.json` no longer gets key-order-only churn. Leaves parent #2208 open.
- **`report --limit` warns it is a page-size alias, not `list --limit` (#2216)** — the deprecated alias prints a notice; report JSON is unchanged. Leaves parent #2208 open.

### Added
- **Doctor surfaces leftover Claude `--scope local` installs in deleted worktrees (#2212)** — the additive store-independent `claude-plugin-local-leftovers` check reads only `~/.claude/plugins/installed_plugins.json` and WARNs with a count plus a bounded sample of enabled local Traceary rows whose project directory is gone. No auto-fix; Claude's inventory is never rewritten, and the user-cache `claude-plugin-cache` / `claude-plugin-version` checks stay PASS. Leaves parent #2208 open.

## [v0.45.0] - 2026-08-20

### Fixed
- **`doctor --fix` prunes the accepted compact rollback copy for that run (#2184)** — in-flight `*.work-journal` is never deleted; abandoned leftover journals are cleaned or surfaced. Compact stdout JSON is unchanged. Rollback is not auto-deleted on `committed`. Leaves parent #2188 open.
- **First CLI `search` after idle no longer reproduces the 83s first-open on a complete post-v0.44.1 generation (#2185)** — re-measured; remaining first-open is in the warm ballpark. Search JSON is unchanged. Leaves parent #2188 open.
- **Hook spool backlog drains inside a bounded `doctor --fix` (#2151)** — extra drain rounds run under the existing wall clock. Counter JSON shape is unchanged. Leaves parent #2188 open.
- **`doctor --fix` resolves Claude SessionEnd cancellation markers whose sessions later reached `session_ended` (#2153)** — markers older than 14d are GC'd; per-session newest is kept; un-ended sessions stay. Leaves parent #2188 open.
- **Doctor spool counters name their unit and pin `--db-path` on store hints (#2154)** — metadata-only reports files; full doctor reports decoded records plus filesystem pending files. Store-independent checks say so. Leaves parent #2188 open.
- **Doctor WARNs on stale Traceary binaries and retired `mcp-server` processes (#2155)** — pid, version, age, and reap guidance; silent PASS when none. The target binary is never executed. Leaves parent #2188 open.
- **Hygiene scan retro-hides stored pre-v0.43 echo candidates (#2152)** — `low_quality_candidate` applies the #2112 echo detector and #2020 structural-non-prose set to extracted, compact-summary, and remember-intent payload echoes. Cleanup dry-run lists; `--apply` rejects. Leaves parent #2188 open.
- **Gemini extension install copies the previous package aside before uninstall (#2156)** — each `gemini` call is bounded by `TRACEARY_GEMINI_TIMEOUT`; failure or timeout restores the copy. Matching `--ref` installs from the checkout. Leaves parent #2188 open.

### Docs
- Codex headless refresh documents local-path marketplace roots (`codex plugin marketplace list` then sync + `codex plugin add traceary@traceary-marketplace`) (#2157). Leaves parent #2188 open.
- Claude plugin update documents headless `claude plugin update traceary@traceary-plugins` for user and local scopes (#2158). Leaves parent #2188 open.

## [v0.44.1] - 2026-08-20

### Fixed
- **Default `store compact` completes the search projection before returning (#2163)** — the exclusive lease is held through rewrite and projection `complete`. Same-process exclusive holders open SQLite without a second LOCK_SH. Compact stdout JSON is unchanged. Leaves parent #2187 open.
- **Operator CLI open does not fail SQLITE_BUSY in ~1s on an already-current schema (#2186)** — migrate skips DDL when the catalog is applied; `search` / `report` / `list` retry SQLITE_BUSY for 15s. Hook `sqliteBusyTimeout` stays 1000 ms. Search JSON is unchanged. Leaves parent #2187 open.

## [v0.44.0] - 2026-08-19

### Fixed
- **`--client hook` no longer inherits the 8s hook soft deadline (#2174)** — only the `hook` subcommand is a hook invocation. `report --client hook` uses the ordinary CLI context (signals only). Leaves parent #2126 open.
- **Filterable no-match with an empty post-cutover tail no longer walks workspace events (#2178)** — when a required trigram is absent, candidates are only `sequence > high_water`. An empty tail returns immediately; a non-empty tail is materialized from the sequence PK before joining events. Decode remains the match authority. Leaves parent #2126 open.
- **Filterable no-match skips fingerprint GROUP BY when a required trigram is absent (#2176)** — AND of 3-gram fingerprints cannot match if any posting is empty; the candidate SQL keeps only the post-cutover tail. Decode remains the match authority. Leaves parent #2126 open.
- **Complete search-projection inventories the post-cutover tail on store open (#2173)** — `sequence > high_water` is fail-open-decoded today; CatchUp on a complete generation fingerprints a bounded tail and advances `high_water` without a rebuild. Decode remains the match authority. Leaves parent #2126 open.
- **Filterable session search no longer LIKE-scans every summary (#2170)** — candidates come from `search_projection_session_keywords` via `idx_search_projection_session_keywords_by_kw`. Filter/order use `sessions.started_at_norm`. Unfilterable short queries keep the summary LIKE walk. Search JSON shape is unchanged. Leaves parent #2126 open.
- **Store Initialize no longer scans event history for workspace-observation catch-up (#2169)** — after a 0-row batch, `workspace_observation_catchup_state.exhausted` skips later opens. Remaining batches order by `created_at_norm DESC` (not `ts_norm(created_at)`). Leaves parent #2126 open.
- **Filterable no-match search no longer walks inventoried event history (#2167)** — fail-open is only the post-cutover `sequence > high_water` tail. Inventoried rows without fingerprints are skipped. Decode remains the match authority. Leaves parent #2126 open.
- **Post-compact non-payload amplification: drop superseded events indexes and name the session-keyword exemption (#2129)** — migration `000071` drops `idx_events_created_at`, `idx_events_session_created_at`, `idx_events_session_created_at_id_desc`, `idx_events_workspace_created_at`, and `idx_events_source_hook_time` (readers stay on the `created_at_norm` family). `search_projection_session_keywords` remains counted in the index-family budget and is not evictable; `doctor` `search-projection-budget` WARN names that family. Leaves parent #2126 open.
- **Filterable `search` no longer walks total event history to apply fingerprints (#2127)** — candidates come from `literal_search_fingerprints` (index `idx_literal_search_fingerprints_by_fp`) plus the post-cutover / never-inventoried tail. Decode remains the match authority; the pre-filter stays fail-open; unfilterable short queries keep the events walk. Search JSON shape is unchanged. Leaves parent #2126 open.
- **`report` window loads no longer wrap filter columns in `ts_norm` or re-scan with OFFSET (#2128)** — sessions and usage persist `started_at_norm` / `observed_at_norm` (same lexical form as `events.created_at_norm`); pages use keyset `(norm, id)` instead of `LIMIT/OFFSET`. Usage workspace tally counts the same interval as the usage page (JSON shape unchanged; values may drop rows outside the window). Empty norms are stamped in batched store-open catch-up. Leaves parent #2126 open.
- **Exclusive-wait timeout no longer cancels the compact rewrite (#2161)** — the 5-minute wait context applies only to exclusive acquire and is cancelled as soon as acquire returns. Inspect, plan, copy, and swap stay on the caller context. Leaves parent #2126 open.
- **Extract workers back off while compact waits for exclusive (#2150)** — a compact-pending marker next to the lease file is written before exclusive wait. Workers finish the current job and do not start the next. Exclusive timeout names holders (`pid=` / `command=`) via `lsof` when available. Default exclusive wait is five minutes so one in-flight extract can finish. Leaves parent #2126 open.
- **Shared store-lease acquisition is bounded and fails fast on same-process exclusive self-deadlock (#2149)** — shared acquire uses the same 60s default as exclusive (caller deadline still wins) and prints wait lines. Same-process exclusive holders fail fast with the lock path. Pre-copy windows (`inspect_gate`, `exclusive_lease`, `inspect_reclaim`, `plan`) plus `planned` make stalls visible before `copy_intent`. Leaves parent #2126 open.

## [v0.43.0] - 2026-08-18

### Fixed
- **Interrupted `store compact` no longer bricks the next run (#2118)** — a pre-publication journal (`planned` / `copy_intent` / `copy_retry_intent` / `candidate_prepared`) whose source identity has moved is abandoned (candidate removed) and the same invocation plans fresh. `doctor` WARNs on in-flight journals; `--fix` applies the same abandon. `swap_intent` and later are unchanged. SIGINT during build best-effort journals `abandoned`.
- **`doctor` counts orphan hook-spool `*.tmp` leftovers as `stale_inflight` and prunes them after 14 days (#2115)** — files older than 1h enter the existing counter; `doctor --fix` / `--dry-run` add `pruned_tmp=`. Fresh write-rename temps are neither counted nor deleted.
- **`store compact --projection-rebuild` JSON carries `result_kind` (#2111)** — start/replace emit `generation`; matching-hash resume emits `run`. Existing fields stay. Branch on `result_kind`; do not sniff the shape. `--projection-abort` is unchanged.
- **Default `doctor` reports O(1) reclaimable pages and projection generation on ≥2 GiB stores (#2110)** — `mode=ro` reads `page_count` / `page_size` / `freelist_count` plus the `search_projection_state` singleton. `store-size` no longer calls growth unknown when those pragmas answer it. `store-capacity` stays skip; event bodies, dbstat, and migrations stay unread. Invalid sparse fixtures fail-soft.
- **`store compact` exclusive lease acquisition times out instead of polling forever (#2120)** — default wait is 60s with a named lock-path error and stderr wait lines. An idle same-process shared flock still blocks exclusive until that pool is closed; the timeout makes the hang fail fast.
- **`store compact` prints phase and replica-build progress on stderr (#2119)** — each journal phase emits a line; the build phase reports replica bytes versus the destination estimate about every 10s. stdout JSON is unchanged.
- **Extraction hides instruction-echo, mid-sentence fragments, and JSON payload echoes (#2112)** — numbered/bulleted imperative list items, lowercase clause continuations, and JSON object/array literals route to `extracted-hidden`. Payload echoes stay hidden even on remember-intent; other remember-intent facts stay visible.
- **Fresh/empty stores no longer WARN on first-run projection maintenance (#2113)** — `no source events to project` and `amplification sample below minimum` log at DEBUG when the store has no generation and no sample. The same conditions stay WARN on a populated store.
- **Root unknown-command errors and `--index-family-bytes` help follow `ui.language` (#2114)** — `traceary nosuchcmd` uses the same catalog as unknown subcommands (suggestions stay). `store compact --help` no longer leaves `--index-family-bytes` in English-only.
- **`doctor --fix` drains transient dead-letter requeue under the 45s wall (#2109)** — the 200-record batch cap remains, but batches loop until the spool is empty or the fixer wall clock is exhausted. `--dry-run` previews the full planned requeue count. Fixes-line counters are unchanged.

### Removed
- **`traceary hooks guide` (#2125)** — invocations fail as an unknown subcommand (non-zero, no `DEPRECATED` notice; owner exception in #2108). `hooks install --dry-run` prints `Expected config path: <resolved>` on stderr; stdout stays the pasteable config. Client notes stay in `docs/hooks/README.md`.
- **`traceary report workspace-identity` (#2124)** — invocations fail as an unknown subcommand (non-zero, no `DEPRECATED` notice). `doctor --json` adds a `workspace_identity` block (coverage, conflict pairs, sources, samples, aliases, derived `exact_delivery`). Text doctor is unchanged except the `workspace-aliases` hint. Large-store default doctor still skips the SQLite identity query. `report` itself stays. The optional `--include-heuristic` body scan is gone with the leaf.
- **`traceary memory decay` (#2123)** — invocations fail as an unknown subcommand (non-zero, no `DEPRECATED` notice; owner exception in #2108). Session-end hooks apply decay when `TRACEARY_MEMORY_DECAY` is on (default). The operator trigger is `traceary doctor --fix`. Recovery is `memory inbox restore`.
- **`traceary session gc` and `traceary session repair-one-shot` (#2122)** — both fail as unknown subcommands (non-zero, no `DEPRECATED` notice). Stale still-open sessions are closed by hook opportunistic GC and `traceary doctor --fix` (24h window). The custom `--stale-after` knob is gone. Historical one-shot rows stay as recorded.

### Docs
- Host update paths for Gemini, Antigravity, and Codex match the v0.42 dogfood workarounds (#2116). Gemini uses `scripts/install-gemini-extension.sh` (tag-pinned, `--consent`, uninstall-first). Antigravity documents rsync / `agy plugin install`. Codex documents headless `codex plugin add` and the local-path `marketplace upgrade` limitation.
- README quickstart samples no longer show the removed `timeline` / `tail` commands (#2117). Use `list --blocks` / `list --follow`.

## [v0.42.0] - 2026-08-17

### Fixed
- **`memory inbox list` discloses the candidate pool size (#2064)** — text mode prints `showing N of M candidates (source split)` after the page, including `extracted-hidden` unless `--source` is set. JSON stays the existing item array.
- **Extraction hides orchestration progress narration (#2063)** — sprint/wave status, markdown status-table rows, scratch-path lines, and `ephemeralMessage` envelopes are routed to `extracted-hidden` (`transient_status`). Durable always/never/must facts stay visible.
- **Unreviewed extracted memory candidates now carry a 30-day TTL (#2062)** — `expires_at` is stamped at propose time and backfilled on `memory decay --apply`. Decay clocks `created_at` (not `updated_at`). `remember-intent` / `manual` / `compact-summary` stay exempt. Dry-run counts include `backfilled=`.
- **`store search-projection status` no longer walks dbstat (#2059)** — physical bytes come from the doctor InspectCapacity sidecar cache (`physical_evidence.status=cached`) or are immediately `unavailable`. Lifecycle fields stay on the control snapshot. Target is low-second answers on large stores.
- **Parked search-projection catch-up no longer warns on every command (#2058)** — the skip WARN is rate-limited to once per 24h per store. `doctor` and `store search-projection status` still always show the parked reason. Recovery text names `start` then `resume --until-complete`.

### Removed
- **`traceary store search-projection` (#2077)** — start/resume/status/abort/probe fail as unknown subcommands (non-zero, no `DEPRECATED` notice). Parked failed recovery is `doctor --fix` (start if needed, then bounded resume). `doctor --fix` does not drive a healthy in-flight rebuild. A new generation, a matching-hash in-flight resume (`rebuilding` or drifted/cleanup), or a hash-mismatch replace is `store compact --projection-rebuild` (same budget flags, including `--index-family-bytes`). Abort is `store compact --projection-abort`. Start/replace print generation JSON (`generation_id`); matching resume prints the run-result JSON (`batches` / `progress` / `stop_reason`). Status and budget stay on `doctor` (`search-projection-parked` / `search-projection-budget`). Large-store default doctor still does not open SQLite or walk dbstat.
- **`traceary replay` (#2078)** — invocations fail as an unknown command (non-zero, no `DEPRECATED` notice). Period reading is `report` / `context` / `list`. Machine-portable export is `bundle export`. This supersedes the earlier cli-stability re-keep and retracted #2060.
- **`traceary store init` (#2076)** — invocations fail as an unknown subcommand (non-zero, no `DEPRECATED` notice). Empty stores still auto-init on first write or `doctor`. Data-dependent offline migrations apply via `doctor --fix` (can take minutes). Large-store default doctor stays metadata-only and does not open SQLite for this check.
- **`traceary store workspace-alias` (#2075)** — add/list/remove fail as unknown subcommands (non-zero, no `DEPRECATED` notice). Use `doctor --alias-add` / `--alias-remove` / `--alias-list` (same reviewed-alias rows). Default doctor inspect is unchanged except an additive `workspace-aliases` PASS check (alias/conflict counts; conflicts do not change doctor exit). `doctor --fix` does not invent aliases.
- **`traceary store archive` and `traceary store retention` (#2074)** — create/verify/restore and `retention files plan|apply` fail as unknown subcommands (non-zero, no `DEPRECATED` notice). Use `store compact --archive` / `--archive-verify` / `--archive-restore` (same verify-before-delete) and `store compact --retention-plan` / `--retention-apply` (same plan / `--confirm-plan-id` window). Default `store compact` rewrite is unchanged. Hooks still run archive-then-gc internally.
- **`traceary session handoff` (#2073)** — invocations fail as an unknown subcommand (non-zero, no `DEPRECATED` notice). Use `traceary context --handoff` (same TRACEARY HANDOFF labels) or `traceary context --compact-only` (same resume summary; `--recent` defaults to 3). Default `context` stays raw events + `--json`. Hooks still build the compact line internally.
- **`traceary store capacity` (#2072)** — invocations fail as an unknown subcommand (non-zero, no `DEPRECATED` notice). Use `traceary doctor` (additive `store-capacity` check). Large-store default doctor stays filesystem-metadata-only and does not open SQLite or walk dbstat.
- **`traceary memory list` (#2071)** — invocations fail as an unknown subcommand (non-zero, no `DEPRECATED` notice). Use `traceary memory search --all` (same List backend, filters, default workspace scope, ordering, and `--json`). `--all` cannot be combined with a query term.
- **`traceary hooks print` (#2070)** — invocations fail as an unknown subcommand (non-zero, no `DEPRECATED` notice). Use `traceary hooks install --dry-run` (same generated config bytes; `--client` / `--traceary-bin` / `--matcher`).
- **`traceary timeline` (#2069)** — invocations fail as an unknown command (non-zero, no `DEPRECATED` notice). Use `traceary list --blocks` (same gap-detected blocks, scan-cap disclosure, and `workspace_breakdown` JSON). `--gap` moved onto `list`.
- **`traceary tail` (#2068)** — invocations fail as an unknown command (non-zero, no `DEPRECATED` notice). Use `traceary list --follow` (same stream, filters, and rendering). `--follow-session` moved onto `list`.
- **`traceary sessions` (#2061)** — including `--snapshot` / `--snapshot --json`. Invocations fail as an unknown command (non-zero, no `DEPRECATED` notice). Use `list` / `search` / `context` / `report` / `session handoff`. Internal session List stays for hook workspace canonicalization.
- **`traceary session latest` and `traceary session list` (#2057)** — both fail as unknown subcommands (non-zero, no `DEPRECATED` notice). Use hook `[Traceary] Session <id>`, `list` / `search` / `context`, and `report`. Internal Active/Latest/List queries stay for handoff, hooks, and context.

### Docs
- Grok plugin Update checkout follows the running CLI version (`traceary -v`), matching the install clone pin (#2065).

## [v0.41.0] - 2026-08-17

### Added
- **Search-projection catch-up pages cleanup and parks when it cannot advance (#2010)** — stalled catch-up no longer burns the 1s default wall budget on a no-progress cleanup loop. After N empty cleanup pages the generation parks with a recovery command.
- **Session latest-event ranking and `sessions --snapshot` skip full-body scans (#2011)** — lineage and snapshot reads use indexed metadata rather than walking every event body.
- **Compact can run when a same-volume replica cannot fit (#2008)** — `store compact` accepts `--work-dir` for an external-volume copy-filter, estimates dest-sized preflight bytes, and can fall back to in-place `incremental_vacuum` when a replica still cannot fit. JSON reports `rollback_retained=false` for the in-place path. Destructive apply on a live multi-GiB store is not a release gate.
- **Hook-state residue GC (#2017)** — stale per-PID `<host>-<pid>[-repo]` directories and aged SessionEnd diagnostics are removed on a budgeted opportunistic path and via `doctor --fix`.
- **Hook spool dead-letter prune (#2007)** — `doctor --fix` deletes spool files older than 14 days; doctor warns when the dead-letter pile is large.
- **Grok transcript leftovers expire after 30 days (#2009)** — drain classifies unavailable/malformed jobs and expires aged pending work instead of replaying it forever.
- **golangci `gofmt` formatter is required (#2021)** — lint fails on unformatted Go, including `gofmt -s` simplify.

### Fixed
- **Ending a parent session closes still-open children (#2012)** — child `Session.End()` uses `TerminalReasonSuccess` so the parent boundary is complete.
- **`stop_hook` usage observations carry wall time (#2013)** — usage timestamps are no longer an empty epoch.
- **Timeline and replay walks are bounded on `created_at_norm` (#2014)** — a scan cap plus `coverage=partial` (block limit, scan cap, or both) replace unbounded newest-first scans.
- **`dbstat` inspections are cached and time-bounded (#2015)** — sidecar cache plus a 3s budget so large-store capacity/doctor paths do not open-endedly walk dbstat.
- **Store-compact reminder is rate-limited (#2016)** — reclaimable-bytes reminder is not re-emitted more than once per 24h.
- **Large-store `doctor` still emits host hook and config checks (#2006)** — at or above the 2 GiB `metadata_only_large_store` threshold, host-file probes run without opening that SQLite file.
- **`report` keeps excluded usage observations out of JSON (#2018)** — workspace tallies that cannot be attributed stay text-only (`json:"-"`) with an explicit scan note.
- **Claude usage counters accept camelCase (#2019)** — `inputTokens` / `outputTokens` / `cache*` parse; host coverage docs record that Grok `Stop` is availability-only.
- **Remember-intent extraction drops code and heading fragments (#2020)** — structurally non-prose facts (diff hunks, struct tags, markdown headings, `--flags`) are not stored even for remember-intent.
- **Diagnostic CLI exits no longer wrap as `failed to execute` (#2024)** — `ExitCoder` errors (doctor warn/fail, hook consolidation) keep their operator-facing message. `store search-projection` help is localized.

### Docs
- Install clone examples pin to the running CLI version (#2023).
- Public `store archive` / `capacity` / `retention files` / `search-projection`, `session gc` / `repair-one-shot`, `bundle`, and `memory decay` commands are in the bilingual CLI reference (#2004).
- Landing and integrations README add Grok Build and Kimi Code and align compact/prompt cells with the hook-coverage matrix (#2005).
- Committed the v0.40 Gemini dogfood `.gemini/settings.json` (10s + usage generation) (#2022).


## [v0.40.0] - 2026-08-16

### Added
- **Retention-plan exclusions name the first failing allowlist condition (#1762)** — each excluded raw-body row reports one of `not_transcript` / `already_discarded` / `session_missing` / `session_active` / `within_retention` / `uncovered` in that order. The exclusion set is bounded to available+active-session or available transcripts. Plan JSON is sorted by `x-traceary-order`, not lexically.
- **Orphan discovery sees never-ending active sessions' pre-cutoff tails (#1724)** — a third source, opt-in via `RetentionCutoff`, finds sessions that stay continuously active (so they never match ended-or-stale) but still hold uncovered events older than the compact cutoff. Folding stops at the last pre-cutoff event; later activity starts a new range.

### Fixed
- **`content-event-reliability` duplicate identity now agrees with `store dedupe content-events` (#1701)** — the diagnostic excludes rows the retention pruner has emptied from grouping, matching the repair command's `dedupeEligibilityFilter`. Previously, retention-emptied prompt/transcript rows all carried the same marker body and could hash into one phantom duplicate group the repair command never touched. Ledger-held rows still count toward the diagnostic (they still take part in grouping; the repair command just never archives them) — see `docs/storage/README.md` for the eligibility-vs-archivability distinction. Scratch: a real SQLite store with a genuine duplicate pair plus several retention-emptied rows drives both the shipped `doctor` command and the shipped dry-run, and their duplicate counts agree.
- **Large-store `doctor` still reports host package identity (#1970)** — the bounded `metadata_only_large_store` early return now includes the `*-plugin-version` family plus the native Grok/Kimi plugin activation checks, produced from host manifests, host plugin caches, and host CLI probes only. `scripts/verify-post-upgrade-plugin-refresh.sh` can therefore run the post-upgrade gate against a live store at or above the 2 GiB bounded-doctor threshold instead of needing `--skip`. The store is still never opened.
- **Attestation verify does not false-fail on `SQLITE_BUSY` (#1969)** — a busy SQLite error is no longer classified as an undetermined attestation chain.
- **Content-event dedupe identification continues after one unreadable body (#1699)** — undecodable / unavailable bodies are skipped rather than aborting the scan.
- **Grok plugin version is read from `~/.grok/installed-plugins/*/integrations/grok-plugin/plugin.json` (#1974)** — doctor no longer misses the official install root.
- **Dedupe apply failures carry the compact run id (#1702)** — `ContentEventDedupeApplyError` includes `RunID`; compact mints a unique `compact-copy-filter-<hex>` id. The retired `store dedupe content-events` apply CLI is not restored.
- **Transcript-only discard docs match the SQL (#1797)** — discard stays transcript-only; per-record accrual is documented, not widened.
- **Payload backfill orders by `ts_norm(started_at) DESC, run_id DESC` (#1815)** — lexical `started_at` is no longer the sort key.
- **Unknown `events.body_codec` values are a doctor finding (#1760)** — Option 1: report only. NULL `body_codec` is pre-codec identity, not unknown. Supported codecs come from the same switch as `decodePayload`.
- **`HydrateCommandAudits` is O(1) schema + `json_each` (#1730)** — still checks codec, integrity, and size.
- **Gemini managed hook generation is refreshed by `doctor --fix --client gemini` (#1971)** — package vs managed generation (5s vs 10s) is no longer left stale after upgrade.
- **Rehearsal WAL autocheckpoint disable is typed and retried once (#1780)** — `{stage:exec|read|value}` plus one retry instead of a silent skip.
- **Payload-rehearsal rollback verification honours `--wall-time-limit` as remaining budget (#1858)** — context cancellation is not classified as tamper; post-mutation verify uses `context.WithoutCancel`.
- **Retention apply rechecks against the plan's persisted `cutoff_at` (#1763)** — apply cannot drift to a later wall-clock cutoff than the plan.
- **Compact `--force` cover folds oldest orphan ranges first (#1721)** — `ForceCoverSafeToDelete` replaces the all-or-nothing `Complete()` gate. Deletion proceeds when leftover ranges are entirely newer than the cutoff, even with `HasMore`. Recorded compact markers cannot hide older ended/stale ranges.
- **Orphan consolidation reuses one read-only handle per pass (#1722)** — `Database.WithReadScope` plus an unexported context `readScope` so Discover + LoadMaterial do not open a connection per candidate.
- **Dedupe archive keeps payload codec columns (#1744)** — migration 67. Compact no longer drops `event_content_dedupe_archive`; a 90-day `archived_at` trim remains (#1982).
- **Doctor expected Codex hook count is 10, including `usage` Stop (#1975)** — the package really ships ten hooks; this is a contract correction, not a trust rewrite.
- **Hook memory-extract sidecars are drained (#1981)** — doctor warns on orphan locks / aged temp files and `FixFunc` removes only after `TryLock`.
- **Claude SessionEnd diagnostics record `db_path` and GC stale markers (#1972)** — 3-way classify of leftover state.
- **Grok transcript jobs retry across processes instead of going terminal-unavailable (#1973)** — bounded cross-process retry on the queue.

### Docs
- Transcript-only discard scope and per-record accrual (#1797).

## [v0.39.0] - 2026-08-16

### Added
- **Release gates are evaluated on a fixture store (#1873)** — the four ratios, refinement coverage, and wake boolean run automatically (`go test` and `go run ./cmd/repo-tooling release evaluate-gates --db COPY`). The five #1620 absolute byte counts are measurements on corpus “maintainer store 2026-08-11 uncompressed #1620” and never fail a release. Peak rebuild / recent-index structure stay with #1751 / #1753. The default live store is refused. Operator-facing “rebuild” means the search-index family. See `docs/release/gates.md`.

### Fixed
- **Remaining production age-delete SQL compares timestamps with `ts_norm` (#1720)** — empty-session delete, expired-memory delete, memory-edge `valid_to`, stale extracted decay, and their preview counts wrap both sides. `T00:00:00.5Z` vs cutoff `T00:00:00Z` is kept; `T00:00:00Z` vs cutoff `T00:00:00.5Z` is deleted. Driven through `CollectGarbage` (the compact work-copy path), not a hand-written `DELETE`.
- **Memory-hygiene scan tests no longer depend on a 1ms wall-clock budget (#1771)** — the partial (revision-churn) and cannot-progress branches drive a fake clock and use a one-hour `MaxDuration` so `context.WithTimeout` cannot expire first. Scratch: both cases plus `go test ./application/usecase/ -count=50`.
- **`go test ./presentation/cli/ -race` no longer reports a data race on export-test seams (#1698)** — `Set*Func` seams are `atomic.Pointer` slots, so a serial test can replace them while a parallel test still reads `resolveDBPath` / `userHomeDirFunc`. Production never writes the slots. Scratch: a concurrent replace-vs-`resolveDBPath` test plus two `-race -count=1` package runs report no `DATA RACE`.

## [v0.38.0] - 2026-08-16

### Fixed
- **Content-event dedupe does not CASCADE-delete a command audit (#1862)** — a prompt/transcript that carries `command_audits` stays in the cluster (so proximity does not split) but is never archived or deleted. Apply's last-line guard skips the same rows if a plan is stale. Scratch: attach an audit to the later transcript of a pair, apply, the audit and that event remain; ordinary prompt duplicates still move.
- **Content-event dedupe repoints session-refinement coverage endpoints (#1777)** — apply rewrites `covers_from` / `covers_to` to the kept twin in the same transaction as the event delete, so `SaveIfAdvances` is not frozen by a missing join. Live store (`sqlite3` `mode=ro`, 2026-08-16): 9 refinements, 0 dangling endpoints. Scratch: `DedupeContentEvents` apply then `SaveIfAdvances` to a later unique turn succeeds.
- **Hook session-bound markers no longer alias `a/b` and `a:b` (#1716)** — `ended`, `wake-injected`, and `active-subagents` file names are `client-` plus `sha256(client + NUL + raw session id)`. A leftover `client-a_b` from the old sanitiser is not a hit. Scratch: mark `a/b` ended; `a:b` is not already recorded.
- **Grok Stop/queue persist the readiness-read turn and do not finalize `recorded` without a write (#1713)** — Stop and the transcript worker pass the blocks `inspectGrokTranscript` just read to `runHookTranscriptWithBlocks` instead of re-extracting the wire log. The worker finalizes `recorded` only when that persist returns `recorded=true`; a fail-soft skip leaves the job pending. Immediate Stop schedules the durable worker when nothing was written. Scratch: `hook grok stop` then a removed `updates.jsonl` still leaves one `kind=transcript` row with the first-read text.
- **Log reports insert vs exact redelivery and returns the canonical id (#1710)** — `EventUsecase.Log` / `Audit` return `EventWriteResult`. Shared `saveEventTransaction` stamps the persist outcome on the in-memory event so a redelivered hook gets the existing row's id, not the discarded constructed one. Scratch: two `Log` calls with the same `event_id:` delivery leave one `events` row and the second result's id equals the first.
- **Growing Kimi turns leave one final transcript row (#1697)** — a later Stop for the same wire turn ID with a new fingerprint appends the longer body, then deletes the previous transcript id from the marker. Delete failure and two-field `#1681` markers fail open (the new row stays; the old row is left). Scratch: `hook kimi stop` then a longer same-turn payload leaves one `kind=transcript` row that contains the appended text.
- **Spooled and generic Kimi transcript recording inherit the turn guard (#1696)** — `hook transcript kimi` and spool replay of `command=transcript` now go through the same per-(session, wire turn, fingerprint) guard as `hook kimi stop`. Live store (`mode=ro`, 2026-08-15): 249,042 `source_hook=stop` / `kind=transcript` / `agent=kimi` rows (`client` is `hook`). `hook_deliveries` has no Kimi `stop` rows, so spool vs live cannot be split there. Fail-open and growing-turn recording are unchanged.

## [v0.37.0] - 2026-08-15

### Changed
- **A compact-plan-then-status WAL pair is a status sidecar, not a plan bug (#1848)** — scratch: `compact plan` leaves no `-wal`/`-shm`; `search-projection status` then leaves 0-byte WAL + 32 KiB SHM on both sequences. `sqliteDSN` sets `journal_mode=WAL`. #1845 already recovers that pair. No new checkpoint. See `docs/research/compact-plan-status-wal.md`.
- **The unread recent FTS is retired (#1842)** — `search_projection_recent_fts` is write-only after `8cae0ab0`. Scratch (120 notes): decode-walk p50 ~3.7–4.4 ms vs a comparison trigram FTS ~26–33 µs. The index does not earn 9 GB of unread postings (#1620). Migration 066 drops the writer triggers (no multi-GiB DROP on open). `store compact` drops the virtual table on the work copy. `--index-family-bytes` still defaults to 1464 MiB and now targets what remains. Fingerprints and the session tier stay. See `docs/research/search-projection-recent-fts.md`.
- **Session-tier search stays exact-keyword + LIKE (#1756)** — a unicode61+porter FTS was measured and not added. `LIKE '%deploy%'` already matches `deployed`. Scratch (2,009 summaries): LIKE recall 1.00 on the labeled set; compare FTS costs 290,816 bytes against a 352,256-byte family. No second, unbudgeted index. See `docs/research/search-projection-session-tier-index.md`.
- **`--recent-age` is kept; the committed measurement names when it binds (#1755)** — retention is `max(age, byte)`. Dense scratch: byte (2026-06-20) wins over 30d. Quiet scratch: empty byte cutoff, age wins. Capacity-pressure stores do not need the flag; quiet stores still can. Removal needs the admin deprecation window. See `docs/research/search-projection-recent-age.md`.

### Fixed
- **Index-family budget verdict falls back to the family total (#1835)** — `-1` stays unknown. When the 3s split times out but `physical_bytes` is available, `store search-projection status` reports a coarse 0/1 against that total. Cutover persists the same fallback so doctor still sees a complete-generation verdict. A silent `-1` without `physical_evidence.reason` is a test failure. See `docs/research/search-projection-budget-verdict.md`.
- **Recent-cutoff derivation is row-capped, not 2s-timed (#1807)** — the newest-first prefilter walks at most 20,000 rows so a large store still gets a cutoff. A sample that never crosses the walk ceiling keeps the oldest sampled timestamp instead of falling back to age-only. Cancel and query errors still degrade. No new flag. See `docs/research/search-projection-recent-cutoff.md`.
- **`fts_logical_bytes` counts integer columns as 8 bytes, not decimal digits (#1787)** — FTS5 shadow integers (`segid`, `pgno`, `docsize.id`, integer `config.v`) used `length(CAST(<int> AS BLOB))`, which is the digit count. Blob/text columns are unchanged; `docsize.sz` is a BLOB. Not a `dbstat` figure (`physical_bytes` already is). See `docs/research/search-projection-fts-logical-bytes.md`.
- **The two-generation rebuild peak is accepted, not bounded (#1753)** — `--index-family-bytes` is a steady-state target after cleanup. Scratch measurement: family 258,048 → peak **405,504** against a 225,280 gen2 budget. Reclaim-first, reserve-inside-budget, and a second ceiling flag are rejected. `store search-projection abort` remains the off switch. See `docs/research/search-projection-rebuild-peak.md`.
- **Search-projection capacity derivation is retryable and snapshot-consistent (#1751)** — re-derivation is a persisted `capacity_rederived` obligation retried on eviction, not a one-shot source→eviction hook. `dbstat` and `SUM(decoded_bytes)` share one read snapshot. FTS reclaim runs before that re-measure. Over-budget completion still stays complete (`already_complete`); `traceary doctor` warns on `search-projection-budget`. The 4× prefilter slack is kept; no re-projection pass. The family budget is still measured and reported, not guaranteed. See `docs/research/search-projection-capacity-derivation.md`.
- **Projection cleanup addresses rows by each table's primary key (#1825)** — `SELECT`/`DELETE` no longer share a `rowid`. Composite-key tables carry `Address*` on the candidate; `RowsAffected() != 1` is still drift. The two `WITHOUT ROWID` conversions are not applied (store-sized copy or generation reset). See `docs/research/search-projection-cleanup-address.md`.
- **A full disk during search-projection catch-up is no longer logged as a routine retry (#1836)** — `SQLITE_FULL` gets its own error line naming the disk and `store search-projection abort`. The generation stays rebuilding so a later open can resume if space appears; abort still stops the loop. No new command.
- **Automatic search-projection generations are not parked after a default-budget change (#1861)** — each generation records `origin` (`automatic` vs `operator`). CatchUp replaces a stale automatic hash in one fenced transition and still refuses to hijack an operator-owned budget. `store search-projection status` reports `parked_reason` and `recovery_command`. Changing the default budget does not bump `capacity_semantics_version` (that would replace operator generations too).
- **Search-projection ConfigHash is capacity identity, not batch speed (#1754)** — `Rows`, `WallTime`, and `LockTime` stay out of the hash, so changing a batch-size flag mid-rebuild resumes the same generation from its checkpoint. `StoredBytes` / `DecodedBytes` / `WriteBytes` stay in: they exclude oversize rows, so they change what the generation contains. `--index-family-bytes` and `--recent-age` still invalidate. Automatic catch-up still will not hijack an operator's different capacity budget.
- **Obsolete search-projection replacement is one fenced transition (#1752)** — CatchUp no longer `Abandon`s then `Start`s. `ReplaceObsoleteCapacityGeneration` updates the singleton only when `generation_id` is the one CatchUp observed and `capacity_semantics_version` is still stale. A concurrent loser reads the winner's generation instead of abandoning it. A crash between the old two calls leaves `failed`/`abandoned` at the old version; the next open replaces that corpse. Current-semantics failures stay parked.
- **Literal search uses the previous complete generation during a rebuild (#1739)** — while `search_projection_state` is `rebuilding` in `source` or `eviction`, `usableLiteralFingerprintGeneration` returns `active_generation_id` when that generation's lifecycle is `complete` and `search_projection_source_revision` has not moved since Start. Cleanup, or any canonical mutation, drops back to the decode-bound walk so leftover or stale fingerprints cannot hide a live match.
- **Timeline summary walk is exact and cheap (#1746)** — ranked candidate ids per kind are unbounded (`json_group_array`). Go keeps the first non-blank after decode, so four compressed blanks no longer hide a later prompt of the same kind. The body_codec schema check is once per `ListTimelineBlocks`, not once per candidate.
- **Search projection status snapshots generation-scoped fields (#1839)** — `recent_documents`, `summary_sessions`, `keyword_rows`, `fingerprint_rows`, rebuild-scoped `recent_source_bytes`, and exclusions resolve `active_generation_id` / `generation_id` once inside one read-only transaction. The dbstat `physical_bytes` walk stays outside that transaction.
- **`traceary search --kind` uses one session-tier snapshot (#1859)** — after #1822 the leftover two-call path was `--kind` asking `SearchSessionPage` twice. The kind-set call is always `not_applicable` and does not open the store, so the CLI now makes only the kind-less probe. Kind-suppression and not-ready cannot disagree after a cutover.
- **Session-tier hits and readiness share one snapshot (#1822)** — `SearchSessionPage` returns hits plus `ready` / `not_ready` / `not_applicable` from a single read transaction. Empty query, `--kind`, and later pages report `not_applicable` without opening the store. `SearchSessionProjectionReady` is gone so callers cannot pair an empty page with a later generation's readiness. `traceary search` uses that page for the session notice.
- **Search-projection invalidators watch every decoder column (#1737)** — a codec-metadata-only update of a projected event now drifts a complete generation and bumps `search_projection_source_revision` during rebuild. `events.id` is immutable at the database instead of being watched. Body / retention / redaction paths that already mention `body` are unchanged.
- **Structural (empty-query) search is not gated on the literal projection (#1736)** — workspace, session, kind, and time filters run against canonical tables even while the literal generation is rebuilding, failed, or drifted. Invalid offset, limit, and from/to still fail closed. Non-empty queries still fail open onto a decode walk when the generation is unusable.

## [v0.36.0] - 2026-08-15

### Added
- **Doctor reports this store's measured cost (#1809)** — `traceary doctor --json` includes `operator_cost` (`traceary.operator_cost/v1`) and check `store-operator-cost`: resident bytes per event/session, undiscardable vs foldable source-text, amplification, and a monthly projection from the last 30 days of this store's own rate. Stores ≥ 2 GiB stay metadata-only (resident size only). Not a global monthly claim.

### Changed
- **Session summaries come from refinements, not `sessions.summary` (#1706)** — list / tree / lineage / handoff read `session_refinements.summary`. `session end --summary` writes a refinement. `SetSummaryIfEmpty` is gone. The `sessions.summary` column stays (dropping it is data-dependent offline; implicit migrate on a populated store is refused).
- **`store compact` reclaims duplicated `command_executed` bodies (#1853)** — historical `events.body` that already has a `command_audits` row is emptied on the work copy (`EXISTS` guard; empty identity SHA-256). `traceary log --kind command_executed` bodies without an audit stay. JSON reports `released_command_body_rows` / `released_command_body_bytes` as the stored blob sum, not plaintext. No new command. See `docs/research/command-executed-body-reclaim.md`.
- **Implicit store open refuses data-dependent migrations (#1852)** — `migrate()` reads `MigrationExecutionClass`. Offline migrations (035, 045) are not applied on a store that already has events; the error names the versions and `traceary store init`. Empty stores still reach the current schema implicitly. 041 and 042 are `constant_in_place`. See `docs/research/offline-migration-gate.md`.
- **Search projection separates lock wait from row work (#1833)** — `BEGIN IMMEDIATE` has its own acquire budget. Only a held-lock overrun of a single source write becomes a `row_work` exclusion (#1794 shape). Contention is not excluded. `LockTime` stays out of `ConfigHash`. See `docs/research/search-projection-lock-vs-row-work.md`.
- **`recent_source_bytes` is a reported cache (#1819)** — `store search-projection status` adds `recent_source_bytes`, `recent_source_bytes_measured`, `recent_source_bytes_delta`, and evidence. The SUM is the rebuilding `generation_id`, not `recent_bytes` (active generation). Status does not rewrite the cache or add triggers. See `docs/research/recent-source-bytes-verifier.md`.
- **`event_metadata_projection` stays (#1686)** — metadata reads stay on the projection. #1743 left `events.body` inline, so `events` is still wide; the 2026-08-10 2.7× / 15× gap still applies. See `docs/research/event-metadata-projection-retention.md`.
- **A body side table is not worth extracting (#1743)** — `go run ./cmd/store-benchmark --measure-body-locality DIR` compares projection, inline `events`, and a scratch `event_bodies` layout. Overflow rows can match projection-class metadata time after the move, but the file does not shrink, current reads already use `event_metadata_projection`, and the live store is refused. `events.body` stays on `events`. See `docs/research/body-side-table-locality.md`.
- **The two v0.34-unmeasurable fold/wake rows have a computable measurement (#1879)** — `go run ./cmd/store-benchmark --fold-gates --db COPY` reports refinement ratio (sessions worth folding = refinement row or stored body bytes ≥ 64 KiB) and per-client wake eligibility. The live store path is refused. See `docs/research/fold-gate-measurement.md`.
- **Storage-gate figures are a corpus range, not one store (#1811)** — `go run ./cmd/store-benchmark --calibrate-gates DIR` builds five deterministic corpora and reports whole-store amplification via the same capacity / operator-cost inspectors as a real store. Search-index amplification stays unmeasured until a completed search-projection generation exists. Not part of `go test ./...`. See `docs/research/storage-gate-calibration.md`.
- **Import and restore writers use the canonical payload codec (#1779)** — bundle import, archive restore, dedupe restore, and raw-body recovery encode with `encodeCanonicalPayload` (zstd when it shrinks). Bundle and archive interchange stay plaintext. Retention markers stay identity so apply/verify can compare stored TEXT to the sentinel. See `docs/research/payload-codec-call-sites.md`.
- **Workspace conflicts are reviewable pairs; `store workspace-alias` stays (#1768)** — `report workspace-identity` keeps observation-row counts and adds `conflict_pair_count`. Samples are one latest row per `(session_id, workspace)` and include `workspace`. No auto-alias. See `docs/research/workspace-conflict-meaning.md`.
- **`failed=1` is structured failure; `list --failures` stays (#1767)** — current writes derive the flag from `failure_reason.IsFailure()` and store hook structural failures as `host_error`. Pre-classifier `unknown`+`failed=1` rows remain readable. No new CHECK. See `docs/research/failed-flag-meaning.md`.
- **Compaction rollback copy stays until the operator deletes it (#1827)** — apply-time `VerifyPair` is not in-use proof. Success JSON includes `rollback_retained: true` and the named `rollback_path`. `doctor` reports leftover `<db>.rollback-*` siblings. No release subcommand.
- **Ctrl-C cancels non-hook command contexts (#1747)** — `store compact` and other long-running non-hook commands receive a signal-derived context (no hook soft deadline). A second Ctrl-C hard-kills. `memory inbox review` still lets Bubble Tea own SIGINT.

### Fixed
- **Antigravity headless probe reports permission denials on exit 0 (#1864)** — `scripts/verify-antigravity-headless-markers.sh` inspects stderr for permission wording even when `agy` exits 0 with empty stdout. `traceary doctor --client antigravity` already reports `antigravity-headless-hooks`.

### Removed
- **`traceary memory store remember` removed (#1870)** — after the v0.35 deprecation (#1692). Invocations fail as an unknown subcommand with a non-zero exit and no `DEPRECATED` notice. Use `traceary memory store propose` (`status=candidate`). Remaining #1870 groups that were never in the v0.34/v0.35 deprecation registry stay.
- **`traceary session active` folded into `session latest --active` (#1704)** — `session active` is an unknown subcommand (non-zero, no `DEPRECATED` notice). `session latest --active` keeps the previous stale defaults (24h, `--stale-after`, `--allow-stale`). Those two flags without `--active` are rejected.

## [v0.35.0] - 2026-08-14

### Added
- **Attestation chain over new prompts and command identity (#1677)** — each new `prompt` save and each `SaveWithAudit` writes one hash-chain link in the same transaction. The digest covers the prompt body or `command_text` + `input_text` and the stored timestamps; `output_text` is not in the encoding. Historical rows are not backfilled. Compact and content-event dedupe keep attested event ids rather than failing on `ON DELETE RESTRICT`. There is no `traceary attest` command; verification is a store function for tests and the follow-up doctor/anchor work.
- **Store-side attestation anchor (#1678)** — after a successful attested write, Traceary appends one JSONL record to `{store}.attest` (`v`, `seq`, `head`, `at`, mode `0600`). `traceary doctor` on a store under 2 GiB verifies the in-store chain and compares the file's last line to the head; a missing or behind file is published and then passes, while a mismatched or ahead file fails. Stores at or above 2 GiB stay metadata-only: doctor reads the sidecar and does not open SQLite or publish. Compact `VerifyPair` walks the chain on source and candidate. There is still no `traceary attest` command. Sidecar I/O after commit never fails the save; doctor heals a missing or behind file.

### Removed
- **Store-size reduction commands folded into `store compact` (#1872)** — `traceary store gc`, `store dedupe` / `content-events`, `store retention plan|apply|restore` (raw-body; `store retention files` remains), `store payload-rehearsal`, `store payload-backfill`, `store search-retire`, and `store compact plan|apply|resume|status` are gone. Invocations fail as unknown commands with a non-zero exit and no `DEPRECATED` notice. `traceary store compact [--force] [--keep-days]` rewrites the file: it drops the retired search index, drops non-canonical duplicates, discards covered discardable-age transcript bodies, encodes remaining bodies, and vacuums into a new inode. Unrefined discardable-age sessions fail the command unless a partial fold already authorized some reclaim, or `--force` writes mechanical summaries and states the loss of agent reasoning. `store compact rollback RUN_ID` and `store search-projection` remain.
- **MCP server retired (#1871)** — `traceary mcp-server`, `presentation/mcpserver/`, the nine MCP tools, and every shipped host package's MCP server declaration are gone. Invocations fail as an unknown command (`unknown command "mcp-server"`) with a non-zero exit and no `DEPRECATED` notice. This is an explicit cli-stability exception (owner decision on #1693 + "nothing is lost": 16 historical MCP writes / 659,304 events; hooks remain shell; every shipped host has a shell). Use the CLI for the same work. Claude `hooks.json` keeps `matcher: mcp__.*` for auditing other servers. Doctor no longer checks or auto-registers a Traceary MCP server.
- **`traceary session tree` and `traceary session lineage` removed (#1869)** — the standalone session-graph browsing commands are gone. Invocations fail as unknown subcommands (`unknown subcommand "tree"` / `"lineage"`) with a non-zero exit and no `DEPRECATED` notice. `traceary sessions --snapshot` / `--snapshot --json` (and bare `sessions`) remain the script-friendly active-session view.
- **`traceary top` removed (#1690)** — after the v0.34 deprecation window (#1688), the `top` compatibility alias is gone. Invocations fail as an unknown command with a non-zero exit and no `DEPRECATED` notice. Use `traceary sessions` (or `sessions --snapshot` / `--snapshot --json`); the snapshot contracts, the `--json` without `--snapshot` error, and `--profile ai` requiring `--snapshot --json` are unchanged.
- **Sessions live dashboard removed (#1766)** — after the v0.34 deprecation window (#1765), the interactive multi-pane `traceary sessions` dashboard is gone. Bare `traceary sessions` is a plain text command and is byte-identical to `traceary sessions --snapshot` for every caller. `sessions --snapshot` / `--snapshot --json`, the `--json` without `--snapshot` error, and `--profile ai` requiring `--snapshot --json` are unchanged. Shared `presentation/cli/tui/` remains for `memory inbox review`.
- **Operator cockpit removed (#1764)** — `traceary tui` / `traceary dashboard` and the bare interactive TTY default that opened the Tail-first cockpit are removed after the v0.34 deprecation window (#1687). Bare `traceary` always prints help (TTY and non-TTY). Root `--reset-state` is gone with the cockpit; root `--db-path` remains so `traceary --db-path … <subcommand>` stays valid. The orphan local state file `~/.local/state/traceary/cockpit.json` (or `$XDG_STATE_HOME/traceary/cockpit.json`) is safe to delete manually. Shared `presentation/cli/tui/` and the `sessions` surface are unchanged by this removal.

### Changed
- **Grok and Kimi packaged hook timeouts are 10s (#1882)** — packaged hook budgets were 5s while Gemini/Antigravity and `hook_spool.go` already assumed 10s. Doctor and repo-tooling pins that hard-coded `5` now expect 10.
- **Hook spool retries are capped and poison records go to a dead-letter (#1876)** — each replayable spool record carries `attempt_count` (missing = 0). After the first delivery plus two retries (`hookSpoolRetryLimit = 3`), a permanently failing record is moved to the dead-letter instead of consuming the drain batch forever.
- **Opportunistic spool drain stays inside the host hook budget (#1881)** — drain allowance is 0 when fewer than 2s remain, 1 when fewer than 4s remain, otherwise the usual batch limit. A zero allowance skips drain entirely.
- **`doctor --client grok` reports leftover user-level hooks next to the native plugin (#1884)** — `~/.grok/hooks/traceary.json` is inspected as `grok-hooks-user`. When it coexists with the native plugin and/or project hooks, `grok-hooks-routes` warns to keep exactly one route. Diagnosis only; doctor does not rewrite or delete the file.
- **One skill per remaining job (#1875)** — four skill names across the six host packages. Memory and session-history skills route through the CLI (not MCP). Claude-only `traceary-help` is gone; `traceary-session-refine` is added. Gemini `/traceary-help` and Codex `/traceary:help` point at CLI / hooks / doctor.
- **Wake eligibility is no longer `degraded=0` (#1877)** — `degraded` still means the stored summary contains synthesised text. Wake injection now reads `session_refinements.has_agent_reasoning`. Orphan consolidation that composes a mechanical tail onto an agent fold keeps that flag, and a lifecycle-only tail (`session_started` / `session_ended` only) advances `covers_to` without attaching a "why is gone" footnote. Mechanical-only rows stay ineligible. Existing rows backfill as `has_agent_reasoning = NOT degraded`.
- **`traceary search --json` is now the events/sessions object (#1775)** — completes the v0.34.0 announcement from #1717. stdout is always `{"events": [...], "sessions": [...]}` with both keys present (empty arrays when a tier has no hits). Explicit `--fields` still selects event fields inside `.events`; session objects keep `session_id`, `summary`, `event_count`, and `started_at`. The v0.34 stderr notice that sessions were omitted from `--json` is removed. Text search output is unchanged.
- **Removed the v0.34 no-replacement deprecations (#1691)** — `traceary memory admin graph add` / `graph list`, `traceary session label`, `traceary session list --label`, the `LABEL` column in `session list` text output, and the `label` field in `session list` JSON output are gone. Invocations fail as unknown commands/flags with a non-zero exit and no `DEPRECATED` notice. The `memory_edges` table and `sessions.label` column remain in the store for gc, bundle, and schema compatibility.

### Deprecated
- **`traceary memory store remember` is deprecated in v0.35.0 and removed in v0.36.0 (#1692)** — use `traceary memory store propose`. `remember` writes `status=accepted` immediately and bypasses inbox review; the skill-facing write is `propose` (`status=candidate`). stdout / `--json` / `--id-only` stay unchanged during the window. The rest of the visible public/admin surface is classified in `presentation/cli/pillar_inventory.go` and stays; remaining #1870 groups were never in the v0.34 registry.

## [v0.34.0] - 2026-08-12

### Added
- **Metadata-only capacity diagnostics (#1607, #1624)** — `traceary store capacity` emits versioned `traceary.capacity/v1` JSON containing aggregate page, object, payload-size-class, free-page, and WAL measurements; it never reads or emits payload contents or row identifiers, and omits object attribution when SQLite `dbstat` is unavailable. Growth guidance and warnings use the same metadata-only path; they do not claim that a configured retention or index budget is a filesystem cap. (The accompanying `store-benchmark` harness, which times the production query paths against an immutable copy, lives in the repository and is not part of the released binary.)
- **Resumable payload-compression rehearsal on a copied store (#1609, #1610, #1635, #1641, #1643, #1645, #1749)** — `traceary store payload-rehearsal preview|run|resume|scrub|rollback` checks live/copy identity, migration readiness, WAL and lock limits, writes encoded payload bytes only to versioned zstd shadow rows on the copied target, and returns aggregate metrics plus opaque hashes. Runs pause only at committed batch boundaries and resume with the identical configuration; migration, scrub, and WAL reservations are bounded, and the publish lock limit sets a deadline before the prepared-target exchange, though the exchange and its `fsync`s do not observe it once started. `rollback` as a whole is not bounded: its verification, the whole-file restore, and the post-restore checks scan the entire artifact under no configured cap (#1858); text budgets are measured in UTF-8 bytes rather than characters. The live canonical event and audit rows are never activated or modified by this workflow, aliases are rejected, and the copied target must have a verified physical rollback artifact.
- **Safe, resumable physical store compaction (#1613, #1633, #1645)** — `traceary store compact plan|apply|resume|status|rollback` replaces in-place vacuuming with a preview-first run journal, full-scan candidate verification without a configured wall-time or resource cap, an atomic same-filesystem exchange, and a retained source-size rollback copy. It refuses unsafe identity, sidecar, legacy-index, compatibility, and free-space states rather than guessing; interruption is recovered with `resume`, and a reviewed run can be restored with `rollback`. This is physical reclamation, not automatic GC, and the rollback artifact remains after success until the operator accepts and removes it.
- **Session refinements and compact-digest handoff (#1672, #1673, #1758)** — `traceary session refine <session-id>` stores an agent-authored L2 summary with `--summary` and `--covers-to`, optional keywords/author, and text or JSON output. `covers-from` is derived from the session's earliest event, repeated coverage is `unchanged`, and advancing coverage supersedes with a new generation while retaining the earlier lower bound; Traceary does not compose the summary text. Compact hooks use the digest supplied by the host that actually provides one rather than manufacturing a summary.
- **Wake-time injection of finished session summaries (#1684, #1714, #1785)** — eligible summaries from the same workspace are injected as recalled plain text at most once per client/session, with a byte budget and newest-first whole-summary selection; when nothing fits, the hook writes nothing. Claude, Codex, Gemini, and Grok use `SessionStart`, Kimi uses the first `UserPromptSubmit`, and Antigravity uses its verified `PreInvocation` output contract. The marker survives spool replay and compact/resume re-firings; injection is best-effort and never makes the hook fail.
- **`traceary store payload-backfill` applies the codec to history (#1685, #1742)** — the compressed canonical writes below only affect new rows. This command rewrites existing `events.body` and `command_audits` `command_text` / `input_text` / `output_text` through the same versioned zstd codec, in bounded resumable batches, against the live store and without freezing writers. A mixed identity/zstd corpus is a valid store at every batch boundary, so an interrupted run leaves nothing to repair. It is not `store payload-rehearsal`, which only predicts the cost on a copy. Take a backup first: once a body is compressed, v0.33.1 and earlier read it as garbage. Procedure in `docs/storage/payload-backfill.md`.

### Changed
- **Session resume reads are bounded and ordered by normalized timestamps (#1608)** — resume-oriented session queries stream only the requested windows and use the supporting indexes instead of hydrating the whole history. Session ordering uses `ts_norm(started_at)` rather than raw timestamp text, so equivalent timestamp representations have one public order (#1729).
- **Search projection lifecycle and tiered search are now an explicit bounded workflow (#1611, #1612, #1622, #1634, #1639, #1679, #1680, #1733, #1735, #1740, #1793, #1794, #1798, #1801, #1810)** — a store open advances one bounded generation unit, while `traceary store search-projection start|resume|status|abort` exposes durable checkpoints, historical source inventory, session-tier readiness, exclusions, failure classes, and capacity evidence. `traceary search` uses literal decoding as the authority, merges the post-cutover tail, and exposes event matches separately from session-summary/keyword matches; a complete generation supplies the fingerprint pre-filter and session tier; an incomplete, failed, or drifted generation returns no session results rather than unverified ones, and says so through the MCP tool's `session_projection_not_ready` and, when applicable, a stderr notice from `traceary search`. Exhausted candidate budgets report `index_incomplete` instead of a partial page. `--index-family-bytes` is the physical index-family target used for recent-tier eviction, not a cap on index bytes or rebuild peak, and rows too large for the per-generation budget are excluded and reported rather than retried forever. The retired migration-032 index is not a fallback.
- **`store gc` consolidates uncovered history before it can be discarded (#1674, #1676, #1683, #1719)** — event ranges not covered by a refinement are folded into bounded degraded mechanical summaries. Within a pass the discard runs **first**, against the coverage that already existed when the run began, and consolidation follows — so what one run folds is what the next run discards, and `--dry-run` sees exactly the store the apply will act on. Hosts with a supported stop hook are asked to consolidate when unrefined material crosses the configured pressure threshold; the ask now tells the agent to preserve why the work was undertaken and what changed, with the course of events optional; the gc path remains the fallback. Discovery is capped by range cardinality and the processing loop between candidates is capped by a wall-time budget, though neither interrupts a single candidate already in flight; progress is resumable across runs, and one unreadable range is counted and skipped without aborting the entire pass; the command reports remaining ranges and does not silently discard uncovered bodies.
- **Hook transcript recording and duplicate repair are resumable (#1681, #1682)** — transcript recording is idempotent per turn/content identity, and `traceary store dedupe content-events` audits or quarantines historical hook prompt/transcript duplicates in interruptible batches. The default is a dry run; `--apply` moves the events into a restore-capable archive and `--restore` recreates them from it — the archive holds the event's logical fields rather than every column, so codec and availability metadata are reconstructed rather than restored — and `--purge` ends the rollback window and only then makes the bodies reclaimable. Candidates are restricted to hook `prompt`/`transcript` events, which command execution does not produce. That is a property of the candidate query, not an invariant on the audit table: `--apply` deletes the event row, and a `command_audits` row referencing it would be cascade-deleted without being archived, so `--restore` could not bring it back (#1862).
- **Retention accounting reports encoded extents (#1759)** — retention plans calculate stored-byte totals from the encoded payload extent when codec metadata exists, with the legacy identity length only as the fallback. The reported reclaimable amount is therefore physical stored bytes, not decoded plaintext bytes; selection and restore guarantees are unchanged.
- **Payload backfill reaches a durable terminal state on long runs (#1789)** — `traceary store payload-backfill` records each checkpoint transition within its bounded window, including completion, instead of leaving a run apparently active when a single invocation outlasts the transition window. It remains resumable and does not change the compatibility warning already stated above.
- **Separate a stalled search projection from a slow one (#1804)** — when the adaptive shrink loop reaches one row and that row still does not commit within the lock-duration cap, store open logged the generic `search projection catch-up incomplete; retrying on next initialization`. That is the same line an ordinary bounded batch produces, so the condition that keeps broad searches reporting `index_incomplete` was indistinguishable from routine progress. It now gets its own message, naming the phase, the source checkpoint where the walk stopped, and the recovery: `store search-projection resume --until-complete --lock-time <larger>`, which the existing generation accepts because the lock cap is deliberately not part of its identity — no rebuild, nothing durable discarded. The message does not claim the condition is permanent: another writer holding the lock past the cap arrives here identically to a row that is genuinely too slow, so a stall that clears on its own is indistinguishable from one that does not. Nothing is skipped and no new state is persisted; separating lock wait from row work is #1833.
- **Make orphan GC failures actionable (#1795)** — `traceary store gc` no longer asks to be re-run on every pass because a candidate was skipped. It names each skipped session with the reason it failed, and the "more ranges remain" guidance now appears only when undiscovered orphan ranges genuinely remain. The listing does not predict whether a skip will recur — unreadable data fails identically every time, a lock or a contended write does not, and both arrive as the same error — so it prints the reason, which is what distinguishes them. Failure details are bounded, with truncation reported, and control characters are removed from both the session id and the reason before either reaches the terminal.
- **`store compact` disk cost guidance (#1790)** — insufficient-space refusals now report the shortfall, explain the worst-case source-size reservation, and warn that the source-size rollback copy remains after success. The operator documentation states the full 1.1x headroom and retained rollback cost; the requirement itself is unchanged.
- **Disclose retention-plan discard counts (#1786)** — `store retention plan` now shows how many bodies it will discard, and — only when there are any — how many of those reclaim nothing because they are no larger than the marker that replaces them. Selection is deliberately unchanged: `--keep-days` is a retention policy rather than a space optimizer, recovery is mandatory for every candidate, and the v2 `reasons` field is a frozen `['age']` contract that cannot disclose a second reason without breaking plan application.
- **Retire the legacy full-corpus search index (#1718)** — the migration-032 family (`event_search_documents`, `event_search_fts`, `event_search_backfill_state`) has not been read since the bounded tiered projection replaced it, but it was still maintained on every write and still resident. On a long-lived store it is typically the largest object in the file: 16.15 GiB of a 24.7 GiB store on the maintainer's machine, about 65%. Migration `000052` stops maintaining it at first startup by dropping the eight writer triggers, the `event_search_projection` view, and `search_maintenance_control` — constant-cost objects only, because migrations apply unconditionally on open and a multi-GiB `DROP TABLE` there would block your first invocation after upgrading with no way to decline. Removing the tables is a separate, explicit step: `traceary store search-retire` drops all three in one transaction, is idempotent (`already_removed`, exit 0), and can take a couple of minutes on a multi-GiB store; interrupting it rolls back cleanly. `DROP` only returns pages to SQLite's free list, so run `traceary store compact plan` / `apply` afterwards to return the bytes to the filesystem — and in that order, because `store compact plan` refuses while the family is present rather than baking dead index into the new file. `traceary doctor` warns while it is resident, naming the bytes and the command. **Roll-forward only:** there is no `store search-restore`, and downgrading does not rebuild the index. Restore from a backup taken before the retirement if you need the removed data, so take one first if that matters to you. Note that keeping the family is *not* a downgrade safety net, and is the worse of the two states: v0.33.1 decides whether to use the index by checking that all three tables exist, so while they are still resident it trusts an index that stopped receiving writes the moment you upgraded, and silently returns incomplete results. Once they are gone it detects their absence and falls back to its literal scan, which is correct — it only refuses queries too broad to scan. (Downgrading has a separate hazard either way: see the #1618 entry.) Search itself is unchanged: the canonical decode walk already decided literal matches. See `docs/operations/search-retirement.md`.
- **Drop the unused literal fingerprint candidate index (#1808)** — migration `000059` removes a 118,489,088-byte index from the `literal_search_fingerprints` table that no reader depends on: both fingerprint subqueries resolve through the primary key with or without it, so no query plan and no generation changes. The migration was measured at 0.096s on a 7.1 GB store, because dropping an index frees pages rather than rewriting them — a measurement, not a cap: like every migration it runs on store open, where no wall-time limit is configured. SQLite reuses those pages inside the store; they are not returned to the filesystem until `traceary store compact` / `VACUUM`.
- **Expose session-tier search results through MCP (#1727)** — the MCP `search` tool now returns session trails whose summary or keyword text matches the query in a scoped `sessions` field and reports `session_matches` or `session_projection_not_ready` reasons. This schema change is deliberately limited to `search`; `list_events` and `get_context` remain unchanged.
- **Unify the bounded search projection default budget (#1806)** — the CLI and automatic catch-up path now read one shared default, so their generation configuration hashes cannot drift. This is an internal change with no operator-visible behavior difference.
- **Remove the never-released tiered literal preview (#1725)** — the undocumented CLI `--tiered-preview` / `--deep` / `--continuation` entry points and MCP `tiered_preview` / `deep` fields are removed. They were introduced on 2026-08-02 but are not contained in any release tag (the latest is v0.33.1), so no deprecation window applies; the bounded tiered path remains the only way to search.
- **Compressed canonical payload writes (#1618)** — v0.34 canonical event and command-audit writes use the versioned zstd codec when it reduces the payload, otherwise preserving identity TEXT. Existing rows are not rewritten by this change. Take `traceary store backup create ~/traceary-pre-v0.34.db` before first running v0.34 if you need a downgrade fallback: after v0.34 has written compressed rows, v0.33.1 and earlier read those bodies as garbage, and nothing in v0.34 can prevent that. `traceary doctor` reports the representation and reader boundary without warning on a healthy compressed store.
- **Stop storing command output twice (#1675)** — New `command_executed` events no longer persist a composed `events.body` (`command` + `INPUT` + `OUTPUT`); historical rows still retain that body. The retained execution record for new writes is `command_audits`. Search continues to index `command_text` / `input_text` / `output_text` independently of body. List, doctor sensitive-path, and replay failure hotspots read the joined audit columns in the same query (no per-row audit lookup). Display surfaces show the command line from the audit when the body is empty. The historical reclaim is deferred separately in #1853.
- **Bounded search projection supplies the pre-filter and session tier (#1717)** — when a projection generation is complete and active, `traceary search` uses its fingerprint pre-filter to skip decoding candidates and uses its session tier for a separate `SESSIONS` group; literal event matches are decided by the newest-first decode walk over canonical tables. A store that has not completed a generation still searches, and its literal matches are still correct: the tiered path decides every candidate by decoding it rather than by consulting an index. Its `SESSIONS` group, however, is empty until a generation completes, and `traceary search` now reports on stderr that the session tier was not consulted and points to `traceary store search-projection status`; `docs/search-projection-rebuild.md` lists what each state needs; the MCP tool reports `session_projection_not_ready` as before. What it loses is the ability to skip decoding, so a broad query on a large store exhausts the candidate budget and reports `index_incomplete` rather than returning a partial page. Rebuilding is therefore how a large store keeps broad search available — there is no fallback to the migration-032 index, which v0.34 retires (see the #1718 entry). Queries shorter than three characters match no trigram index and resolve through the bounded decoded scan, unchanged. Because a completed generation is a snapshot, events recorded after it are read from the canonical tables and merged into the same result, so search does not go stale between rebuilds; candidates are visited in public order across the whole source sequence and only `offset+limit` matches are retained, so a query does not become unavailable merely because more rows match than the bounded window holds.

- **`traceary search --kind` says when it emptied the session group (#1728)** — session summaries and keywords carry no per-kind breakdown, so the session tier fails closed under `--kind` rather than returning unfiltered rows. It no longer does so silently: when `--kind` is set, the session query is re-run once with the kind filter dropped, and if that finds any match the cause is reported on stderr. The notice states presence rather than a count — an accurate count would have to reproduce the whole kind-less search, including the event page whose session ids are excluded from the session tier, and the number would not change what the operator does. The extra query runs only under `--kind`. Session-row filter semantics — `--from` / `--to` select on the session's start instant, `--failures` on any failed command in the session — are now stated in `docs/cli/README.md`; they are unchanged.

### Deprecated
- **`traceary sessions` interactive dashboard is deprecated in v0.34.0 and removed in v0.35.0 (#1765)** — use `traceary sessions --snapshot` instead; snapshot and non-TTY output remain unchanged during the compatibility window.
- **`traceary top` is deprecated in v0.34.0 and removed in v0.35.0 (#1688)** — use `traceary sessions` (including `--snapshot` / `--snapshot --json`) instead; stdout remains byte-identical during the compatibility window.
- **`traceary tui` / `traceary dashboard` and the bare `traceary` TTY default are deprecated in v0.34.0 and removed in v0.35.0 (#1687)** — use `traceary sessions --snapshot` instead of the cockpit commands, and `traceary --help` for the bare default; non-TTY bare `traceary` remains unchanged.
- **`traceary search --json` becomes an object in v0.35.0 (#1717)** — v0.34.x keeps the historical top-level array of event objects. Session-tier hits cannot be represented in that shape, so when a search matches sessions the count and the upcoming shape are reported on stderr while stdout stays byte-identical; drop `--json` to see the sessions. v0.35.0 replaces the array with `{"events": [...], "sessions": [...]}`. Recorded under the longer-window rule in `docs/cli-stability.md`.
- **`traceary memory admin graph add` / `graph list` and the whole session-label surface are deprecated in v0.34.0 and removed in v0.35.0 (#1689)** — there is no replacement: the reference store has zero `memory_edges` rows and zero labelled sessions. This includes `session label`, `session list --label`, the `LABEL` table column, and the `label` JSON field; all remain unchanged during the compatibility window.

### Fixed
- **`store compact` no longer deadlocks its own documented sequence (#1845)** — after `plan`, running `store search-projection status` left a zero-byte `-wal` and a 32 KB `-shm` behind, and every subsequent compaction command refused on their mere existence, identically forever. The only escape was an unrelated write, which no message and no document mentioned. `plan` now holds the exclusive store lease for its whole preflight, as `apply` and `resume` already did, and while it is held a stale WAL pair is removed instead of refused. What is still refused is unchanged: any `-journal`, any non-regular sidecar, and a `-wal` with a non-zero length — the case that may hold committed frames. The `-shm`'s size is not a criterion, because per the [SQLite WAL format](https://www.sqlite.org/walformat.html) it holds no database content and is never fsynced. Recovery is gated on an explicit declaration that the caller holds the lease, so the prepared-upgrade path, which does not hold it across its preflight, still refuses. The refusal now names the sidecar's type and size and says what to do about it.
- **A projection rebuild holds its source-text ceiling throughout the build (#1796)** — eviction is now interleaved with the source walk instead of waiting for it to finish, so the derived ceiling binds at every point rather than only on the post-hoc total. Each batch compares a persisted `recent_source_bytes` counter against the ceiling and evicts the generation's oldest documents before admitting more, so the bound survives a restart. Previously a rebuild held everything it had admitted until the last source row was walked. Measured on a 408,893-event store: `recent_source_bytes` stayed pinned at 690,430,718 against a 690,432,000 ceiling for the whole walk. Migration `000058` adds the counter and restarts any generation left mid-rebuild by an older binary. **This bounds retained source text, not index bytes** — see the rebuild-peak limitation below. What the budget does and does not bound is stated in `docs/search-projection-rebuild.md`.

### Known limitations

Two things v0.34 was meant to promise, it does not, and one thing it builds is read by nothing. The first two were measured during the release gate ([#1620](https://github.com/duck8823/traceary/issues/1620)) and the claim was withdrawn rather than the measurement adjusted; the third was found while cutting the release. A claim quietly dropped reads as a claim still made, so all three are stated here. Every gate figure in this v0.34.0 entry — the ones below and the ones quoted in the Fixed section above — was measured on `modernc.org/sqlite v1.55.0`; v0.34.0 ships v1.56.0 for an upstream journal-rollback corruption fix, so they are reported as measurements of the engine they were taken on rather than as exact properties of the shipped binary.

- **The store is not bounded — it grows more slowly (#1797).** The Wave 3 levers took the reference corpus from 24.71 GiB to 2.96 GiB, but what accrues per record is largely undiscardable: `select_discardable_event_bodies.sql` opens with `WHERE e.kind = 'transcript'`, and `command_audits` is not reachable from the retention path at all. Measured on a 30-day window (300,282 events, uncompressed): 2.67 KiB per event undiscardable, of which `command_audits` text is 2.12 KiB and `prompt` bodies 0.55 KiB, against 0.35 KiB per event of transcript body that gc can eventually discard. So roughly 80% of what a record accrues can never be discarded. That is a property of the design, not of anyone's usage, and it is stated per record because a monthly figure is `bytes-per-record x records-per-month` and only the first factor belongs to this software. Widening discard to command output or typed prompts was considered and rejected: it would buy the number by irreversibly deleting content the operator produced.
- **`--index-family-bytes` is a steady-state target, not a cap, and nothing bounds the rebuild peak (#1796, #1753).** What #1796 bounds is the **source text** the recent tier retains, and it does hold that at every point of the build. It does not bound index bytes. Measured on a 408,893-event store with the limit at 1.43 GiB: `recent_source_bytes` stayed pinned at its 690,432,000 ceiling through the whole source walk while the index family grew from 3.99 GB to 10.32 GB, then to at least 14.31 GB across five cleanup batches, at which point the volume ran out of space and the rebuild stopped with `database or disk is full`. 14.31 GB is therefore a lower bound on the peak rather than a peak. **Do not size free disk from the configured budget**, and expect a rebuild to be able to fail for lack of space. The projection catches up automatically on every store open; if disk is tight, `traceary store search-projection abort` parks the generation durably — automatic catch-up will not restart it, and neither will `resume`, which rejects a failed generation. The only way forward is `traceary store search-projection start`, which **replaces** the generation and rebuilds from the beginning; the aborted run's partial progress is not resumed. `index_family_within_budget = -1` means **unknown**, never "within budget", and on a multi-GB store it is the answer for the whole build because the measurement the verdict needs does not fit its deadline. Full detail in `docs/search-projection-rebuild.md`.
- **The recent full-text tier is currently write-only (#1842)** — it is built, bounded, evicted, reclaimed and measured, and read by nothing. `8cae0ab0` removed the last reader when it replaced FTS candidate selection with the decode walk, and no surface noticed until v0.34 was already being cut. So `--index-family-bytes` buys retention, not searchable reach, and on a large store this tier is typically the largest object in the file — 9.0 GB of a 17.4 GB file in the #1620 measurement. Search results are unaffected: emptying the tier changes nothing. Whether to delete it or re-wire search to read it is #1842.

## [v0.33.1] - 2026-07-31

### Fixed
- **Hook delivery identity and one-shot lifecycle contracts (#1576, #1582)** — hook delivery IDs now use length-prefixed identity fields so delimiter-bearing components cannot collide. `traceary session run` preserves distinguishable child-owned exits across cancellation and timeout races, ignores nested session-end hooks while the wrapper owns finalization, and documents terminal reasons, exit codes, lifecycle ownership, repair procedures, and report lineage.
- **Usage evidence exclusivity (#1580, #1581)** — Codex rollout discovery now requires filename boundaries, rejects conflicting session metadata, and fails closed on ambiguous matches. Bundle import preserves additive exclusivity claims, skips conflicts only under the `skip` policy, rejects malformed exclusivity metadata, and reports other conflicts as `ErrConflictingUsageObservation`.
- **Bounded and platform-safe Kimi capture (#1577, #1579)** — Kimi usage loading now has regression coverage for oversized sources and lines without exposing their contents. The filesystem-backed source is explicitly supported on Unix platforms and fails closed with no fabricated samples on unsupported platforms.
- **Explicit unavailable usage reporting (#1578)** — usage reports now expose `unavailable_observations` in JSON, MCP schemas, and text output, distinguishing observations with entirely unavailable counters from known alternative evidence excluded by accounting rules.

### Notes
- This patch strengthens hook delivery identity, one-shot exit behavior, usage-source exclusivity and bounds, platform handling, report lineage, and unavailable-observation classification. It does not enable network interception, billing-dashboard scraping, or storage of prompt/response bodies; the privacy boundary is unchanged.
- Release artifacts and Homebrew Formula checksums are generated and committed only by the tagged release workflow; this preparation change intentionally does not predict or hand-write them. See `docs/release/v0.33.1-qa.md` for the candidate verification boundary.

## [v0.33.0] - 2026-07-31

### Added
- **Scalable metadata retrieval (#1553, #1569)** — list and context queries use a trigger-maintained, persistent event-metadata projection with normalized timestamps and covering access paths. The additive migration backfills existing rows, preserves pre-projection writer compatibility, and keeps metadata reads out of large event-body overflow pages.
- **Bounded history search and MCP retrieval (#1551, #1552, #1554)** — full-text search, list, context, and MCP event pages use bounded projections, keyset continuation, explicit response budgets, and truncation metadata instead of materializing unbounded event bodies.
- **Token-efficient host guidance (#1555, #1557)** — packaged skills enforce staged Discovery → Inspection → Detail retrieval, and MCP schema size is budgeted and regression-tested across supported hosts.

### Fixed
- **Read-only garbage-collection preview (#1571)** — `traceary store gc --dry-run` no longer initializes, migrates, deletes, updates, or vacuums the store. It uses count-only queries over a read-only SQLite connection and preserves apply-order semantics across events, sessions, memories, and memory edges. Previewing a missing or unmigrated store now fails without creating or migrating it; run `traceary store init` explicitly first.
- **Memory hygiene safety and cost bounds (#1556)** — scans and similarity work are resumable and bounded; apply revalidates only requested IDs and related candidates before expire, reject, or supersede mutations, failing closed on stale evidence.
- **Hook and host-package correctness (#1526, #1574, #1575)** — command-audit policy denials are classified explicitly, the post-upgrade verifier accepts canonical Grok inventory, and Codex rollout session IDs are treated as literals rather than glob patterns.
- **Multi-GiB release evidence (#1558)** — a private synthetic 2 GiB fixture verifies the projection-only metadata path, copied migrations 31–34, FTS progress, MCP aggregation, and bounded huge-body retrieval. The published artifact contains metrics only; it records a Phase-A p95 of 0.079708 ms against the fixed 250 ms gate.

### Notes
- Migrations 31 through 34 are additive and migration-safe. They backfill and maintain metadata access paths without deleting existing event/session data or enabling telemetry.
- Bounded retrieval preserves canonical body availability and truncation semantics. It does not expose prompt, response, cursor, workspace, or raw spool payloads in release evidence.
- Release QA, including the completed local-test isolation fixes in PR #1587 (`129fa58b`) and PR #1589 (`bcda8f4a`), is recorded in [v0.33.0 release QA](docs/release/v0.33.0-qa.md).
- Refresh installed host packages with the current Traceary version; `traceary doctor` distinguishes stale packages from refreshed packages.

## [v0.32.1] - 2026-07-25

### Fixed
- **Large-store diagnostics and inspection (#1539, #1542)** — `traceary doctor --json --warnings-ok` now returns a completed, metadata-only diagnostic for regular store files at least 2 GiB, without opening SQLite or reading event/payload data. The exact body-free latest-event command, `traceary list --limit 1 --fields ts,kind --color never`, now uses an indexed, read-only bounded metadata query instead of initializing or sorting the full live store. See the [large-store doctor guide](docs/operations/large-store-doctor.md) and [large-store list guide](docs/operations/large-store-list.md).
- **Grok local-repository plugin refresh (#1540)** — the Grok installer now converges on the canonical `traceary-grok` package. A legacy local-repository identity is reported separately and is migrated only with the explicit, source-bounded `--migrate-local-repo-identity` option; the normal refresh does not remove it. See the [Grok plugin refresh guidance](docs/integrations/grok-plugin.md#local-repository-identity-migration).
- **Post-upgrade plugin readiness (#1523)** — `traceary doctor` now verifies the installed version of every supported host package and distinguishes a passing package from an explicit skip or stale package. The bilingual refresh guide includes safe activation and remediation steps.
- **Native Grok plugin resolution (#1522)** — the Grok package is now named `traceary-grok`, so a same-named Claude package cannot be mistaken for the native integration. Doctor reports installed and resolved routes separately and fails closed on legacy shadowing.
- **Codex headless final-turn diagnostics (#1519)** — doctor reports body-free prompt and uncovered-final-turn counts instead of inferring final-turn coverage from a manifest alone.
- **Antigravity headless permissions (#1521)** — doctor separates safe scoped hook permissions from plugin installation, warns about duplicate/broad/interactive/unsandboxed grants, and documents the minimal permission set.
- **Partial usage diagnostics (#1532)** — Grok decode failures preserve idempotent unavailable evidence without changing child exit status; Codex preserves valid partial counters and respects `--`; Claude requires reportable stored timestamps rather than silently inventing them.

### Notes
- This patch changes diagnostics, host-plugin readiness, and usage-observation classification. It does not enable network interception, billing-dashboard scraping, or storage of prompt/response bodies.
- Release artifacts and Homebrew Formula checksums are generated and committed only by the tagged release workflow; this preparation change intentionally does not predict or hand-write them. See `docs/release/v0.32.1-qa.md` for the candidate verification boundary.
- The independent external reviewer topology was unavailable during the contributing PR reviews. Those merge decisions were explicitly accepted by the maintainer; this release note does not represent that topology as satisfied.

## [v0.32.0] - 2026-07-24

### Added
- **Provider-neutral usage accounting (#1456)** — additive migrations introduce finalized/pending availability, call/run/session-snapshot scope, additive/latest-snapshot/excluded accounting, typed token and cost dimensions, immutable provider identity, superseding snapshots, and cross-source exclusivity claims without storing prompts or responses.
- **Structured run lineage (#1453)** — immutable host/run identity can retain parent run, Traceary session, batch, ticket, repository, pull request, head SHA, packet hash/bytes, and tool-output bytes. Cycles, conflicting replays, and missing parents fail closed.
- **Verified multi-host usage adapters (#1451, #1447, #1455, #1450, #1452)** — body-free terminal/local sources capture Codex, Claude Code, Gemini CLI, Antigravity, Grok Build, and Kimi Code at their verified granularity. Unavailable and partial sources remain explicit rather than becoming inferred counters.
- **Snapshot-consistent CLI/MCP usage reports (#1449)** — `traceary report` and MCP `get_report` aggregate only current finalized observations, preserve unavailable dimensions, separate provider-reported and estimated cost, deduplicate run facts, and expose complete/partial source extents.

### Changed
- **Versioned host-source and privacy contract (#1448)** — provider-reported local sources, retry/stream boundaries, additive versus snapshot semantics, and allowlisted metadata are documented per host. Network interception, billing-dashboard scraping, body-bearing hooks, inferred token counts, and default telemetry remain out of scope.
- **Release accounting QA (#1457)** — an eight-day complete report and isolated headless probes classify every focused completion, reconcile Codex/Grok terminal counters without duplicates, and record unavailable/partial host paths without reading private bodies.

### Fixed
- **Codex queued-capture diagnosis (#1498)** — doctor now distinguishes committed usage from evidence safely queued in the durable hook spool instead of reporting a false missing-capture state.
- **Bounded current-first spool replay (#1504)** — hook delivery processes the current event before a bounded, fair retry batch; concurrent consumers claim isolated inflight files, linked payloads are rejected, and stale claims recover without unbounded startup work.
- **Grok report timestamps (#1506)** — headless usage receives its UTC ingestion time instead of the Unix epoch, while exact provider-identity replay remains idempotent across Traceary sessions.

### Notes
- Migrations `000027` through `000030` are additive and rollback-compatible. They do not rewrite existing event/session bodies or enable network telemetry.
- Known live Codex and Grok headless probes reached 100% availability after follow-up fixes. The pre-upgrade hook spool backlog remains a monitored operational debt that v0.32 drains with bounded current-first replay.
- Release-wide evidence and residual operational checks are recorded in `docs/release/v0.32.0-qa.md`.

## [v0.31.0] - 2026-07-22

### Added
- **Payload-class retention contract (#1446)** — a versioned plan schema and bilingual safety design define exact candidate identity, recovery evidence, expiry, confirmation, crash recovery, and rollback before any destructive executor runs.
- **Recoverable raw-body retention (#1444)** — explicit `store retention plan|apply|restore` commands can prune eligible prompt, transcript, and command-audit bodies while preserving event/session/source metadata. Plans bind exact identities and a verified recovery archive; apply and restore are transactional, confirmation-gated, idempotent, and interruption-recoverable.
- **Archive and SQLite-backup capacity retention (#1443)** — explicit `store retention files plan|apply` commands enforce independent age, count, and allocated-byte ceilings. The executor protects a verified current-store recovery floor, rejects incomplete evidence, revalidates the full inventory, and uses root-confined locks, journals, ledgers, and race-safe tombstones.

### Changed
- **Read-only retention readiness and release dogfood (#1445)** — opt-in doctor/status checks report body and archive/backup capacity without creating or applying a plan. Copied-store drills cover wrong confirmation, exact apply, retry convergence, archive and backup restore, representative metadata/full-body reads, and SQLite integrity.
- **Body availability on read surfaces (#1444)** — CLI and MCP projections distinguish retained bodies from intentionally unavailable bodies through structured availability metadata instead of fabricating empty content.

### Fixed
- **Unsafe retention-root readiness (#1486)** — doctor now reports descriptor-bound `apply_root` ownership and mode evidence and warns for group/other-writable, non-owned, unsupported, or unknown roots. Exact apply reuses the same fail-closed decision and remains manual.

### Notes
- Migration `000026` is additive and rollback-compatible; ordinary upgrade does not prune bodies or delete files.
- The v0.31 raw-body and file-capacity plan/apply/restore workflows are explicit, manual, and opt-in; no install, update, hook, doctor, or ordinary read command applies those plans. The pre-existing automatic archive-before-GC path remains separately opt-in through `retention.mode=archive_then_gc`, with `disabled` as its default. SQLite compaction remains a separate operation.
- No MCP tools are added. Release QA and recovery evidence are recorded in `docs/operations/retention-dogfood-v0.31.md`.

## [v0.30.0] - 2026-07-22

### Added
- **Bounded metadata-only event inspection (#1439, #1428, #1433, #1459)** — list/search projections can omit event bodies while preserving stable field selection, truncation metadata, and structured handoff command provenance. SQLite reads only the requested columns instead of loading full bodies and discarding them later.
- **Workspace attribution and delivery diagnostics (#1431, #1435, #1429, #1465, #1467)** — additive provenance tables distinguish a session's canonical workspace from each event's effective workspace, make exact hook redelivery idempotent across hosts, and report workspace conflicts, exact redelivery, and explicitly bounded heuristic candidates without deleting history.
- **Explicit one-shot lifecycle semantics (#1430, #1436, #1434, #1473)** — sessions record runtime mode and terminal reason. `traceary session run` finalizes success, failure, timeout, and signal outcomes exactly once, while `session repair-one-shot` offers a dry-run-first repair path for stale one-shot rows with concurrent-writer coverage.
- **Shared CLI/MCP retrospective reports (#1438)** — MCP `get_report` and `traceary report` now share complete/partial aggregation metadata, per-source observed counts and ranges, and explicit `result_cap` truncation provenance.

### Changed
- **Report command and interval semantics (#1440, #1432, #1438)** — wrapper commands and failure reasons are normalized consistently, date-only bounds use an explicit timezone and inclusive calendar end, RFC3339 end bounds remain exact and exclusive, and one request snapshot is reused across all report sources.
- **Read-surface wording and controls (#1458)** — `--wide` is described as the legacy tab-separated format instead of claiming an incorrect fixed column count. Report `--page-size` controls internal paging only; partial aggregation requires the explicit `--result-cap` option.

### Fixed
- **Antigravity Stop exact-redelivery replay (#1465)** — copied-store dogfood confirmed repeated Stop delivery remains one accepted event and the measured exact duplicate rate stays below the release threshold.
- **Unbounded report page allocation (#1479)** — CLI and MCP reject page sizes above 100,000 before report execution, so a huge integer returns a normal validation error instead of panicking during slice allocation.

### Notes
- v0.30.0 uses additive, rollback-compatible SQLite migrations; it does not rewrite or delete existing session/event rows.
- MCP now exposes 9 tools, including the new read-only `get_report` tool.
- Release-wide QA and the fixed follow-up are recorded in `docs/release/v0.30.0-qa.md`.

## [v0.29.0] - 2026-07-20

### Added
- **First-class Kimi Code integration (#1393)** — native support for Kimi Code CLI (live-verified against 0.27.0) as a Traceary host, delivered as the `integrations/kimi-plugin/` package: one `kimi.plugin.json` manifest declaring ten lifecycle hook rules, the Traceary MCP server, and the three shared memory/session skills. Install with `scripts/install-kimi-plugin.sh` (mirrors the official local install: generation-dir staging, atomic symlink flip, and `installed.json` upsert that preserves your `enabled` state), then verify with `traceary doctor --client kimi`.
- **Kimi hook contract and sanitized fixtures (#1394)** — live-probed payload contract for SessionStart/End, UserPromptSubmit, Pre/PostToolUse, PostToolUseFailure, Stop, SubagentStart/Stop, Notification, and (auto-triggered) PreCompact/PostCompact, committed as sanitized fixtures with a fixture-validating contract test.
- **Kimi session, prompt, tool, and transcript capture (#1396)** — the hidden `traceary hook kimi` adapter normalizes the snake_case payload into the shared hook runtime (content-block prompt flattened to text, `tool_output` → audit output, `error{code,message,retryable}` → failure signal with a message→code→unknown fallback). The assistant transcript is recovered best-effort from the session wire log (`session_index.jsonl` → `agents/main/wire.jsonl` `content.part` think/text blocks), with the read confined to the Kimi home sessions root after symlink resolution.
- **Kimi compact and subagent lifecycle events (#1397)** — `PreCompact`/`PostCompact` markers (`trigger`, no summary body) and subagent parent/child attribution from the Agent tool's `PreToolUse` (correlating `tool_call_id`) plus `SubagentStop` (latest-active-child fallback, same semantics as Claude).
- **Kimi doctor checks (#1399)** — `traceary doctor --client kimi` (opt-in) reports CLI detection, plugin install/enable/version parity, hook coverage against the verified 10-rule contract, MCP registration (plugin-declared or `mcp.json`), and skill inventory; probe errors never expose private paths.
- **Bilingual Kimi guide and dogfood evidence (#1400)** — install/coverage/troubleshooting docs, README host table row (Full capture tier), and live dogfood (plugin-installed hooks recording session/prompt/audit/transcript/session end, plus MCP answers from a live session).

### Fixed
- **Claude session-history skill unified with the shared text (#1412)** — the Claude copy had drifted in wording while the other five hosts converged; all six host packages are now byte-identical under the shared-skill parity check.

### Documentation
- **Missing Grok row in the README host table (#1409)** — backfilled to match the published host-coverage matrix.
- **Host coverage matrix status semantics (#1410)** — `wired` / `available` / `unsupported` are now documented (wiring state, not host capability), including the relationship to the host-contract vocabulary.
- **Kimi install script swap-path tests (#1411)** — direct-copy migration, generation flip + prune, and temp-link hygiene pinned by sandboxed behavior tests.

### Notes
- v0.29.0 has no destructive SQLite migration and adds no MCP tools.
- Kimi Code hooks are distributed through the plugin manifest only; `traceary hooks install --client kimi` intentionally stays fail-closed (no TOML merge into `~/.kimi-code/config.toml`), while `traceary hooks print --client kimi` renders TOML rules for manual setup.
- Official Kimi marketplace submission remains out of scope for this release.

## [v0.28.0] - 2026-07-17

### Added
- **Archive-before-GC dogfood decision log (#1373)** — multi-GB store copy exercise (dry-run/apply/verify), keep automatic mode disabled by default, and record #1386 follow-up disposition.
- **Manual archive-before-GC (#1371)** — `traceary store archive create|verify|restore` exports GC-eligible cold rows to a versioned package (gzip tar + manifest digests, optional passphrase via env), verifies integrity, and can `--delete-after-verify` only the exact archived identities. Restore is primary-key idempotent.
- **Grok marketplace publication package (#1301)** — marketplace catalog entry template + generator, clean-home install/update/uninstall smoke, and bilingual submission/install docs; local-source install remains the deterministic fallback.
- **Opt-in automatic archive-then-gc (#1372)** — `config.json` `retention.mode=archive_then_gc` (default `disabled`) runs opportunistic archive+delete-after-verify on session start/end with per-DB lease, interval marker, passphrase via env name only, and doctor `archive-retention` status (no secrets).

### Fixed
- **Stale-active-sessions backlog under opportunistic GC (#1363)** — session GC no longer races the hook soft deadline (detached 30s timeout), runs on session end as well as start, interval tightened to 1h, and `doctor --fix` can apply `session gc`.
- **Host plugin version drift after binary upgrade (#1361)** — clearer per-host refresh hints, post-upgrade checklist docs, Grok install path detection, and Antigravity dual-path incomplete-twin soft-skip when another path already matches.

### Changed
- **Stale extracted candidates decay instead of hard DELETE in store gc (#1368)** — `store gc --target memories` (and `all`) no longer hard-deletes unreviewed `extracted` / `extracted-hidden` / `compact-summary` candidates after the 14-day window. Those rows transition to `status=expired` so they remain restorable until keep-days physical GC.
- **Rejected memories honor store gc keep-days (#1369)** — `store gc --target memories` (and `all`) now physically deletes `status=rejected` rows older than `--keep-days`, same as `expired`/`superseded`. Accepted and candidate rows stay untouched. Dry-run continues to report the candidate count.

### Notes
- v0.28.0 has no destructive SQLite migration and adds no MCP tools.
- Automatic archive-then-gc is **opt-in** (`retention.mode` default `disabled`).
- Grok public marketplace listing follows `docs/integrations/grok-marketplace-submission.md` (pin release-tag SHA in xai-org/plugin-marketplace); local-source install remains supported.

## [v0.27.0] - 2026-07-17

### Fixed
- **Hook spool replay (#1342, #1353, #1355)** — timeout-killed hooks leave durable spool records; later hooks and `traceary doctor --fix` drain a bounded oldest-first batch. Session start and subagent start/stop treat already-recorded boundaries as success so partial commits clear the backlog.
- **Memory-extract queue drain (#1343)** — pending extraction jobs are relaunched across sessions (not only the same session key), capped by total attempts, and terminal jobs are GC'd after retention.
- **Stale managed hook generation (#1345)** — doctor compares installed Traceary-managed hook timeouts to the current generation and can refresh via `doctor --fix` (classic Gemini `timeout: 5000` vs packaged `10000` class).

### Changed
- **Hook soft deadline (#1344)** — host-facing hook processes default to an 8s soft deadline (below packaged 10s host budgets; override with `TRACEARY_HOOK_SOFT_DEADLINE`). Detached workers stay signal-only. Doctor reports `store-size` WARN above ~1 GiB.
- **Memory/bundle file splits (#1346)** — behavior-preserving extraction of hotspot files under the 800-line guidance before lifecycle work.

### Notes
- v0.27.0 has no destructive SQLite migration and adds no MCP tools.
- **Deferred to v0.28.0 (explicit on #1341):** #1264 memory inbox decay/restore, #1309 archive-before-GC, #1301 public Grok marketplace. Local Grok install remains supported from a matching release tag.

## [v0.26.1] - 2026-07-16

### Fixed
- **Dotenv false positives** — sensitive-path classification requires a leading `.` (`.env` / `.env.*`); bare `env` and shell “env vars” boilerplate no longer flood `list --sensitive`.
- **Replay timeline bloat** — timeline activity in HTML/Markdown replay uses the same 72-rune bounded projection as `traceary timeline`, so multi-MB prompt/transcript summaries are not embedded raw.

## [v0.26.0] - 2026-07-16

### Added
- **Sensitive-path audit classification (#1257)** — command audits are classified for dotenv / SSH / cloud credential / browser profile / key material intent as a claim separate from secret redaction and host capture coverage. `traceary list --sensitive`, `show --json` `command_audit.sensitive`, and doctor `sensitive-access-audit` surface matches without blocking.
- **Host-reported session model (#1265)** — additive `sessions.model` stores opaque host-provided model strings when present (Claude/Codex hooks). Empty when the host omits model; never fabricated. JSON sessions include `model,omitempty`.
- **Markdown replay (#1262)** — `traceary replay --format markdown` writes a GitHub-renderable digest with truncated, fence-safe plain bodies. Default HTML path is unchanged.
- **Period-scoped retrospective report (#1263)** — `traceary report` aggregates sessions, capture coverage, failures, failure_loops, and top commands over `[from,to)` (default last 7 days). Exit code stays 0 on successful reads.

### Documentation
- **OTel GenAI export decision (#1258)** — documented no-go for network GenAI export while conventions remain experimental; local-first default retained (`docs/research/otel-genai-export.md`).
- **Next-host evaluation (#1256)** — Copilot CLI preferred candidate; opencode secondary watch; no host package in this release (`docs/research/next-host-evaluation.md`).

### Notes
- v0.26.0 has no destructive SQLite migration beyond additive `sessions.model`.
- No MCP tools added. No default network telemetry.

## [v0.25.0] - 2026-07-16

### Fixed
- **Retired `integration` command stubs (#1266)** — the leftover `traceary integration` subtree promised for removal after v0.20.x is gone. Unknown-command behavior is enforced in tests and the integrations verifier.

### Changed
- **Doctor and hook_runtime file splits (#1259)** — oversized `doctor.go` / `hook_runtime.go` hotspots are split along existing responsibilities without intentional behavior change, reducing change amplification for host work.
- **Single-source packaged hook scripts (#1260)** — `scripts/hooks/*.sh` is the canonical source for compatibility wrappers (including prompt, compact, and Grok). Package membership is explicit; `integrations sync-hooks` rewrites copies and `integrations verify` fails on drift.
- **Host coverage matrix source (#1261)** — `application/hostcoverage/matrix.json` is the machine-readable source for the lifecycle × host matrix. Bilingual docs tables are generated/verified from it, and doctor host-capability messages plus event-coverage enrichment expectations load the same embedded matrix.

### Documentation
- **Grok 0.2.101 re-probe (#1299, #1300)** — live re-probes still do not emit standalone `PostToolUseFailure` / `PermissionDenied` / `SessionEnd`, and subagent spawn uses the `spawn_subagent` tool only (no `SubagentStart`/`SubagentStop` parent/child hook contract). Coverage stays versioned in `docs/hooks/host-contract.json` with an explicit unavailable design note.

### Notes
- v0.25.0 has no destructive SQLite migration and adds no MCP tools.
- **Deferred (explicit on #1312):** #1301 public Grok marketplace publication. Local-source install remains supported via `scripts/install-grok-plugin.sh` + `traceary doctor --client grok` from a matching release tag.
- Memory inbox decay/restore (#1264) and archive-before-GC (#1309) remain outside this release (tracked under later milestones).

## [v0.24.0] - 2026-07-16

### Fixed
- **Antigravity empty `workspacePaths` (#1308)** — when `agy` 1.1.x fires hooks with empty `workspacePaths` (common on untrusted/headless runs), Traceary recovers the project workspace from the host process cwd chain instead of the `hooks.json` directory. Events stay visible under the default workspace filter. Doctor also inspects both `~/.gemini/config/plugins/traceary` and `~/.gemini/antigravity-cli/plugins/traceary` for version and MCP registration.
- **Claude print-mode transcripts (#1307)** — `claude -p` Stop can race the JSONL flush so `transcript_path` has no assistant row yet. Transcript capture falls back to `last_assistant_message` on the Stop payload without fabricating replies when that field is empty.
- **Remember skill candidate contract (#1288)** — agent `traceary-memory-remember` skills across Claude/Codex/Gemini/Antigravity/Grok now use `manage_memory action=propose` so explicit remember lands as `status=candidate` (never auto-accepted). Package copies stay identical; `integrations verify` fails if the accepted-status contradiction returns.

### Added
- **AI-safe sessions snapshot profile (#1245)** — `traceary sessions --snapshot --json --profile ai` emits a bounded agent-resume envelope (retrieval hints, counts/hygiene, no large bodies or candidate fact arrays). Default operator snapshot JSON is unchanged.
- **Tool-aware audit compact summaries (#1243)** — on list/snapshot read surfaces, large `Edit`/`Write`/`Read`/shell audit bodies project to path/size/hash/head-tail summaries with a `traceary show` retrieval hint. Persistence and `traceary show` remain full-fidelity.
- **Retry-loop doctor diagnostics (#1244)** — `traceary doctor` includes a read-only `retry-loops` check that clusters recent failed command audits by workspace, agent, command, and error class (EISDIR, missing path, oversized file, sandbox bypass) and reports sample event IDs with preflight hints.

### Notes
- v0.24.0 has no destructive SQLite migration and adds no MCP tools.
- **Deferred (explicit on #1310):** #1264 memory inbox decay/restore and #1309 archive-before-GC remain High-risk multi-PR tracks (later milestones; not shipped in v0.25.0). Automatic archive/GC stays fail-closed / opt-in when that work lands. Do not treat this tag as shipping those features.

## [v0.23.0] - 2026-07-14

### Added
- **Verified Grok Build contract (#1273)** — live, sanitized Grok Build 0.2.99 payloads and versioned fixtures define the supported session, prompt, tool, Stop, and compact fields. Unobserved standalone failure, session-end, and subagent relationships remain explicitly unavailable rather than inferred.
- **Native Grok identity and core runtime (#1274, #1275)** — `grok` is a canonical Traceary host with native hook entrypoints for session, prompt, tool audit, and Stop. Stop transcript capture reads the host-provided `updates.jsonl` path and uses a durable detached retry job when Grok appends the final message after hooks finish.
- **Grok compact lifecycle markers (#1276)** — `PreCompact` and `PostCompact` record distinct phase markers from the verified `source` field. Missing source data is stored as unavailable; no summary body or synthetic subagent relationship is claimed.
- **Native Grok plugin (#1277)** — the repository package contains the exact seven verified hooks, one local Traceary MCP server, and the three shared memory/session skills, with deterministic structural and isolated-install smoke validation.
- **Grok doctor checks (#1278)** — `traceary doctor --client grok` verifies the CLI, plugin enablement and version parity, project-hook trust, the exact installed hook contract, MCP/skill inventory, and recent event coverage without exposing Grok inspect-derived hook target paths or transcript bodies.

### Documentation
- **Install and dogfood guide (#1279)** — bilingual Grok Build documentation covers installation, updates, trust, troubleshooting, the supported coverage matrix, and minimized dogfood evidence.

### Notes
- v0.23.0 has no destructive SQLite migration and adds no MCP tools. The Grok plugin reuses the existing Traceary MCP server. `Stop` is a turn boundary, not a session end. Grok Build 0.2.99 did not live-emit the documented `SessionEnd`, standalone failure, or policy-gated subagent payloads in the verified probes, so Traceary does not claim those capabilities in this release. Follow-ups are tracked in #1299, #1300, and #1301.

## [v0.22.0] - 2026-07-14

### Added
- **Antigravity plugin parity (#1249)** — the packaged Antigravity plugin now includes the Traceary MCP server and memory skills alongside hooks. Doctor verifies MCP registration and packaged/install version alignment, and reports actionable reinstall guidance for stale plugin copies.
- **Current Antigravity capture coverage (#1250)** — Antigravity hooks now correlate current prompt and transcript payloads, record complete turn coverage, and invalidate incomplete turns without discarding legacy transcript data. Doctor reports transcript coverage from bounded metadata rather than exposing transcript bodies.
- **Codex compact and subagent boundaries (#1251)** — the Codex plugin captures `PreCompact`/`PostCompact` boundary markers and correlates subagent stop events with their parent session. Documentation and regression tests define the supported boundary semantics.
- **Codex plugin-hook trust diagnostics (#1252)** — doctor verifies the complete current Codex plugin hook set before reporting trust as healthy. Incomplete or undiscoverable trust state fails closed, and manual fallback hooks are preserved until the full trusted set is confirmed.
- **Activity-aware automatic session GC (#1253)** — hook ingestion runs rate-limited stale-session cleanup using latest activity rather than start time. Cross-process activity leases are published atomically, expire automatically, and protect concurrently active sessions from cleanup races.
- **Durable hook write-path queues (#1269, #1270)** — interrupted hook events are preserved in a durable spool, while per-turn memory extraction runs through a durable asynchronous queue. This keeps host timeout kills and extraction latency out of the synchronous capture path without losing queued work.
- **Duplicate Codex hook remediation (#1271)** — doctor detects duplicate Codex hook registrations and provides lossless, atomic remediation that preserves unrelated hook configuration.

### Fixed
- **Claude SessionEnd cancellation reconciliation (#1254)** — resolved Claude hook cancellation markers are reconciled so doctor surfaces only currently actionable SessionEnd failures.

### Changed
- **Gemini CLI maintenance mode (#1255)** — the Gemini extension remains available for existing installs, but documentation now treats it as maintenance-only after Google's Antigravity CLI transition and directs new installations to the Antigravity plugin.

### Notes
- This release contains no new MCP tools. It adds no destructive data migration; reliability state used by the new queues and cleanup paths is additive and migration-safe.

## [v0.21.4] - 2026-06-20

### Added
- **Antigravity doctor route clarity (#1236)** — `traceary doctor --client antigravity` now reports Antigravity hook installation as independent routes: `antigravity-hooks-workspace`, `antigravity-hooks-user`, and `antigravity-cli-plugin`, plus an aggregate `antigravity-hooks` summary. Missing workspace `.agents/hooks.json` is now `skip` rather than `warn` when a user-level or CLI-plugin route is healthy; doctor warns only when no supported route registers the `traceary` group, and fails when a present route config is malformed enough for Antigravity to reject it.
- **Antigravity capture-level status (#1235)** — doctor now includes `antigravity-capture-levels`, a status-only `pass` check that distinguishes `start_supported`, `tool_audit_supported`, `final_turn_supported`, and `final_turn_unavailable`. This makes the `agy --print` behavior explicit: print mode records session start and `run_command` audits, but the final transcript/turn boundary is unavailable because the host emits no `Stop`/finalization hook in that mode.

### Documentation
- Updated the Antigravity integration, lifecycle, hook README, and hook contract docs with a short `agy --print` capture matrix and clarified that transcripts are captured only when Antigravity emits `Stop` with `transcriptPath`.

This release contains no SQLite schema migration and no new MCP tools.

## [v0.21.3] - 2026-06-20

### Added
- **Restore-capable historical hook content dedupe (#1227)** — `traceary store dedupe content-events` audits historical hook-originated `prompt`/`transcript` duplicate rows and, with `--apply`, quarantines the events into a restore-capable archive instead of hard-deleting them. The default is a dry-run that changes nothing; `--restore <run-id>` recreates an apply run's archived events (all-or-nothing, refusing to overwrite existing event ids), `--client codex|all` scopes the agent, `--strict` reports every exact duplicate group regardless of time gap, and `--json` is available throughout. Duplicate identity matches the `content-event-reliability` diagnostic (`kind, client, agent, session_id, workspace, source_hook, trimmed body`) — the write-side guard uses exact body, not trimmed; only near-simultaneous groups (10s proximity window, clustering consecutive records pairwise as the diagnostic does) are eligible by default; the canonical row kept per group is the earliest RFC3339Nano `created_at` parsed in Go (tie-broken by event id); malformed-timestamp groups are skipped and reported; command audits are not selected as candidates — see #1862 for the cascade hazard this wording concealed. Apply is transactionally safe and idempotent, and quarantined rows disappear from normal `list`, `sessions --snapshot`, `doctor`, `context`, and MCP read surfaces because they are moved out of `events`. Additive schema migration `000019` adds the `event_content_dedupe_archive` table without moving, deleting, or rewriting any existing `events` row; ordinary upgrade/migration performs no automatic cleanup. The `content-event-reliability` doctor check now points to the new dry-run command and clarifies that current write paths already suppress fresh duplicates. See `docs/storage/README.md` for the design note and rollback path.

### Documentation
- **Antigravity headless `agy --print` capture level (#1225)** — documented that headless `agy --print` runs capture session start (`PreInvocation`) and `run_command` audits (`PreToolUse` + `PostToolUse`) only; print mode emits no `Stop`, so the final transcript/turn boundary is recorded only on interactive runs where the host emits `Stop` with `transcriptPath`. This is the expected capture level, not an install failure — confirmed by dogfooding (Traceary 0.21.2, `agy` 1.0.10). The English/Japanese Antigravity integration docs and the host-coverage matrix now state this precisely, and read-side examples now use `traceary list --agent antigravity` (hook events are recorded with `client=hook`, `agent=antigravity`, so `--client antigravity` returns no rows). Added a regression test pinning the documented print-mode capture level without launching `agy` or reading a real transcript.

## [v0.21.2] - 2026-06-20

### Added
- **Stale Gemini-imported Antigravity CLI plugin detection (#1220)** — `traceary doctor --client antigravity` now runs an `antigravity-cli-plugin` check that reads only the Antigravity CLI plugin config files (`plugin.json`, `hooks.json`, `hooks/hooks.json`) under `~/.gemini/antigravity-cli/plugins/traceary`. It warns when legacy Gemini-shaped plugin files remain after migrating to the supported Antigravity hook runtime, with remediation steps, passes on the supported top-level `traceary` hook group, and skips absent CLI plugin directories so `traceary hooks install --client antigravity` users are not failed.
- **Docs** — the English/Japanese Antigravity integration docs now document the stale Gemini-imported CLI plugin migration path.

This release contains no SQLite schema migration and no new MCP tools.

## [v0.21.1] - 2026-06-20

### Added
- **First-class Antigravity hook and plugin support (#1213)** — Antigravity is now a real Traceary hook client instead of diagnostics-only. `traceary hooks print/install --client antigravity` renders and merges Antigravity's hook-group `hooks.json` shape (workspace `.agents/hooks.json` or user-level `~/.gemini/config/hooks.json`), preserving every non-`traceary` hook group, and the repository ships a packaged `integrations/antigravity-plugin/` with the same `traceary` hook group plus a `plugin.json` manifest following the official Antigravity plugin schema.
- **Antigravity event coverage** — `PreToolUse`/`PostToolUse` are paired across `stepIdx` to record `run_command` audits, `PreInvocation` drives an idempotent session start/refresh keyed by `conversationId`, and `Stop` records the turn transcript and a turn boundary without closing the session.
- **Antigravity doctor checks** — `traceary doctor --client antigravity` reports `antigravity-capability` (CLI/app-bundle detection, no credential reads or browser automation) and `antigravity-config` (whether the resolved `hooks.json` registers the `traceary` group, with an `--upgrade` remediation).
- **Docs** — the integration, hooks, lifecycle, and release docs now describe Antigravity as a supported host, including the `PreToolUse`/`PostToolUse` pairing, the `Stop` transcript/turn boundary, and the limitations of the public hook surface.

This release contains no SQLite schema migration and no new MCP tools.

## [v0.21.0] - 2026-06-20

### Added
- **Automation-friendly doctor warnings (#1175)** — `traceary doctor` now accepts `--warnings-ok`, letting CI and smoke checks treat warning-only reports as exit code `0` while failures still exit `1` and JSON reports keep the warning summary and per-check severities.
- **Bounded command-audit payloads (#1173)** — command-audit input/output payloads now preserve head/tail context when truncated before persistence, expose original byte metadata in CLI/MCP write results, and can be tuned through `audit.max_input_bytes` / `audit.max_output_bytes` config defaults.
- **Sessions snapshot late-event status (#1172)** — `traceary sessions --snapshot` / `--json` now correctly reflect late-arriving events that land after a session's nominal end, and active-session lookup resolves reliably after GC.
- **Duplicate hook write suppression (#1167)** — the hook pipeline deduplicates prompt and transcript writes within the retry window, preventing redundant rows from repeated hook firings.
- **Memory candidate hygiene (#1169)** — `traceary sessions --snapshot --json` (via `reliability.memory.candidate_hygiene`) now reports hygiene counts, and extraction automatically keeps obvious code and diff fragments out of the review queue so operators see only meaningful candidates.
- **Claude event coverage diagnostics (#1174)** — `traceary doctor` detects Claude event coverage gaps and surfaces missed hook cancellation events as a dedicated diagnostic.
- **Gemini coverage warnings (#1171)** — `traceary doctor` warns when Gemini session data shows boundary-only or audit-only coverage, signaling potential instrumentation gaps.
- **Gemini compact instrumentation docs and doctor check (#1176)** — `traceary doctor` verifies Gemini compact event instrumentation and the docs describe how to confirm compact coverage in practice.
- **Antigravity capability detection (#1195)** — `traceary doctor --client antigravity --json` probes for Antigravity installation and reports one of four states: `not_installed` (no app bundle or CLI found), `tool_unavailable` (app/CLI present but no supported public headless/hook/package surface confirmed), `not_authenticated` (future/reserved: installed with a supported surface but not authenticated or configured — detected via a supported CLI/contract check, not by reading credentials), or `available` (future). On the local development machine, `/Applications/Antigravity.app` (version 2.1.4) is installed with no confirmed CLI/hook contract, so the current state is `tool_unavailable`. Antigravity is not included in the default doctor client list (`["claude","codex","gemini"]`); pass `--client antigravity` explicitly.

### Fixed
- **Audit-reliability duplicate diagnostics (#1168)** — the audit-reliability doctor check no longer emits duplicate diagnostic entries for the same candidate group.
- **Claude hook diagnostic cleanup matching (#1174)** — tightened cleanup matching so cancelled Claude hook invocations are captured rather than silently dropped.
- **SQLite timestamp comparisons (#1185)** — normalized timestamp comparisons in SQLite queries to eliminate boundary mismatches caused by fractional-second format differences.

### Changed
- **Codex Stop is a turn boundary (#1170)** — docs and diagnostics now correctly describe `Codex Stop` as a turn boundary event rather than a session end, matching actual Codex host behavior.
- **Clean My Agent compatibility design note (#1177)** — added a design note documenting Traceary's compatibility posture with the Clean My Agent protocol.
- **Gemini CLI marked legacy; Antigravity migration status added (#1197)** — README, integration guides, and the Gemini extension docs now state that Gemini CLI is the legacy Google AI agent host and Antigravity is the active successor. A new [Antigravity migration status page](./docs/integrations/antigravity.md) documents local discovery (app path, bundle ID, version, URL scheme, user data directory) and makes clear that no supported public CLI/hook contract is confirmed in v0.21.0; Antigravity capability detection is implemented in #1195. Per #1196, v0.21.0 intentionally ships no Antigravity hook, package, generated metadata, or release asset because #1195 confirmed no supported public CLI/hook contract exists; `doctor` reports Antigravity as `tool_unavailable` rather than shipping a fake package. The Gemini CLI extension package continues to be available for existing installs.

### Notes
- v0.21.0 has no SQLite schema migration and no new MCP tools. It is a dogfood-reliability and observability release focused on hook diagnostics, memory hygiene, audit correctness, and session snapshot fidelity.
- v0.21.0 dogfood verification was conducted in a live Traceary workspace before release (#1178).

## [v0.20.1] - 2026-05-31

### Added
- **Doctor hook integrity warnings (#1152)** — `traceary doctor` now detects duplicate Traceary-managed hook registrations in host config files, surfaces guided dry-run-first remediation, and the integration verifier rejects packaged hook assets that accidentally ship duplicate managed entries.
- **Audit reliability dogfood signal (#1153)** — `traceary doctor` adds a bounded `audit-reliability` check that reports duplicate command-audit candidate groups and workspace-drift candidates with counts and sampled event IDs only, without dumping command input/output bodies.

### Changed
- **MCP search semantics clarified (#1155)** — the MCP search tool schema and docs now spell out that `query` is a literal full-text search string; boolean-looking text such as `OR` is not an any-match operator.

### Fixed
- **Command-audit workspace attribution and duplicate rows (#1149)** — Codex command audits now prefer explicit workspace/cwd evidence over stale hook session state, and SQLite ingestion suppresses near-identical duplicate command-audit rows in the hook retry window.
- **Piped JSON and snapshot broken-pipe exits (#1154)** — CLI JSON/snapshot commands now treat downstream closed pipes as a normal Unix pipeline condition instead of surfacing noisy broken-pipe errors.
- **Traceary self-inspection audit noise (#1150)** — hook audit ingestion now skips Traceary read-only self-inspection commands, Traceary MCP read tools, and explicit `TRACEARY_NO_AUDIT` opt-outs while preserving normal generic tool audits.

### Notes
- v0.20.1 has no SQLite schema migration and no new MCP tools. It is a patch release focused on audit correctness, hook diagnostics, and dogfood signal quality.

## [v0.20.0] - 2026-05-29

### Added
- **First-class tool-failure capture (#1116, #1117)** — `list --failures` works again. No host exposes a numeric exit code in its post-tool hook payload, so Traceary now records a structural `failed` flag instead: Claude's `PostToolUseFailure` (top-level `error`) and Gemini's spawn-level `tool_response.error` are flagged, while Codex exposes no structured failure signal and is recorded as an unflagged audit. The hook contract docs were corrected to describe what the hosts actually expose.
- **Cockpit memory inbox backlog (#1115)** — the cockpit Memory tab surfaces inbox curation debt (accepted / candidate / new-since-last-review counts) via a cheap `CountByStatus` query — no expensive reliability scan and no `List`. Memory cues stay in the Memory tab; the session-focused Top/Sessions surfaces remain session-only.
- **memory inbox cleanup composition summary (#1114)** — `memory inbox cleanup` reports an aggregate `total / by_source / by_type` breakdown of the matched candidates so an operator sees the batch makeup before `--apply`. It stays reject/preview-only; bulk accept is intentionally excluded to respect the evidence-first review rails.

### Changed
- **True candidate/accepted counts when the reliability scan saturates (#1111)** — the reliability surface reports exact accepted/candidate totals from `CountByStatus` instead of capping at the bounded scan limit.
- **Tighter extraction noise gate (#1113)** — auto-extraction hides review fix-instruction fragments (`修正案:` / `Fix:` / `**Fix**:`) from the inbox, guarded so a line that carries a durable constraint is not hidden.
- **Repository tooling migrated to Go (#1118, #1119, #1120, #1121, #1122)** — maintainer-only repository helpers moved from Python to a single `go run ./cmd/repo-tooling ...` entrypoint: `integrations verify`, `docs verify-i18n`, `release verify-changelog`, `docs verify-landing`, and `release bump-version` replace the four `scripts/verify_*.py` verifiers and `scripts/bump_version.py`, completing the documented repo-tooling migration order. CI, the Makefile, the release workflow, and CONTRIBUTING are wired to the Go commands; the remaining Python scripts (e.g. `verify_release_manifests.py`) are outside that migration plan.
- **Honest MCP / handoff contract framing (#1106, #1107)** — the cross-machine handoff doc is truthed to the shipped five-table bundle, and the MCP 8-tool surface is described as the current frozen contract.
- **Stricter command groups (#1142)** — command groups (`memory`, `store`, `session`, and their sub-namespaces) now reject an unknown subcommand with a usage error and a non-zero exit instead of silently printing help and exiting 0. A bare group invocation (e.g. `traceary memory`) still prints help; scripts that relied on a typo'd subcommand exiting 0 will now fail loudly.

### Removed
- **CLI cleanup (#1108, #1109, #1110)** — removed the unreferenced `session-top` alias, retired the v0.14 / v0.15 migration-error command stubs, and deprecated (hid) the empty integration command subtree.

### Notes
- Schema: additive migration `000017` adds `command_audits.failed` (`NOT NULL DEFAULT 0`); existing rows default to `0`. No MCP tool changes. The `command_executed` JSON output gains an additive, `omitempty` `failed` field that also round-trips through bundle export/import.
- Tests: the CLI test package pins `TRACEARY_LANG=en` via `TestMain` so golden snapshots stay locale-hermetic (#1105).

## [v0.19.0] - 2026-05-26

### Added
- **Tail-first cockpit shell (#1053, #1054)** — `traceary tui` now opens on the Live/Tail stream instead of a Home triage board, with Claude/Codex-like tab navigation, row movement, Enter/Esc drill-in/back behavior, and live auto-follow semantics for recent Traceary events.
- **Dedicated Sessions tab and editable Settings (#1055, #1056, #1083)** — the cockpit separates Tail and Sessions into distinct tabs, and Settings now supports arrow-key form controls for safe language/read/redaction configuration updates without leaving the TUI.
- **Evidence-first Memory review hardening (#1057, #1066)** — Memory review now blocks evidence-less accept/edit-distill decisions until supporting refs are attached, adds `traceary memory inbox attach <id> --evidence kind:value [--artifact kind:value]`, and lets the interactive review TUI queue `r` attach actions before accept/edit-distill.
- **Japanese TUI copy refresh (#1058)** — refreshed Japanese cockpit and Memory-review copy while keeping literal command names copyable in English.
- **Versioned host-native memory activation files (#1050)** — the repository now versions Traceary-managed Claude/Gemini memory import stubs and generated project memory projections so dogfood activation state is shared with future agents.
- **Primary Sessions dashboard command (#1083)** — added `traceary sessions` as the operator-facing dashboard command with the same filters, live TUI, `--snapshot`, and `--json` behavior as the permanent compatibility `traceary top` alias.
- **Evidence-rich Memory inbox inspection (#1091)** — added `traceary memory inbox show <memory-id>` and expanded `memory inbox list` with `CONFIDENCE` / `REVIEW` columns so operators can inspect source context, evidence refs, artifact refs, guidance, and accept-readiness before deciding on a candidate.

### Changed
- **Bare CLI opens the Tail-first TUI in interactive terminals (#1060)** — running `traceary` with no subcommand now opens the same Tail-first cockpit as `traceary tui` when stdin/stdout are TTY-backed. Non-interactive callers keep deterministic help/fallback output and should prefer explicit script-friendly commands such as `traceary list`, `traceary sessions --snapshot [--json]`, and `traceary doctor --json`; `traceary top --snapshot [--json]` remains available as a permanent compatibility alias.
- **Cockpit review invariants codified (#1059)** — historical Codex review findings around the cockpit are now pinned as regression coverage, including weak-memory accept confirmation, 80x24 dogfood smoke, Japanese narrow snapshots, and Settings write safety.
- **Latest-session schema test alignment (#1068)** — latest-session tests now use the same production migration-backed schema path as the runtime database.
- **Cockpit memory-review glossary tightened (#1070)** — the TUI, CLI help, `top --snapshot` empty state, and related memory review error messages now consistently call the candidate queue the “memory review queue” in English and `メモリ候補の確認キュー` in Japanese, while keeping literal `traceary memory inbox ...` command paths, `candidate(inbox)` metrics, and existing `top --snapshot` section headers copyable for scripts.
- **Sessions text snapshots include operator names (#1083)** — `traceary sessions --snapshot` and compatibility `traceary top --snapshot` text rows now include `name="..."` before raw `workspace=` / `agent=` metadata. The JSON snapshot schema remains unchanged; scripts that consume text should parse `key=value` fields instead of relying on positional columns.
- **Cockpit Tail and Sessions surfaces simplified (#1082, #1083, #1092)** — Tail is now a read-only, terminal-height stream with scroll/follow controls and no detail drill-down, while the former Top surface is promoted to a session-only Sessions tab. Cockpit navigation is now `Tail | Sessions | Memory | Settings`; memory candidates, stale-memory cleanup, and reliability scans stay in the Memory tab or standalone `traceary sessions` / `traceary top` compatibility surfaces.
- **Cockpit Settings navigation matches global tab behavior (#1081)** — left/right and tab/shift-tab move between cockpit tabs from Settings instead of mutating the highlighted setting; setting changes are staged with Enter or direct value shortcuts.

### Fixed
- **CLI session-end attribution inheritance (#1078)** — when ending an existing session, `traceary session end` preserves omitted client, agent, and workspace attribution inherited from the matching session start instead of rewriting the end event to default `cli` / `manual` attribution.
- **Cockpit Tail rendering parity (#1089)** — cockpit Tail rows now share the compact `traceary tail` color semantics while hard-capping row width before ANSI wrapping, preventing truncated/wrapped lines from corrupting the TUI viewport.
- **Sessions dashboard scalability (#1090)** — the Sessions surface keeps large session sets usable by sorting dashboard rows by active/recent priority without mutating snapshot output, keeping identity-first rows readable, and caching subtree priorities for the cockpit view.
- **Cockpit Tail truncation marker cleanup (#1097)** — cockpit Tail rows still compact oversized payloads before rendering, but no longer append a literal `[truncated]` suffix that consumed horizontal space in the live stream.
- **Sessions inline detail context (#1098)** — opening a Sessions detail now keeps the Sessions summary, selected-row context, and dashboard visible in the same tab, with height budgeting for long details on larger terminals.

### Notes
- v0.19.0 has no SQLite schema migration and no new MCP tool additions.
- `Formula/traceary.rb` is still generated by the tagged release workflow; it is not edited in the release-preparation PR.

## [v0.18.0] - 2026-05-24

### Added
- **Reference-driven cockpit UX baseline (#1035)** — added bilingual design documentation that audits the v0.17 cockpit against mature terminal UI patterns, defines the v0.18 information architecture, and records the global navigation, state-feedback, and release acceptance rules for the operator console.
- **Persistent cockpit navigation shell (#1040)** — `traceary tui` now has numbered global sections for Home, Live, Doctor, Memory, Sessions, and Settings, with visible section chrome, tab / shift-tab navigation, and `Esc` as an in-cockpit back action while `q` / Ctrl-C remain quit shortcuts.
- **Discoverable contextual actions (#1041)** — the `?` help overlay now renders a contextual action menu for the current cockpit screen, hiding unavailable shortcuts and surfacing the valid next actions for Live details, Doctor remediation, Memory review, Sessions, and Settings.
- **Actionable Home triage board (#1043)** — the cockpit Home screen now prioritizes operator attention cards for problems, new activity, memory inbox state, active sessions, recent failures, and health, with explicit next-action targets instead of raw count dumps.
- **Cockpit dogfood snapshots and release checklist (#1044)** — added golden snapshots, keyboard-path tests, terminal-size smoke coverage, and bilingual manual dogfood checklists so cockpit regressions are caught before release.
- **Japanese cockpit UI (#1045)** — localized cockpit navigation, Home cards, footer/help copy, Doctor/Live/Sessions surfaces, and Memory review decision guidance while keeping command names copyable in English.
- **Cockpit Settings section (#1046)** — added a `6 Settings` cockpit section that shows config path/status, environment override diagnostics, read-only preset/rule summaries, and safe staged updates for `ui.language`, `read.color`, `read.fields`, and validated `redact.extra_patterns` writes.

### Changed
- **Memory review decisions are evidence-first (#1042)** — the cockpit Memory review flow now shows source, confidence, quality signals, evidence/artifact counts, candidate age, duplicate/supersede hints, and an accept-as-is checklist before accepting candidate memories. Low-confidence and `extracted-hidden` candidates require an extra accept confirmation.
- **CLI language precedence is configurable (#1046)** — operator-facing CLI/TUI language selection now follows `TRACEARY_LANG` > config `ui.language` > built-in English, and saving Settings refreshes the current cockpit language when no environment override is set.

### Notes
- v0.18.0 has no SQLite schema migration and no new MCP tools.
- Existing script-friendly commands such as `traceary top`, `traceary tail`, `traceary doctor`, `traceary session handoff`, and `traceary memory inbox review` remain available; the cockpit is the discoverable operator console layered on top of those surfaces.
- Settings writes are conservative: invalid or unreadable config JSON is not overwritten, regex additions are validated before staging, and writes use atomic replacement.

## [v0.17.1] - 2026-05-23

### Fixed
- **Release-bot Homebrew autolabel hardening (#1021)** — the PR-side `autolabel` job now skips release-generated Homebrew formula branches (`maintenance/homebrew-v*`) and documents why those PRs are not release-note classification inputs. The normal autolabel path keeps running for human, Dependabot, and feature branches with explicit `issues: write` permission, and CI now verifies the release-drafter workflow guard.

### Notes
- v0.17.1 is a patch release for release automation only. It has no CLI behavior changes, no SQLite schema migration, and no new MCP tools.

## [v0.17.0] - 2026-05-23

### Added
- **Operator cockpit entrypoint (#990)** — `traceary tui` now opens an explicit TTY-only operator cockpit instead of requiring operators to remember separate `top`, `tail`, `doctor`, `session handoff`, and `memory inbox review` commands. Non-interactive callers keep deterministic script-friendly commands and receive fallback guidance when they try to start the cockpit without a TTY.
- **Cockpit home status model (#991)** — the cockpit home screen summarizes active sessions, recent failures, recent commands, candidate memories, accepted-memory counts, stale-session signals, large-payload counts, and doctor status so the operator starts from one triage surface.
- **Live tail inside the cockpit (#992)** — the cockpit can switch into a live event-tail pane with follow/refresh behavior and event-detail drill-down, reusing the existing event formatting and query paths while keeping `traceary tail` available for scripts and dedicated terminal sessions.
- **Memory inbox notifications and review flow (#993, #994)** — the cockpit surfaces candidate-memory counts, remember-intent priority, new-candidate warnings, and a direct memory-review flow so operators can accept, reject, skip, edit/distill, or inspect evidence without leaving the cockpit.
- **Doctor warnings pane (#995)** — `traceary tui` can open doctor details from the cockpit, grouping failures and warnings from the existing doctor report so hook/MCP/configuration problems are visible beside live work.
- **Persistent cockpit last-seen state (#996)** — the cockpit stores local last-seen timestamps under the user state directory, tracks event boundary IDs to avoid duplicate or missed new-event counts, and exposes `traceary tui --reset-state` for operators who want to clear local notification state.

### Changed
- **Explicit cockpit entrypoint documented as the stable path (#997)** — README, CLI reference, and interactive docs now explain that `traceary tui` is the supported operator entrypoint for v0.17.0 while bare `traceary` remains unchanged and continues to show help/usage instead of auto-opening the TUI.

### Notes
- v0.17.0 has no SQLite schema migration and no new MCP tools.
- The cockpit state file is local operator state, not shared project data; deleting it only resets cockpit notification checkpoints.
- Existing `traceary top`, `traceary tail`, `traceary doctor`, `traceary session handoff`, and `traceary memory inbox review` commands remain available for direct use and automation.

## [v0.16.0] - 2026-05-23

### Added
- **Stale active-session safeguards before host context retrieval (#982)** — host-facing context paths now identify active sessions that have aged past the stale threshold and surface cleanup guidance so abandoned sessions do not silently shadow the current working context.
- **Memory inbox backlog controls (#986)** — `traceary memory inbox list` gains age and quality filters, and `traceary memory inbox cleanup` provides a dry-run-first hygiene path for rejecting old or low-quality candidate memories without touching accepted memories.
- **Remember-intent promotion visibility (#987)** — memory inbox and top snapshot surfaces now expose remember-intent candidate counts and source filtering so explicit “remember this” prompts are easier to review and promote.
- **Dogfood reliability metrics in `traceary top --snapshot` (#988)** — text snapshots and JSON snapshots gain an additive reliability section covering stale active sessions, accepted/candidate memory counts, candidate age, and large-payload counts for recent command/failure panes.

### Changed
- **Workspace resolution is shared across sessions, events, and memories (#983)** — workspace-scoped handoff and context loading now use exact-match-first parent/child fallback, with user-visible hints when a child workspace request matched a parent-scoped session through event evidence.
- **Large command payloads are capped on context surfaces (#984)** — recent-command and recent-failure payloads in top snapshots, handoff context, and MCP session context use a shared truncation policy with metadata so noisy command output does not dominate host-agent context windows.
- **Accepted memories are the default durable-memory context (#985)** — host context now prefers accepted memories by default and reports candidate memories separately, reducing the chance that unreviewed extraction output is treated as trusted long-term context.

### Notes
- v0.16.0 has no SQLite schema migration and no new MCP tools.
- The `traceary top --snapshot --json` `reliability` key is additive; existing consumers can continue reading `sessions`, `failures`, `recent_commands`, `candidates`, and `stale_memories`.
- Candidate memories remain review-first: use `traceary memory inbox review` for interactive curation or `traceary memory inbox cleanup --dry-run` before bulk rejection.

## [v0.15.0] - 2026-05-10

### Added
- **Stale memory data in `traceary top --snapshot --json` (#959)** — the top data loader now fetches stale durable memories alongside sessions, recent failures, recent commands, and candidate memories. The JSON snapshot envelope gains a new additive `stale_memories` (`{ count, items }`) key whose rows reuse durable-memory summary fields plus a `reason`.
- **Stale memory pane in `traceary top` (#960)** — the live dashboard and text snapshot now include a fifth pane / section for stale durable memories so memory-hygiene work is visible in the daily-read surface without adding a new command.
- **Per-pane `/` search in `traceary top` (#961)** — the focused dashboard pane now supports incremental filtering with `/`; Enter keeps the filter, `/` reopens it for editing, and Esc clears the active filter without quitting.
- **Enter-to-detail drill-down in `traceary top` (#962)** — highlighted session, event, candidate-memory, and stale-memory rows can open a scrollable detail modal. Session details include lineage plus recent events; event and memory details reuse the existing CLI detail renderers.

### Changed
- **Release-drafter Dependabot intake (#953)** — updated the pinned `release-drafter/release-drafter` and autolabeler action baseline from 7.2.1 to 7.3.0 before release preparation.
- **Go dependency Dependabot intake (#954)** — updated the Go dependency group, including `github.com/charmbracelet/bubbles` 1.0.0, `github.com/anthropics/anthropic-sdk-go` 1.41.0, and the `golang.org/x/*` refresh needed before the TUI-heavy work.
- **Removed-alias documentation verifier covers v0.15 (#958)** — `scripts/verify_docs_no_removed_aliases.py` now rejects docs that recommend the v0.15-removed flat memory verbs or `integration codex uninstall` outside the historical migration allow-list.
- **`memory inbox review` reports per-id failures as command failures (#963)** — queued decisions still run to completion and stdout keeps the exact `FAILED` rows, but a partial review now returns a non-zero error so shell automation cannot treat it as success.
- **README, CLI reference, stability policy, and changelog synced for v0.15 (#964)** — the docs now describe top search / detail / stale-memory panes, the `stale_memories` JSON envelope key, v0.15 alias removals, and the completed Dependabot intake.

### Removed
- **Hidden flat memory aliases (#956)** — removed the v0.14 hidden deprecated aliases for `memory accept`, `memory reject`, `memory remember`, `memory propose`, `memory distill`, `memory extract`, `memory import codex`, `memory import instructions`, `memory export`, `memory activate`, `memory hygiene scan`, `memory hygiene apply`, `memory graph add`, `memory graph list`, `memory supersede`, `memory expire`, and `memory set-validity`. Use the canonical `memory inbox`, `memory store`, and `memory admin` paths.
- **Cleanup-only `traceary integration codex uninstall` (#957)** — removed the hidden cleanup command after the v0.14 migration window. Codex plugin install / uninstall is handled by Codex CLI's official `/plugins` flow; the Codex plugin guide keeps manual cleanup steps for legacy installs.

### Notes
- v0.15.0 has no SQLite schema migration and no new MCP tools.
- The `traceary top --snapshot --json` `stale_memories` key is additive; existing consumers that already read the v0.14 envelope can continue reading `sessions`, `failures`, `recent_commands`, and `candidates`.
- The v0.14 deprecation window for flat memory verbs and the Codex uninstall cleanup path is complete; new scripts should use only the canonical grouped paths.

## [v0.14.0] - 2026-05-07

### Added
- **Shared Bubble Tea TUI foundation under `presentation/cli/tui` (#924)** — introduced a small, opinionated package that wraps Bubble Tea, Bubbles, and Lip Gloss for Traceary's interactive surfaces. The package ships a Lip Gloss palette, a shared key map (movement, paging, select, refresh, help, quit with Ctrl-C and Esc bound to quit), TTY guard helpers, and a `Run` entry point that refuses to start without a TTY and delegates terminal restoration plus signal handling to Bubble Tea. The upcoming `memory inbox review` UI and the redesigned `top` dashboard will both build on this foundation. No user-visible command behavior changes in this release; existing `traceary top` keeps using its current renderer.
- **Interactive `traceary memory inbox review` (#925)** — added a TTY-only walk-through over the candidate durable-memory inbox built on the shared Bubble Tea foundation (#924). The command accepts the same filter set as `memory inbox list` (`--workspace`, `--agent`, `--session-family`, `--type`, `--source`, `--include-hidden`, `--limit`) so reviewers can pivot between the snapshot view and the interactive walk without re-tuning flags. Accept and reject decisions reuse the existing `MemoryUsecase.Accept` / `Reject` use cases (same dedupe, same status transitions); edit/distill requires the operator to type a new fact and routes through `memory store distill --replace=supersede` so the candidate's LLM-authored text is never auto-accepted. Without a TTY the command refuses to start and exits with code `2`, printing fallback guidance pointing at `memory inbox list` plus `memory inbox accept|reject` for batch / scripted callers.

### Changed
- **`traceary top --snapshot` extended for the redesigned dashboard (#929)** — the snapshot routes (`traceary top --snapshot` and `traceary top --snapshot --json`) now mirror the four-pane dashboard introduced in #928 so non-interactive consumers (pipes, CI, scripts) see the same data the live view shows. The text output gains explicit `ACTIVE SESSIONS`, `RECENT FAILURES`, `RECENT COMMANDS`, and `CANDIDATE MEMORIES (count=N)` sections; the active session tree is unchanged inside its section. The JSON contract is wrapped in a stable envelope with `sessions`, `failures`, `recent_commands`, and `candidates` (`{ count, items }`) keys. The session node fields are unchanged from earlier releases, but the top-level shape moved from a bare array of session nodes to this envelope object — scripts that consumed the array directly need to read `sessions` from the envelope. Empty panes serialize as `[]` / `count=0` so consumers can rely on every key being present. Per-pane row caps follow the dashboard defaults (50 failures, 50 recent commands, 25 candidates); the session pane keeps using `--limit`.
- **`traceary top` migrated to a shared TUI multi-pane dashboard (#928)** — the live `traceary top` view is now a Bubble Tea model built on the shared `presentation/cli/tui` foundation (#924) and is rendered as four panes: active sessions, recent failures, recent command_executed events, and durable-memory inbox candidates. Tab / shift+tab cycle pane focus, ↑/↓ (and pgup/pgdn / g / G) scroll the focused pane independently, `r` forces a snapshot refresh, `?` toggles a help overlay, and `q` / Ctrl-C / Esc quit cleanly via the shared safety net. The dashboard reuses the `topDataLoader` (#927) so panes share filter and lineage handling with `--snapshot` / `--snapshot --json`; the snapshot output and command name are unchanged. Non-TTY callers still receive the snapshot text writer. Narrow terminals fall back to a one-row-per-pane viewport so the dashboard stays usable when the window is small.
- **`traceary top` data fetching extracted into a testable loader (#927)** — the active session tree fetch and lineage expansion previously inlined on `RootCLI` now live behind `topDataLoader`, a small seam in `presentation/cli/top_data.go` that returns sessions, failures, recent commands, and candidate memories from a single `loadSnapshot` entry point. The cobra command keeps its current text / JSON snapshot output and only routes its session fetch through the loader; the failures / recent-commands / candidates panes are wired but stay dormant until #928 adds the multi-pane dashboard. Internal tests cover each loader method with deterministic fixtures so the new boundary stays observable as the dashboard grows.
- **`traceary-memory-review` skill points at the interactive CLI as the preferred human fallback (#926)** — the packaged `traceary-memory-review` skill for Claude Code, Gemini CLI, and Codex now names `traceary memory inbox review` (added in #925) as the preferred human fallback when the operator wants to walk the durable-memory inbox themselves at the terminal, and explicitly distinguishes that interactive flow from the script/batch path (`memory inbox list` + `memory inbox accept|reject`). The skill also tightens its no-auto-accept guardrail so the same rule applies to both MCP `manage_memory(action="accept")` calls and the CLI batch commands: never accept candidate memories without an explicit per-id operator decision. Skill version bumped to `1.1.0`; trigger phrases are unchanged.
- **`memory inbox accept` / `reject` accept a positional id and `--id-only` (#923)** — `traceary memory inbox accept <id>` and `traceary memory inbox reject <id>` now work for the common single-id case so the canonical inbox path matches what operators type interactively. The two canonical commands also gain `--id-only`, mutually exclusive with `--json`, so the canonical surface is a strict superset of the old flat `memory accept <id> --id-only` / `memory reject <id> --id-only` form: a single successful row prints just the memory id on stdout, batches print one id per successful row, and per-id failures surface on stderr with a non-zero exit. The existing `--ids id1,id2,...` form keeps working for batch scripts and MCP callers, and dedupe / failure semantics are unchanged when `--id-only` is not set. The hidden deprecated aliases `memory accept` / `memory reject` now point at the positional canonical form in their stderr deprecation notice.
- **Memory CLI grouped into `inbox` / `store` / `admin` namespaces (#922)** — `traceary memory --help` now advertises the grouped surface (`memory inbox`, `memory store`, `memory admin`) on top of the daily-read commands (`memory search`, `memory show`, `memory list`). The flat implementation verbs (`memory remember`, `memory propose`, `memory distill`, `memory extract`, `memory accept`, `memory reject`, `memory supersede`, `memory expire`, `memory set-validity`, `memory import`, `memory export`, `memory activate`, `memory hygiene`, `memory graph`) keep working as hidden deprecated aliases that emit a single-line stderr deprecation notice naming the canonical replacement and the v0.15 removal target. JSON / stdout output is unchanged so scripted callers and AI integrations keep working through one release of overlap.

### Docs
- **Memory command surface plan for v0.14 (#921)** — added `docs/operations/memory-command-surface.md` (and the Japanese paired doc) auditing every current `traceary memory ...` path and mapping it to the v0.14 target tree. The new tree groups subcommands under `memory inbox`, `memory store`, and `memory admin` while keeping `memory search`, `memory show`, and `memory list` at the top level for daily use. The doc lists every old path that will become a hidden deprecated alias in v0.14 and is scheduled for removal in v0.15.
- **CLI stability and deprecation policy (#931)** — added `docs/cli-stability.md` and `docs/cli-stability.ja.md` documenting the public / admin / plumbing tier classification for the v0.14 command surface, the stderr deprecation notice format (with stdout / `--json` / NDJSON byte-for-byte compatibility for the deprecation window), the one-minor compatibility window, and the v0 vs v1 removal policy. The README and the docs index now link to the policy alongside the CLI reference.
- **README, CLI reference, and operator docs synced for v0.14 (#932)** — the README pair now documents the new memory namespace (`memory inbox` / `memory store` / `memory admin`) and the interactive `memory inbox review` walk-through alongside the daily-read commands. `docs/cli/README.md` and `docs/cli/README.ja.md` reorganize the durable-memory section under the v0.14 namespaces, document the TTY-only `memory inbox review` action keys and exit-code-`2` non-TTY fallback, expand the `traceary top` multi-pane dashboard reference, and rewrite the migration banners for the removed top-level aliases (`init`, `backup`, `gc`, `handoff`, `compact-summary`) and the hidden Codex `integration codex uninstall` cleanup path. Storage / backup / operations / memory / interactive guides all use the canonical `traceary store ...` and `traceary session handoff` paths instead of the retired aliases. The new `scripts/verify_docs_no_removed_aliases.py` (wired into CI) flags any future doc that recommends a removed v0.14 alias outside the migration tables.

### Removed
- **Deprecated top-level command aliases (#918)** — `traceary init`, `traceary backup`, `traceary gc`, `traceary handoff`, and `traceary compact-summary` are no longer registered as working commands and have been dropped from `traceary --help`. Invoking the old names now exits with a usage error that points at the canonical replacement: `traceary store init`, `traceary store backup ...`, `traceary store gc`, `traceary session handoff`, and `traceary session handoff --compact-only`. The aliases have shipped a deprecation notice since v0.9 (see #696); v0.14.0 completes the planned removal.
- **Deprecated `traceary-memory-capture` skill stubs removed (#919)** — the placeholder `traceary-memory-capture` skill is removed from the Claude Code plugin, Gemini CLI extension, and Codex plugin packages. Use `traceary-memory-review` for inbox curation and session recaps, and `traceary-memory-remember` for explicit durable-memory writes.
- **Legacy `traceary integration codex install` retired (#920)** — the legacy install path is no longer a working command. Invoking it now exits with a usage error that names the v0.14.0 removal and points at Codex's official `/plugins` flow as the supported install path. `traceary integration codex uninstall` is kept as a hidden cleanup-only command (absent from `traceary integration codex --help`) for users migrating off the retired install path; it is scheduled for removal in v0.15.

## [v0.13.1] - 2026-05-04

### Changed
- **Compact read rows use interactive terminal width (#908, #912, #914)** — `traceary list`, `traceary search`, and `traceary tail` compact text output now use the detected TTY width instead of the legacy fixed 100-column cap when writing to an interactive terminal. Pipe, redirection, and non-TTY output keep the prior 100-column fallback so scripted output stays stable; `--wide` and `--json` remain outside the compact formatter contract. Dogfood coverage exercised all three commands in both TTY and pipe paths, and regression tests now pin the formatter budget behavior.
- **Dependency maintenance for v0.13.1 (#879, #910)** — updated `github.com/mattn/go-runewidth` to 0.0.23, `github.com/modelcontextprotocol/go-sdk` to 1.6.0, `github.com/pelletier/go-toml/v2` to 2.3.1, and `modernc.org/sqlite` to 1.50.0. Review triage confirmed Traceary does not use the MCP SDK `SetError` or Streamable HTTP cross-origin paths affected by upstream behavior changes, and the SQLite-backed store tests pass on the new driver.
- **Release-drafter action pin refresh (#878, #911)** — updated the pinned `release-drafter/release-drafter` and autolabeler action SHA to the upstream `v7.2.1` commit while keeping full-SHA pinning for supply-chain hygiene.

### Notes
- v0.13.1 is a patch release: no schema migrations, no new CLI flags, and no host activation behavior changes.

## [v0.13.0] - 2026-05-03

### Added
- **Claude Code host-native activation (#892, #893)** — `traceary memory activate --target claude` now plans, diffs, reports status, and explicitly applies a two-file activation pair: a managed import stub in `CLAUDE.md` plus accepted memories in `.traceary/memories/claude.md`. `traceary doctor --client claude` surfaces the same status and dry-run/apply remediation, and the structural smoke test verifies first apply, idempotent re-apply, final `in_sync`, and doctor pass behavior.
- **Gemini CLI host-native activation (#894, #895)** — `traceary memory activate --target gemini` provides the same read-only status/dry-run/diff and explicit apply workflow for `GEMINI.md` plus `.traceary/memories/gemini.md`. Apply preserves user-authored host context and Gemini-owned `## Gemini Added Memories` content, and `traceary doctor --client gemini` exposes actionable activation checks.
- **Activation target contract and docs (#889, #896)** — the new host-native activation ADR defines Claude/Gemini paths, import-stub marker layout, status states, safety rules, `.gitignore` policy, rejected alternatives, and the release sub-issue sequence. Memory, CLI, and integration docs now describe one cross-host workflow for Codex, Claude, and Gemini.

### Changed
- **Shared activation infrastructure (#890, #891)** — marker parsing, managed-region replacement, host target resolution, and safe activation file I/O are now host-agnostic primitives. The two-file planner tracks independent actions, statuses, and diffs for the host context stub and external memory file, writes the external memory file first, rejects unsafe targets such as symlinks/directories/newer markers, and remains idempotent.
- **Dogfooding evidence for activation workflows (#896)** — release-prep docs now record a Claude and Gemini temp-fixture dogfood pass covering `status -> dry-run --diff -> apply -> apply -> status -> doctor`. Codex activation behavior is unchanged from v0.12.0.

### Notes
- v0.13.0 is a minor release focused on completing host-native activation for Claude Code and Gemini CLI while preserving the v0.12 Codex activation contract.
- Live Claude/Gemini runtime probes remain opt-in via `TRACEARY_ENABLE_CLAUDE_RUNTIME_SMOKE=1` and `TRACEARY_ENABLE_GEMINI_RUNTIME_SMOKE=1` because host authentication and first-time import approval are environment-dependent. The default smoke/dogfood path verifies Traceary's deterministic file planning, apply, idempotency, preservation, and doctor behavior.

## [v0.12.0] - 2026-05-02

### Added
- **Durable-memory candidate quality controls (#857, #864)** — extraction now hides low-signal noise such as diff fragments, generated-code markers, standalone shell commands (including `rtk ...` wrappers), review-only conclusions, transient work declarations, and PR-round chatter while preserving durable Japanese / multilingual preferences and constraints.
- **Explicit remember and lifecycle extraction paths (#856, #862, #865)** — explicit "remember this" prompts, short remember-intent follow-ups with adjacent context, post-compact summaries, and clear/reset summaries now propose reviewable durable-memory candidates with evidence refs instead of relying on manual notes only.
- **Candidate distillation (#858)** — `traceary memory distill` turns one or more candidate memories into an accepted operator-curated fact while preserving source refs and supporting keep / reject / supersede source handling.
- **Codex memory bridge expansion (#859, #860)** — Codex import reads deterministic multi-file Markdown memory layouts under `~/.codex/memories/*.md`, while exports can include `global` memories alongside workspace memories so host-level operating rules travel with repository-specific facts.
- **Codex native activation (#866, #861, #867)** — `traceary memory activate --target codex` now supports dry-run/diff planning, read-only status (`missing`, `stale`, `in_sync`, `invalid`), and explicit `--apply` writes to the Traceary-managed Codex memory target (`~/.codex/memories/traceary.md` by default). Apply preserves user-authored content outside the managed block, is idempotent, refuses newer marker versions, and reports activated counts in text/JSON. `traceary doctor --client codex` surfaces the same activation status and remediation commands.
- **Host activation strategy docs (#868)** — memory and integration docs now distinguish the accepted Traceary store, instruction-file export, and host-native activation, with Codex implemented in v0.12 and Claude/Gemini native writes explicitly deferred to #883 / #884.

### Changed
- **Workspace exports include global memories by default (#860)** — `memory export` / MCP export include global scope entries beside an explicit workspace unless `--no-global` / `include_global=false` is used.
- **Codex import keeps legacy safety but supports shards (#859)** — legacy `MEMORY.md` keeps the historical heading allow-list, while additional Markdown shards import list items under any heading with per-file evidence/artifact refs and symlink/size guards.

### Notes
- v0.12.0 is a minor release focused on durable-memory quality, curation, and Codex-native activation. Claude and Gemini continue to use MCP tools plus instruction-file export for v0.12; native activation writes for those hosts are planned follow-ups, not shipped behavior.

## [v0.11.2] - 2026-04-28

### Added
- **Durable-memory intent diagnostics (#851)** — `traceary memory extract --debug-signals` explains segment-level extraction decisions without creating candidates, including detected features, inferred type, score, decision, reason, evidence refs, artifact refs, and source metadata (`client`, `event_kind`, `source_hook`). The debug path mirrors extraction dedupe, best-score selection, and candidate-limit behavior so dogfooding can see why a signal was proposed, hidden, skipped, or ignored.

### Changed
- **Explicit memory intent is classified instead of keyword-only matching (#851)** — extraction now recognizes durable-memory intent such as `Durable Memory:`, `Memory Note:`, `Remember:`, `Remember this:`, `覚えておいて:`, and `記憶:`. Explicit intent is scored strongly enough to be visible by default, with safe fallback type inference (`preference`, `constraint`, `decision`, `artifact`, otherwise `lesson`) instead of silently dropping ambiguous remember requests.

### Fixed
- **Avoid false-positive memory metrics (#851)** — generic `Memory:` / `メモリ:` telemetry-style lines are intentionally not treated as explicit durable-memory intent, preventing routine resource logs such as `Memory: 2 GB` from becoming visible lesson candidates.

## [v0.11.1] - 2026-04-28

### Fixed
- **Command audit evidence is visible from generic event surfaces (#842)** — `command_executed` event bodies now include the command line, exit code, input payload, and output payload so `list`, `search`, MCP `list_events`, and MCP `search` can retrieve Bash verification evidence without requiring a command-audit-specific detail lookup. Handoff recent-command summaries still trim back to the command line.
- **Claude compact summaries produce durable-memory candidates (#844)** — compact-summary events now run the same heuristic extraction path as prompt / transcript / note signals, and the extractor recognizes Japanese labels and durable markers (`決定`, `判断`, `制約`, `教訓`, `次回`, `確認済み`, etc.). Claude-style Japanese summaries now generate review-only candidates instead of silently returning `[]`.
- **Codex stale hook installs are diagnosed as memory-capture gaps (#843)** — `traceary doctor` now requires both Codex `Stop` hooks (`transcript` and `session stop`) and explains that missing `UserPromptSubmit` / transcript capture starves durable-memory extraction. The repair hint points to `traceary hooks install --client codex --upgrade`.

### Changed
- **Memory extraction visibility uses signal scoring (#835)** — the `extracted` vs `extracted-hidden` decision now combines structured labels, evidence refs, artifact refs, durable English/Japanese markers, and Latin/CJK length instead of using a length-only gate. Duplicate candidates are collapsed by dedupe key using the highest-scoring signal before assigning source, so weak early signals cannot hide stronger structured evidence.

## [v0.11.0] - 2026-04-27

### Added
- **Lifecycle observability documentation (#817, #818)** — new `docs/hooks/lifecycle-events.md` and `docs/hooks/host-coverage.md` (en+ja) describe the six lifecycle event kinds and a per-host wiring matrix.
- **Hook-driven L2/L3 memory pipeline (#825, #826, #829, #831)** — Claude `PreCompact` summary is synced into `sessions.summary`; subagent-stop and session-end hooks auto-extract candidate memories (`source=extracted`, `status=candidate`); `handoff` and `get_context` payloads include candidate memories with a status marker.
- **Quality filter + extracted-hidden visibility (#831, #833)** — auto-extracted candidates are filtered by length heuristic (Latin 20 / CJK 10 runes; artifact-types exempt), and the new `extracted-hidden` source flag preserves rejected items without surfacing them by default. CLI and MCP search both default-exclude `extracted-hidden` while exposing it on opt-in.
- **14-day auto-expire for stale candidates (#834)** — gc deletes stale auto-extracted candidates (`source IN ('extracted', 'extracted-hidden')`) older than 14 days, NULL-ing any incoming `supersedes_memory_id` references first to keep FK constraints intact.
- **SKILL redesign (#821, #822)** — `traceary-memory-review` (review/inbox/recap) and `traceary-memory-remember` (explicit-write only) replace the deprecated `traceary-memory-capture`, shipped to all three host integrations.
- **Gemini lifecycle wiring (#819, #820)** — Gemini CLI now records `prompt` events via `BeforeAgent` and `compact_summary` markers via `PreCompress`.
- **Daily host hook drift check (#828)** — `docs/operations/scheduled-tasks.md` documents a `/schedule`-driven daily diff between upstream host hook references and `host-coverage.md`.
- **Memory model docs (#823, #824, #827)** — README aligns on the three-layer model wording, the `candidate` status terminology is unified across docs, and `evidence_refs` / `artifact_refs` kind enums are now published.

### Changed
- **`traceary top` handles East Asian Wide characters (#836)** — runewidth-based column tracking replaces rune counting in `top`, `event_text_formatter`, and timeline padding. `runewidth.DefaultCondition.EastAsianWidth` is pinned to narrow at init time so column accounting is deterministic regardless of host locale.
- **MCP body truncation (#837)** — `list_events`, `get_context`, and `search` now truncate long event bodies at 500 runes by default, with `body_truncated` / `body_length` markers and `body_limit` / `full_body=true` overrides. `body_blocks` is omitted when truncation occurs.

### Notes
- Codex CLI `compact_summary` remains unimplemented because upstream openai/codex#16098 has not landed a compact hook.
- v0.11.0 is a minor release: no schema migrations; JSON contract additions only.

## [v0.10.3] - 2026-04-26

### Breaking changes
- **`traceary top --snapshot --json` contract split (#795)** — top snapshot JSON now uses a top-specific contract instead of reusing `traceary session tree --json`. Existing session tree fields remain intact, and top snapshots add `latest_event_kind`, `latest_event_message`, and `latest_event_at` for live dashboard consumers.

### Added
- **Workspace and latest event in `traceary top` rows (#794)** — text snapshot and the live TUI now include `workspace=…/owner/repo` (tail-preserving truncate at 36 runes) and `last=<kind>: <message>` (80-rune scrubbed message, `-` when there is no event yet) so parallel sessions are distinguishable at a glance. The recommended interactive workflow doc now lists `traceary top` as the first live-inspection command.
- **Latest event metadata on `SessionSummary` (#793)** — `LatestEventKind` and `LatestEventMessage` are populated by a new `latest_events` window-function CTE in `list_sessions.sql` / `list_session_tree.sql` / `session_lineage.sql`, with deterministic tie-breaking (`created_at DESC, id DESC`) and a new `idx_events_session_created_at_id_desc` index. Bodies are passed through `ExtractPlainBody` so transcript thinking blocks never reach the message field. MCP `session_status` payloads are explicitly guarded against exposing the new fields.

### Performance
- **`list_sessions` paginates before aggregating (#793)** — `LIMIT` / `OFFSET` are now pushed into the `filtered_sessions` CTE so the per-session event aggregation only touches the page that the caller actually requested, instead of every session matching the filter.


## [v0.10.2] - 2026-04-26

### Fixed
- **Hook audit / subagent-stop tests time bomb** — `TestRootCLI_HookAuditCommand_UsesActiveSubagentSession` and `TestRootCLI_HookSubagentStopCommand_EndsChildAndClearsActiveState` had hard-coded `started_at` timestamps that aged past the 24-hour `hookActiveSubagentStateTTL`, so `pruneHookActiveSubagentState` cleared the state before the assertion ran. Surfaced when v0.10.1's Homebrew formula PR CI ran. Tests now use `time.Now().UTC()` so the fixture is always within TTL.

## [v0.10.1] - 2026-04-26

### Fixed
- **PreToolUse subagent capture for `Agent` tool name (#785)** — Claude Code's plugin hooks now match `Task|Agent` for the PreToolUse:subagent-start hook. Previously the matcher accepted only `Task`, so subagent invocations dispatched as `Agent` (the current Claude Code tool name) never created the active-subagent state file or a child session row. Surfaced during the v0.10.0 post-release dogfooding (#778).

## [v0.10.0] - 2026-04-26

### Added
- **Bundle manifest v2 skeleton (#737)** — bundle export now writes `manifest_version=2` with a per-table registry entry for `events` (`table_name`, file, row count, SHA-256 checksum), import keeps the v1 reader path, and `bundle import` adds `--on-conflict {skip,replace,error}` plus the reserved `--missing-parent {reject,skip,backfill}` flag.
- **Bundle durable memories (#739)** — bundle export now includes `memories.ndjson` with scope, validity, supersession, evidence refs, and artifact refs. Bundle import surfaces `memories_imported` / `memories_skipped` counts and writes newly imported memories as review-required `candidate` rows (the candidate trust default) even if the source row was already accepted, so cross-machine memory trust is never elevated automatically.
- **Marketplace release manifest verification (#713)** — `scripts/verify_release_manifests.py` now verifies Claude/Codex marketplace manifests exist and that Claude, Gemini, and Codex plugin manifest versions match the root `VERSION`. CI, the release workflow, and `make release/bump` run the guard before publishing.
- **Sectioned `traceary doctor` output (#734)** — doctor reports are grouped into `Environment`, `Database`, `Plugins`, `MCP`, and `Hooks`; JSON output now includes additive `sections`, `summary`, and `exit_code` fields. Check severities are normalized to `PASS` / `WARN` / `FAIL`, with exit code `0` for all pass, `1` for any fail, and `2` for warnings without failures.
- **Experimental Anthropic native memory-tool backend (#742)** — `pkg/anthropicmemory` exposes a Go handler for Anthropic SDK `BetaMemoryTool20250818CommandUnion` payloads and returns SDK `tool_result` content backed by Traceary's local `memory_tool_files` table. The tool contract is pinned to `memory_20250818`; upgrades require manual review, not automatic SDK field bumps. A live-API smoke example is available in `examples/anthropic-memory/`.

### Docs
- README and Claude plugin docs now use Claude Code's `/plugin marketplace add` → `/plugin install` flow instead of the removed `claude plugins install` CLI wording.
- `docs/release/README.{md,ja.md}` documents release manifest verification and the `make release/bump VERSION=X.Y.Z` fix path for version drift.
- `docs/integrations/anthropic-memory-tool.{md,ja.md}` — explains native memory tool vs Traceary MCP `manage_memory`, path-traversal and size-limit threat model, SDK wiring, storage inspection/backup, experimental status, and version pinning. `docs/integrations/agent-sdks.{md,ja.md}` now removes the incorrect Python lock-in rationale and links to the native Go backend.

### Breaking changes
- **MCP tool consolidation (#708, breaking)** — the MCP server now exposes exactly 8 tools. The old 24 tool names were removed and replaced by action-parameter dispatch:

  | Old tool | New call |
  |---|---|
  | `propose_memory` | `manage_memory(action="propose", ...)` |
  | `remember_memory` | `manage_memory(action="remember", ...)` |
  | `accept_memory` | `manage_memory(action="accept", ids="<id>", ...)` |
  | `reject_memory` | `manage_memory(action="reject", ids="<id>")` |
  | `expire_memory` | `manage_memory(action="expire", ids="<id>", ...)` |
  | `supersede_memory` | `manage_memory(action="supersede", target_id="<id>", fact="...", ...)` |
  | `set_memory_validity` | `manage_memory(action="set_validity", ids="<id>", valid_from="...", valid_to="...", ...)` |
  | `import_memory_instructions` | `manage_memory(action="import_instructions", ...)` |
  | `accept_memories_batch` | `manage_memory(action="accept", ids=[...], ...)` |
  | `reject_memories_batch` | `manage_memory(action="reject", ids=[...])` |
  | `retrieve_memories` | `query_memory(action="retrieve", ...)` |
  | `export_memories` | `query_memory(action="export", ...)` |
  | `memory_pack` | `query_memory(action="pack", ...)` |
  | `scan_memory_hygiene` | `query_memory(action="scan_hygiene", ...)` |
  | `start_session` | `manage_session(action="start", ...)` |
  | `end_session` | `manage_session(action="end", ...)` |
  | `active_session` | `session_status(action="active", ...)` |
  | `latest_session` | `session_status(action="latest", ...)` |
  | `session_handoff` | `session_status(action="handoff", ...)` |
  | `add_log` | `record_event(type="log", ...)` |
  | `add_audit` | `record_event(type="audit", ...)` |
  | `list_events` | `list_events(...)` |
  | `search` | `search(...)` |
  | `get_context` | `get_context(...)` |

- **CLI JSON timestamp and duration freeze (#729)** — all CLI `--json` timestamp fields (`created_at`, `started_at`, `ended_at`, `valid_from`, `valid_to`, etc.) now serialize as UTC RFC3339Nano (`YYYY-MM-DDTHH:MM:SS[.nnnnnnnnn]Z`) before golden fixtures are recorded. `traceary session tree --json` drops `duration_ms` and keeps `duration_sec`; `traceary timeline --json` replaces the string `duration` field with numeric `duration_sec`.

## [v0.9.0] - 2026-04-25

Minor release: **multi-host local memory substrate completion (pre-v1.0 stabilization)**. v0.9 closes the remaining portability + structural gaps before a v1.0 scoping discussion. New top-level CLI grouping, an additive temporal graph overlay on durable memory, encrypted cross-machine event bundles, and consolidated agent-SDK integration docs.

### Added
- **Memory graph overlay (#573)** — additive `memory_edges` table layers typed relationships (`supersedes` / `contradicts` / `supports` / `related-to` / `causes`) on top of the existing memory store. Each edge carries its own half-open `[valid_from, valid_to)` window so `--as-of` queries compose with memory validity. `traceary memory graph add <from> --to <id> --relation <type>` and `traceary memory graph list [--memory-id <id>] [--relation <type>] [--as-of <ts>]`. Migration 000013 + compound partial indexes. SQLite stays the primary store; no graph-DB dependency. See `docs/architecture/temporal-memory.md` for the full evaluation.
- **Encrypted portability bundles (#572)** — `traceary bundle export --out <path>` produces an XChaCha20-Poly1305 archive (key derived via Argon2id) that operators can carry between machines via any transport (AirDrop / scp / Syncthing / iCloud — the bundle is already AEAD-encrypted). `traceary bundle import` is idempotent (UNIQUE collisions counted as `events_skipped`). v0.9 covers events; sessions / audits / memories / edges land in #702.
- **Agent SDK integration docs (#571 + #564-A)** — `docs/integrations/agent-sdks.{md,ja.md}` covers Claude Agent SDK, OpenAI Agents SDK, and Google ADK with verified MCP integration examples. Zero Python added — `traceary mcp-server` is the canonical path. Anthropic native memory-tool backend deferred to v0.10 as #699.

### Changed
- **CLI top-level reorganization (#696)** — administration commands moved under `store` (`store init`, `store backup create/restore`, `store gc`); session-bootstrap commands consolidated under `session` (`session handoff`, `session handoff --compact-only` replacing `compact-summary`). Top-level count: 22 → 16. Old top-level `init` / `backup` / `gc` / `handoff` / `compact-summary` remain as **deprecated aliases** with deprecation notices routed to **stderr** (so stdout stays byte-for-byte compatible with v0.8.x scripts) and hidden from `--help`. Aliases will be removed in v1.0.

### Dependencies
- `github.com/pelletier/go-toml/v2` 2.2.4 → 2.3.0
- `golang.org/x/mod` 0.34.0 → 0.35.0
- `golang.org/x/sys` 0.42.0 → 0.43.0
- `modernc.org/sqlite` 1.48.2 → 1.49.1
- New: `golang.org/x/crypto` (Argon2id + XChaCha20-Poly1305 for bundle encryption)

### Docs
- `docs/architecture/temporal-memory.{md,ja.md}` — temporal graph evaluation + minimum viable overlay design.
- `docs/integrations/agent-sdks.{md,ja.md}` — SDK MCP integration matrix + examples.
- `docs/operations/cross-machine-handoff.{md,ja.md}` — bundle export/import flow, transport recommendations, schema-safety rules.
- CLI reference promotes `session handoff` / `store *` as canonical forms; old paths documented as deprecated.

### Included work items for v0.9.0
- #696 v0.9-5 CLI subcommand reorganization
- #573 v0.9-3 temporal knowledge graph evaluation + minimum overlay
- #571 v0.9-1 OpenAI Agents SDK / Google ADK integration evaluation
- #564 v0.9-4 Claude Agent SDK integration (MCP path; native memory-tool backend split to #699)
- #572 v0.9-2 encrypted bundle export / import (events)

### Follow-up tickets
- #699 — v0.10 reassess Anthropic native memory-tool backend
- #702 — v0.10 extend bundle to sessions / audits / memories / edges

## [v0.8.2] - 2026-04-24

Patch release collecting v0.8.1 quality-phase tech-debt: transcript search no longer leaks thinking-block text, MCP \`list_events\` exposes the canonical block form alongside the plain-text projection, \`--source-hook\` now uses a compound index, and \`presentation/cli/doctor.go\` stops importing \`infrastructure/filesystem\` directly.

### Added
- **MCP \`list_events\` / \`add_log\` return \`body_blocks\`** — canonical transcript envelopes are exposed in their structured \`[{type, text}, ...]\` form so programmatic consumers can round-trip a transcript or build their own block-aware renderer. The existing \`body\` field keeps returning the plain-text projection (no thinking). \`search\` and \`get_context\` intentionally omit \`body_blocks\` so thinking-block text does not leak through those surfaces.
- **SQLite compound index for source_hook queries** — migration 000012 drops the simple \`idx_events_source_hook\` and creates \`idx_events_source_hook_time (source_hook, created_at DESC, id DESC) WHERE source_hook IS NOT NULL\`. Combined with a split into a primary-only query and a legacy-fallback UNION ALL query, \`traceary list --source-hook <name>\` now uses a covering index scan instead of filtering a created_at-ordered scan in memory.

### Changed
- **\`application\` gains plugin / hooks inspector contracts** — \`application.PluginCacheInspector\` + \`PluginCacheStatus\`, \`application.ClaudePluginDetector\` + \`ClaudePluginDetection\`, and an \`ExtractManagedKeyFromEntry\` method on \`application.HooksInspector\`. \`presentation/cli/doctor.go\` and \`claude_plugin_detection.go\` consume these interfaces instead of importing \`infrastructure/filesystem\` directly, restoring the hexagonal dependency direction flagged during v0.8.1 quality phase.

### Fixed
- **\`traceary search\` skips thinking-only matches** — v0.8.1's \`ExtractPlainBody\` stripped thinking blocks from the display surface, but the SQL search still ran \`body LIKE ?\` against the raw envelope. A match that only landed inside a \`thinking\` block would return a row that then rendered blank, effectively leaking internal reasoning into the search surface. The SQL now runs \`LIKE\` against a \`json_each\`-extracted projection of text blocks for canonical envelopes (with a \`typeof()\` guard that matches \`DecodeCanonicalEnvelope\`'s contract); legacy plain-text rows and non-envelope JSON stay raw-searchable.
- **Gemini CLI smoke warnings** — \`scripts/smoke_test_integrations.sh gemini\` wrote \`{}\` to \`~/.gemini/projects.json\`. Gemini CLI 0.38 expected \`{"projects":{}}\`, so \`ProjectRegistry.getShortId\` threw during cleanup and the smoke output carried two noisy \`Early cleanup failed\` / \`Tool output cleanup failed\` warnings per invocation. Writing the correct shape silences the warnings without weakening smoke coverage.

### Included work items for v0.8.2
- #682 search skips thinking-block text in transcript JSON envelopes
- #683 \`--source-hook\` filter now uses the source_hook index
- #684 MCP list_events exposes body_blocks
- #685 doctor drops infrastructure/filesystem import
- #536 gemini smoke cleanup warnings silenced

## [v0.8.1] - 2026-04-24

Patch release focused on **hook provenance, transcript structure, and validity-window precision**: a new `events.source_hook` column records exactly which host-side hook produced each event, transcript / prompt bodies are persisted as structured JSON blocks (thinking vs text separated), and the SQLite memory validity filter now preserves sub-second precision so the half-open `[valid_from, valid_to)` contract holds at fractional boundaries.

### Added
- **`events.source_hook`** — every event carries the hook identifier that produced it (`stop`, `subagent_stop`, `pre_compact`, `post_compact`, `session_start`, `session_end`, `user_prompt_submit`, `post_tool_use`, `after_agent`, `after_tool`). Non-hook writes (`traceary log`, MCP `add_log`) leave the column NULL. `traceary list --source-hook <name>` and MCP `list_events` `source_hook` param filter by it; `traceary show`, `list --wide`, `list --json`, `list --fields source_hook`, `context`, and replay HTML all surface the value. Legacy `[phase:subagent]` / `[phase:pre-compact]` body-prefix rows still match the same filter names through a migration-window fallback.
- **Transcript / prompt body blocks** — assistant transcripts and user prompts are now stored as a JSON envelope `{"blocks":[{"type":"thinking","text":"..."},{"type":"text","text":"..."}]}` so block-aware consumers can separate internal reasoning from the user-visible reply. Legacy plain-text rows continue to round-trip unchanged; non-envelope JSON bodies (e.g. `{"foo":"bar"}` notes) are preserved verbatim.
- **`memory supersede --from / --to`** — CLI and MCP `supersede_memory` accept explicit validity bounds on the replacement; reversed windows (`valid_to < valid_from`) are rejected with the same guard as `set-validity`.
- **Doctor multi-version cache warning** — `doctor` combines the existing staleness signal with a new check that fires when the Claude plugin cache contains more than one Traceary version (typical after `claude plugins update` on a resumed session), pointing operators at the fresh-session guidance.

### Changed
- **Memory validity timestamp storage** — `valid_from` / `valid_to` are normalised to fixed-width 9-digit nanoseconds so SQLite's lexicographic comparison matches `time.Time` comparison exactly. A one-off migration (000010) rewrites pre-v0.8.1 rows. The validity filter no longer wraps values in `datetime()`, so the partial index `idx_memories_valid_window` is now used.
- **`MemoryUsecase.Supersede` inherits validity** — when `memory hygiene apply` creates a supersede transition, the replacement now inherits the original's `[valid_from, valid_to)` window unless the caller passes explicit overrides. Prior builds silently dropped the window, which turned `validity_overlap_supersede` into a self-contradiction.
- **Hook body-prefix markers retired on write** — `hook_runtime` no longer emits `[phase:subagent]` on `session_ended` or `[phase:pre-compact]` on `compact_summary`; `source_hook` discriminates the lifecycle instead. Readers keep the prefix fallback for pre-v0.8.1 rows.

### Fixed
- **Non-canonical `--traceary-bin` basename** — `hooks install --upgrade` and `doctor` recognise Traceary-managed commands when the packaged binary is installed at a non-canonical path / basename (symlinks, `/usr/local/bin/traceary-dev`, Homebrew cellar paths). Prior builds misclassified them and emitted misleading "added" / "removed" summaries.

### Docs
- `CHANGELOG{,.ja}.md` entries (this file).

### Included work items for v0.8.1
- #662 structure event body as JSON blocks (transcript + prompt)
- #664 SQLite memory validity filter loses fractional seconds
- #665 MemoryUsecase.Supersede does not propagate valid_from / valid_to
- #666 Log redaction consolidation
- #667 non-canonical `--traceary-bin` basename detection
- #670 doctor plugin-cache active-snapshot vs cache mismatch
- #672 events.source_hook column (write side)
- #679 source_hook read side — CLI / MCP filter + JSON field + replay HTML + retire body-prefix markers

## [v0.8.0] - 2026-04-22

Minor release focused on **replay UX, temporal memory, and transcript capture**: a self-contained replay HTML that operators can share, per-memory validity windows for time-traveled reads, and assistant-reply transcripts across Claude Code / Codex CLI / Gemini CLI. Also expands hook coverage to Claude Code's 2026-Q2 surfaces (SubagentStop / PreCompact) and tightens the `traceary hooks install` and `doctor` ergonomics.

### Added
- **Replay export** — `traceary replay --out <path>` emits a self-contained HTML (inlined CSS, no external assets) with four panels plus a generated-at footer: Sessions, Timeline blocks, Failure hotspots, Durable memories. `--sessions`, `--events-per-session`, `--memories`, `--timeline-blocks`, `--hotspots` govern the per-panel limits. The timeline and hotspot panels share the semantics of `traceary timeline` and `traceary list --failures-only`, so operators can cross-reference either rendering.
- **Transcript events** — `transcript` is a new event kind that records the final assistant turn. Wired into the Claude Code `Stop` hook (JSONL `transcript_path`), the Codex CLI `Stop` hook (`last_assistant_message`), and the Gemini CLI `AfterAgent` hook (`prompt_response`). Built-in redactors and operator-configured `redact.extra_patterns` apply to the captured body.
- **Temporal memory validity** — every accepted memory now carries a `[valid_from, valid_to)` half-open window. `traceary memory set-validity --from / --to / --clear-to` writes the window; `traceary memory list --as-of YYYY-MM-DD` and MCP `session_handoff` / `memory_pack` filter against the window so retrieval can time-travel to any point.
- **Memory retrieval presets** — `--preset resume | review | incident` on `traceary memory list` (and MCP `session_handoff` / `memory_pack`) apply built-in type / confidence / limit defaults. User-defined entries in `read.presets` override built-in names. Explicit filter flags still win over a preset.
- **Memory hygiene detectors** — `memory hygiene scan` gains `validity_overlap_supersede` for overlapping temporally-annotated pairs. Temporally-bounded but disjoint pairs are excluded from the generic `supersede_candidate` pipeline so historical facts are never mis-reported as merge candidates.
- **Claude Code SubagentStop + PreCompact hooks** — wired via `traceary hook subagent-stop claude` and `traceary hook compact claude pre-compact`. SubagentStop persists as `session_ended` with a `[phase:subagent]` body prefix; PreCompact persists as `compact_summary` with a `[phase:pre-compact]` body prefix. `loadCompactSummary` filters the marker so handoff / memory_pack keep returning the latest post-compact digest.
- **PostToolUse matcher expansion** — Claude hook install now matches `Read | NotebookRead | Edit | MultiEdit | Write | NotebookEdit | Grep | Glob | Agent | Task | TodoWrite | WebFetch | WebSearch | ExitPlanMode` alongside `Bash` and `mcp__.*`, so every built-in Claude Code tool invocation is auditable.
- **`hooks install --upgrade`** — non-destructive migration that replaces only Traceary-managed entries, preserves user-added entries, strips obsolete event entries, and prints a summary of added / refreshed / preserved / removed events. Mutually exclusive with `--force`.
- **`hooks install --matcher <preset>`** — built-in `PostToolUse` matcher presets `minimal` (`Bash` + `mcp__.*`), `default` (+ the v0.8-6 built-in tool list; this is what packaged installs use), and `all` (+ `.*`). Omitting `--matcher` picks `default`.
- **Doctor new checks** — `claude-plugin-cache` (semver-aware: cached plugin version vs. marketplace manifest, suggests `claude plugins update`) and `<client>-host-capabilities` informational notes for 2026-Q2 host features.
- **MCP additions** — `add_log` now applies built-in + `extra_redact_patterns` redaction; `session_handoff` / `memory_pack` gain `as_of` for time-traveled memory filtering; `retrieve_memories` accepts the retrieval presets.

### Changed
- **Read-side usecases landed in `application/`** — `ContextUsecase` and `ReplayUsecase` consume `queryservice.*` (not write-side `Usecase` types) and CLI / MCP share the same builders. Removed the presentation-layer fallback that silently constructed a zero-value usecase.
- **Event body phase markers** — shared constants in `domain/types/event_body_markers.go` (`EventBodyMarkerCompactPreSnapshot`, `EventBodyMarkerSubagentStop`). Phase distinctions are encoded as body prefixes, not new event kinds, so downstream consumers stay backwards compatible.
- **Redaction leaf package** — `application/redaction` is now a standalone leaf package shared by write-side usecases and presentation callers. `transcript` / `add_log` ingest surfaces share the same compiled redactor set as `traceary log` / `hook audit`.
- **Codex Stop ordering** — the packaged Codex hook fires `hook transcript codex` before `hook session codex stop` so transcript records against the still-active session (session-stop clears the workspace state file as part of teardown).

### Fixed
- **Transcript redaction parity** — `hook_runtime.go` and MCP `add_log` apply operator-configured `extra_redact_patterns`, matching the audit path's policy. Prior builds silently leaked org-specific secret shapes in `transcript` bodies.
- **CLI vs. MCP null shape** — JSON outputs where a field was `null` in CLI and `""` in MCP (and vice versa) are unified. Empty strings are omitted; explicit nulls represent "unset".
- **`doctor` pseudo-version semver** — Go pseudo-versions (`v0.7.3-0.YYYYMMDDhhmmss-abc...`) are now compared against the latest release tag via semver, so a dev build reports `newer than the latest release` instead of being flagged as downgradable.
- **`doctor` plugin cache staleness** — reads the cached plugin manifest and the marketplace manifest, warns when cached < marketplace, and points operators at `claude plugins update`.
- **Hooks merge `--matcher`-only changes** — the managed-key comparator now includes the matcher so a preset change (same event, different matcher) is classified as `Refreshed` instead of `Preserved`.

### Docs
- `docs/hooks/contract{,.ja}.md` documents the three-tier capability matrix with the new transcript behaviours and the 2026-Q2 host-capability appendix (SubagentStop / PreCompact / Codex `last_assistant_message` / Gemini `AfterAgent` all annotated as `wired`).
- `docs/integrations/codex-plugin{,.ja}.md` and `docs/integrations/gemini-extension{,.ja}.md` list the transcript hook in their "what it wires automatically" sections.
- `docs/cli/README{,.ja}.md` list `--upgrade`, `--matcher`, `--timeline-blocks`, `--hotspots`, `--as-of`, and `--preset` under the corresponding commands.

### Included work items for v0.8.0
- #566 v0.8-4 memory block evaluation
- #565 v0.8-3 temporal validity
- #606 v0.8-7 transcript capture on Claude Stop
- #605 v0.8-6 PostToolUse matcher expansion
- #570 v0.8-5 memory retrieval presets
- #563 v0.8-1 replay export
- #624 v0.8 quality-phase polish
- #625 v0.8-followup redaction leaf package
- #619 v0.8-followup transcript → memory extraction + MCP descriptions
- #629 v0.8-followup SetValidity CLI/MCP tests
- #635 v0.8-followup propose_memory SKILL.md guidance
- #640 v0.8-followup transcript kind consistency
- #633 v0.8-followup doctor plugin cache version check + upgrade docs
- #634 v0.8-followup doctor pseudo-version semver compare
- #626 v0.8-followup transcript extra_redact_patterns
- #628 v0.8-followup CLI vs MCP JSON null shape
- #617 v0.8-followup as_of ContextPackCriteria
- #648 v0.8-followup MCP add_log redaction
- #621 v0.8-followup PostToolUse matcher 2026-Q2
- #632 v0.8-followup hooks install --matcher preset
- #654 v0.8-followup monitoring UX agent in default
- #637 v0.8-followup hooks install --upgrade flag
- #616 v0.8-followup auto-supersede heuristic (validity_overlap_supersede)
- #627 v0.8-followup replay bundle → application layer
- #636 v0.8-followup SubagentStop + PreCompact hooks
- #630 v0.8-followup replay timeline + failure-hotspot panels
- #631 v0.8-followup transcript Codex / Gemini parity
- #666 v0.8.0 move redaction into EventUsecase.Log (mirror AuditRedaction)
- #667 v0.8.0 recognise non-canonical --traceary-bin basenames via traceary- name prefix

## [v0.7.2] - 2026-04-20

Operational-safety hotfix for v0.7.1 runtime issues that affected tail polling, audit duplication, and hook install ergonomics.

### Added
- `traceary hooks install --global` writes hooks into the user-level config (`~/.claude/settings.json`, `~/.gemini/settings.json`) instead of the per-project path. Codex is already user-level so `--global` prints a no-op notice. `--global` is mutually exclusive with `--output` and refuses a relative HOME.
- `traceary doctor` now emits a `<client>-global-config` check alongside the project-level `<client>-config` check (Claude / Gemini; Codex stays opted out because its default install is already user-level).

### Fixed
- SQLite DSN now enables `journal_mode=WAL`, `synchronous=NORMAL`, and `busy_timeout=5000` so `traceary tail` polling no longer blocks behind short-lived hook writes and transient contention is auto-retried instead of surfacing `SQLITE_BUSY` to the caller.
- `traceary hooks install --client claude` detects an active Traceary Claude Code plugin via `~/.claude/settings.json`'s `enabledPlugins` and skips by default so a plugin-managed install plus a settings.json install no longer records every audit event twice. `--force` bypasses the check for plugin-development workflows.
- `traceary doctor --client claude` now reports the double-registration state as `warn` (previously silent pass) and still surfaces malformed project settings as `fail` even when the plugin would otherwise claim the hooks.

### Docs
- `docs/hooks/README{,.ja}.md` describe the `--global` flag, the plugin-skip semantics, and the new doctor checks.
- `docs/operations/README{,.ja}.md` document the new SQLite pragmas and WAL sidecar expectations.
- `docs/backup/README{,.ja}.md` warn about copying a live DB without its `<db>-wal` / `<db>-shm` sidecars.
- `docs/integrations/claude-plugin{,.ja}.md` note that `hooks install` is not required when the plugin is installed.
- `docs/cli/README{,.ja}.md` list `--global` under `hooks install`'s useful flags.

### Included issues
- #607 v0.7.2-1 SQLite DSN WAL + busy_timeout
- #603 v0.7.2-2 hooks install / doctor plugin-aware dedup
- #604 v0.7.2-3 hooks install --global + doctor global-config check

## [v0.7.1] - 2026-04-20

Patch release that closes gaps surfaced during v0.7 Multi-AI reviews
and the v0.7.0 release workflow.

### Added
- `traceary memory hygiene scan --similarity <N>` surfaces a new
  `supersede_candidate` kind: two accepted memories in the same scope
  whose fact text differs but whose word-Jaccard similarity meets or
  exceeds the threshold (default 0.6). The older memory is the
  supersede target; the newer memory's fact is the suggested
  replacement (`replacement_memory_id`, `replacement_fact`,
  `similarity`). `memory hygiene apply --ids` commits the transition
  via `MemoryUsecase.Supersede` inheriting scope / type / refs.
- MCP `export_memories` (read-only) renders accepted memories into
  CLAUDE.md / AGENTS.md / GEMINI.md markdown; MCP
  `import_memory_instructions` parses a path or inline markdown into
  durable-memory candidates. Both tools mirror the v0.7 CLI bridge
  surfaces so agent hosts can round-trip instruction files without
  shelling out.

### Changed
- Bridge marker parser now matches any `:v<N>` begin suffix via regex
  and emits a warning when the encoded version exceeds the binary's
  known max. The exporter keeps writing `:v1`, and the CLI merge
  helper refuses to downgrade a newer block so `:v2` content written
  by a future Traceary build is never silently overwritten.
- Release workflow's umbrella auto-close step now also accepts the
  minor-version title prefix (`v0.7: ...`) when the pushed tag has
  the form `vX.Y.0`, so future minor releases close their tracker
  without operator follow-up.

### Fixed
- `git tag` validation in the release workflow routes `${{ inputs.tag }}`
  through an env var instead of direct shell expansion, closing the
  known GitHub Actions injection shape.
- `mergeMemoryExportIntoExistingFile` anchors the marker regex at the
  start of a line so a marker string that appears inside prose (for
  example in hand-written documentation) cannot be mistaken for the
  managed block start.
- `import_memory_instructions` MCP tool is marked `DestructiveHint:
  false` to match `propose_memory` (both are additive candidate
  writes).

### Included issues
- #592 v0.7.1-1 release workflow matcher
- #593 v0.7.1-2 similarity-based supersede suggestion
- #594 v0.7.1-3 MCP export / import instructions tools
- #595 v0.7.1-4 bridge marker `:v<N>` forward-compat parsing

## [v0.7.0] - 2026-04-20

Codex standardization + durable-memory governance release. v0.7 moves the
read UX forward (configurable columns, presets, color highlighting,
session follow), gives Codex and subagent lineage first-class capture,
and turns durable memory into a governed substrate with inbox review,
bidirectional host-file bridges, and hygiene tooling.

### Added
- `traceary memory import codex` reads `~/.codex/memories/MEMORY.md` and records bullets under User preferences / Reusable knowledge / Failures as durable-memory candidates with file evidence refs
- `traceary memory inbox list / accept --ids / reject --ids` plus MCP `accept_memories_batch` / `reject_memories_batch` for the candidate review workflow
- `traceary memory export --target <claude|codex|gemini> --out <path>` serializes accepted memories into a deterministic markdown block wrapped in `<!-- traceary-memories:begin:v1 -->` markers so re-runs are idempotent and hand-written sections of the instruction file are preserved
- `traceary memory import instructions --source <...> --in <path>` round-trips CLAUDE.md / AGENTS.md / GEMINI.md back into durable-memory candidates
- `traceary memory hygiene scan` surfaces `redaction_hit` / `expiry_candidate` / `duplicate` suggestions for accepted memories; `memory hygiene apply --ids` commits the implied lifecycle transition; MCP `scan_memory_hygiene` mirrors the scanner read-only
- `traceary tail --follow-session <prefix>` tails a specific session id (minimum 8-rune prefix, UUID-safe)
- `traceary session tree` JSON gains `parent_session_id`, `depth`, `duration_ms`, and `subagent_type`; text rows surface the most specific subagent role and `N cmds / M events`; `--root <session-id>` focuses on a subtree and `--ongoing-only` keeps only lineages with an active session
- `traceary tail / list / search` accept `--fields` (configurable column order), `--preset` (built-in catalog `failures` / `prompts-only` / `compact-summaries` plus user-defined presets in `~/.config/traceary/config.json`), and `--color=auto|always|never` highlighting with `NO_COLOR` + terminal-injection defenses
- Codex hooks now capture `UserPromptSubmit` and Codex is reachable through the official Codex plugin directory layout
- `traceary doctor` ships a `<client>-host-capabilities` informational check per client, documenting 2026 Q2 capabilities Traceary does not yet wire (Claude `SubagentStop` / `PreCompact`, Codex memory feature flag, Gemini 0.38.x memory-manager preview)
- MCP tool metadata / annotations audit brings every tool in line with the Tool Search era

### Changed
- Codex standardization: v0.7-1 aligns Codex with the official `/plugins` flow and Plugin Directory conventions
- Read command text output defaults are driven by the new field / preset / color surfaces; legacy `--wide --utc` still reproduces the pre-v0.6.1 byte-for-byte output
- Durable-memory list criteria push `Sources()` down to the SQLite layer so `--source` on the inbox paginates correctly

### Fixed
- `traceary memory import codex` symlinked MEMORY.md rejection now blocks at the raw path, not after EvalSymlinks, so a symlink inside the memory root cannot redirect the reader at another file
- Bridge import dedupe pre-load now uses a valid limit (the real SQLite datasource rejects limit<1); this also fixes the same latent bug in the Codex memories import
- `memory export --out` no longer destroys hand-written sections of CLAUDE.md / AGENTS.md / GEMINI.md — the CLI reads the existing file and replaces only the marker-bracketed block
- `tail --follow-session` advances the cursor over the unfiltered poll batch, so non-matching session traffic no longer pins the scan window
- `session tree --ongoing-only` excludes `status=stale` sessions (previously treated as ongoing because they have no end event)
- Various sanitizer / size-guard / parser robustness fixes across the memories import and bridge import paths

### Included issues
- #551 v0.7-1 Codex plugin directory
- #575 v0.7-2 Codex UserPromptSubmit capture
- #576 v0.7-3 Codex memories import
- #552 v0.7-4 host matrix / doctor / smoke refresh
- #553 v0.7-5 configurable columns for tail / list / search
- #554 v0.7-6 saved view presets
- #555 v0.7-7 highlight / color with NO_COLOR support
- #556 v0.7-8 `tail --follow-session`
- #557 v0.7-9 durable-memory review inbox
- #560 v0.7-10 CLAUDE.md / AGENTS.md / GEMINI.md bridges
- #561 v0.7-11 subagent lineage in session tree
- #568 v0.7-12 durable-memory hygiene (redaction / expiry / duplicate)
- #569 v0.7-13 MCP tool metadata / annotations audit

## [v0.6.1] - 2026-04-15

Terminal readability release for `tail`, `list`, `search`, and `timeline`.

### Added
- `traceary timeline` per-workspace sub-rows with an activity summary chosen via the `compact_summary` → first `prompt` → kind-count fallback chain, plus a `workspace_breakdown` array in the JSON output
- `--utc` flag on `tail`, `list`, `search`, and `timeline` text output for parity (local time remains the default)
- shared `presentation/cli/event_text_formatter.go` helper (compact row / wide row / timestamp / session / workspace shorteners) so `tail`, `list`, and `search` render through the same code path
- "Inspect recent and live activity" section and `traceary timeline` entry in `docs/cli/README.md` / `README.ja.md` plus new tail / timeline examples in the top-level README

### Changed
- `traceary tail`, `traceary list`, and text-mode `traceary search` now default to a compact single-line row (`HH:MM:SS  kind  sess=<first-8>  ws=<basename>  message`) in local time that fits inside ~100 columns; `--wide` restores the legacy seven-column tab-separated format and `--wide --utc` reproduces the pre-v0.6.1 output byte-for-byte
- `traceary timeline` header now includes a `total events:` label alongside the duration

### Fixed
- `traceary timeline` no longer leaks empty-workspace legacy rows into the breakdown or the JSON `workspaces` array
- `traceary timeline` no longer lets a whitespace-only `compact_summary` / `prompt` body override a later non-blank summary candidate in the same block

### Included issues
- #538 compact tail output with local TZ
- #539 timeline activity summary with per-workspace breakdown
- #540 add README examples for tail and timeline workflows
- #541 compact list and search output with local TZ parity

## [v0.6.0] - 2026-04-14

Architecture consistency and runtime entrypoint cleanup release.

### Added
- software architecture principle guides that document the four-layer boundaries, runtime-entrypoint rules, and the role of `scripts/`
- Go `traceary hook ...` runtime subcommands for session boundaries, command audits, prompt capture, and compact-summary capture
- `traceary integration codex install` / `uninstall` as the user-facing Codex integration entrypoints
- maintainer-facing documentation for the planned `go run ./cmd/repo-tooling ...` migration path

### Changed
- packaged hook generation now targets Go runtime entrypoints directly instead of relying on embedded runtime shell-script assets
- repository code now uses the convention Optional API (`Some`, `None`, `Value`) while keeping legacy aliases as compatibility shims
- representative test suites now prefer inline assertions and `cmp.Diff` for repeated comparisons

### Fixed
- hook runtime state handling remains best-effort while clearing stale duplicate end markers and handling wrapper/grandparent process state more safely
- managed hook detection, merge behavior, and Codex plugin install/uninstall flows now preserve unrelated custom hooks and support custom `traceary` wrapper paths

### Included issues
- #459 align Optional[T] API with Go conventions
- #506 document software architecture principles and runtime boundaries
- #507 move hook runtime logic into Go subcommands
- #508 migrate packaged hooks away from embedded runtime shell assets
- #509 reduce Python dependency in user-facing and maintainer workflows
- #522 replace Codex Python install helpers with Go entrypoints
- #523 migrate maintainer Python helpers into Go repo tooling
- #525 migrate Optional[T] toward the convention API
- #527 align repository tests with the Go testing conventions

## [v0.5.2] - 2026-04-14

Documentation accuracy, navigation, and GoDoc polish release.

### Added
- durable memory concept guides under `docs/memory/` in English and Japanese

### Changed
- refreshed the storage and interactive guides so they match the shipped `tail`, `handoff`, and durable-memory behavior
- aligned `workspace` terminology across public docs and operator-facing CLI help text
- reorganized README/docs entry points around the three-layer model, lifecycle, hook contract, and durable memory flows
- updated release/support guidance to reflect the current maintainer review flow and release automation
- deepened GoDoc package/interface comments so layer boundaries and compatibility surfaces are easier to discover from `go doc`

### Included issues
- #500 refresh stale storage and interactive docs to match shipped behavior
- #501 complete workspace terminology cleanup across docs and CLI help
- #502 improve documentation entry points and add a durable memory concept guide
- #503 refresh release/support docs and examples for the current maintainer workflow
- #504 deepen GoDoc package/interface comments for architecture discovery

## [v0.5.1] - 2026-04-14

Read-side ergonomics and documentation follow-up release.

### Added
- `traceary tail` command for following new events as they arrive, with NDJSON output support
- CI job that enforces CHANGELOG coverage for every released tag before release

### Changed
- README restructured around the three-layer memory model and host-capability matrix
- backfilled missing changelog entries for v0.2.2 through v0.4.0

### Fixed
- `traceary tail` follow mode now scans each poll window under a single SQLite read snapshot, closing a data-loss bug where concurrent writers could silently drop events via OFFSET-based pagination
- durable memory extraction now dedupes existing facts after caller-supplied redaction patterns normalize them, so rotating an extra redact pattern no longer produces duplicate candidates
- broadened artifact-ref extraction to cover more path shapes (dotted paths, trailing punctuation) while rejecting slash-prose false positives

### Included issues
- #473 broader artifact-ref extraction for memory candidates
- #474 dedupe extracted memories across redaction-rule changes
- #477 backfill missing changelog entries for v0.2.2 through v0.4.0
- #478 restructure README around the memory model and host capabilities
- #481 live tailing for Traceary event streams
- #483 enforce changelog coverage in CI and release preparation
- #489 fix tail pagination data loss under concurrent writes
- #490 strengthen dedupe test to cover redaction-pattern normalization
- #491 pin tail boundary dedupe and From inclusivity contract

## [v0.5.0] - 2026-04-13

Durable memory and context-aware workflows release.

### Added
- first-class durable memory domain model with typed scopes, evidence refs, artifact refs, and lifecycle state
- durable memory SQLite persistence and query support
- CLI durable memory commands: `remember`, `propose`, `accept`, `reject`, `supersede`, `expire`, `list`, `search`, `show`, and `extract`
- `ContextUsecase`-backed structured handoff/context assembly shared by `traceary handoff`, `traceary session handoff`, and `traceary compact-summary`
- MCP durable memory tools and memory-aware context retrieval
- candidate extraction from session summaries, compact summaries, and note/review/prompt signals

### Changed
- release workflow now uses a GitHub App token for the Homebrew maintenance PR path on protected `main`
- integration manifests and package metadata advance to the `0.5.0` release line

### Included issues
- #457 Use GitHub App token for Homebrew release PRs
- #453 Define a three-layer model for audit logs, working memory, and durable memory
- #460 Introduce the Memory aggregate and typed memory value objects
- #461 Add SQLite persistence and query support for durable memory
- #462 Add manual memory lifecycle usecases and CLI commands
- #463 Introduce ContextUsecase and unify handoff/context semantics
- #464 Add MCP memory tools and memory-aware context retrieval
- #465 Extract memory candidates from session and compact summaries

## [v0.4.0] - 2026-04-12

Timeline, prompt capture, and architecture-hardening release.

### Added
- event-kind expansion for `compact_summary` and `prompt` signals, plus `--kind` support for `traceary log` / MCP `add_log`
- generated hooks for `PostCompact` and `UserPromptSubmit`, including persisted compact-summary and prompt events
- `traceary timeline` plus timeline block query support for workspace activity inspection
- lifecycle and privacy documentation for the expanded hook surface

### Fixed
- session boundary persistence, duplicate session handling, and compact/prompt agent resolution became more defensive
- hook install/read paths now reject unsafe symlink traversal patterns
- `--db-path` / `TRACEARY_DB_PATH` are honored consistently across subcommands
- query/input validation gaps introduced during interface consolidation were restored

### Changed
- the presentation, usecase, queryservice, and sqlite wiring was consolidated around multi-method interfaces and datasource-per-aggregate structure
- repository/type ownership moved deeper into `domain/` and `application/types`, including the `domain/port` removal
- JSON/output structs, DTOs, and Optional propagation were normalized across CLI and MCP surfaces

## [v0.3.0] - 2026-04-11

Workspace rename and consolidated-usecase architecture release.

### Added
- `Client` and `Workspace` value objects plus filter-criteria DTOs for the new application-layer query surface
- consolidated Event/Session/Store usecase interfaces and a service-factory-based composition path
- repository interfaces and session-label support needed for the next architecture pass

### Changed
- renamed the repository/work-context concept to `workspace` across hooks, CLI, docs, and storage-facing APIs
- moved DB path injection to datasource construction and migrated presentation/MCP wiring onto the consolidated usecases
- refreshed release automation/supporting repo metadata (release checklist, dependabot, pinned actions, release-drafter split)

### Fixed
- MCP session handoff now preserves `session_id` correctly
- remaining `repo` references and generated plugin hook drift were removed after the workspace rename
- release automation and review follow-ups landed before the release tag

## [v0.2.5] - 2026-04-11

Session lifecycle and queryservice cleanup release.

### Added
- `traceary session tree --json`
- `--since` / `--until` aliases for session-list date filters
- parent-session propagation through `TRACEARY_PARENT_SESSION_ID`

### Fixed
- handoff / compact-summary now pass the requested session filter through session lookup correctly
- session end, duplicate session start, stale-session GC, and invalid parent-session input handling became stricter and more explicit
- doctor version comparison now strips build metadata before evaluating upgrade status

### Changed
- extracted stale-session closing into a dedicated usecase
- moved queryservice consumer interfaces to `domain/port`
- extracted remaining inline SQL into embedded `.sql` files

## [v0.2.4] - 2026-04-11

MCP audit enrichment patch release.

### Added
- MCP audit payloads now fall back to `tool_name` when `tool_input` is empty

### Fixed
- `traceary doctor` recognizes Claude plugin installs as a valid hook source
- ending an already-ended session now emits an explicit warning instead of silently doing nothing

### Changed
- release/version-bump automation advanced to support the newer patch-release flow

## [v0.2.3] - 2026-04-11

Review-fix patch release for `v0.2.2`.

### Fixed
- follow-up review findings from the `v0.2.2` release line

### Changed
- Homebrew formula metadata advanced to the `v0.2.2` release state

## [v0.2.2] - 2026-04-11

Query-surface ergonomics patch release.

### Added
- `traceary list --from/--to`
- `traceary session list --client`
- `list_events` MCP filters for client / agent / workspace / session / kind
- positional argument support for `traceary backup create`

### Fixed
- `traceary show` now includes `exit_code` for command-audit events
- `traceary search --failures` counts as a valid structured search constraint
- `traceary list --kind audit` resolves cleanly to command-audit events
- CLI date parsing and session-list date-range validation behave consistently, including inverted-range rejection

## [v0.2.1] - 2026-04-11

Complete v0.2.0 scope gaps.

### Added
- `traceary session gc` command to close stale sessions with `--dry-run` support
- `session_handoff` MCP tool for structured session summary
- `traceary search --failures` flag for failure-first search
- Compact-summary command tests (3 cases)
- Golden file test for session start hook output
- `traceary_resolve_session_id` and `traceary_resolve_effective_repo` shared helpers in common.sh

### Changed
- Extracted `search_events` SQL to go:embed file
- Consolidated shared hook resolution functions to reduce duplication
- Fixed goreleaser formula generation (`skip_upload: true` instead of invalid `disable: true`)
- Added auto-merge for Homebrew formula PRs in release workflow

### Included issues
- #277 Extract remaining SQL
- #278 Session handoff MCP tool
- #279 Compact-summary tests
- #280 Search --failures flag
- #281 Session gc command
- #283 Hook function consolidation
- #284 Golden file tests

## [v0.2.0] - 2026-04-11

Context preservation and production readiness release.

### Added
- Automatic context preservation: PostCompact and SessionStart(compact) hooks inject lightweight context pointer after compact/clear
- `traceary compact-summary` command for LLM-free context pointer generation
- `traceary session handoff` command for concise session state summary
- `traceary session tree` command for parent-child session visualization
- `traceary list --failures` flag for failure-first view (filter by non-zero exit code)
- `exit_code` column in command_audits for failure tracking (migration 000005)
- Version check in `traceary doctor` via GitHub API with 3s timeout
- Hook contract documentation defining capability tiers across Claude, Codex, Gemini
- Integration contract tests verifying hooks.json structure for all 3 clients
- Migration regression tests (empty DB, idempotency, backfill accuracy)

### Changed
- Gemini CLI AfterTool expanded from `run_shell_command` to all tools
- Stale session detection: active sessions >24h marked as "stale" in session list
- README restructured as CLI-first install flow (Step 1: CLI, Step 2: Plugin)
- Makefile translated to English with `code/build` and `code/cover` targets added
- All test names migrated from Japanese to English for OSS contributors
- Repository interfaces moved to `domain/port` package (fixing infrastructure → application dependency)
- `list_sessions` SQL extracted to embedded file via go:embed

### Improved
- domain/model coverage: 48.8% → 97.6%, domain/types: 42.3% → 100%
- scripts/hooks coverage: 14.3% → 78.6%
- mcpserver coverage: 66.7% → 73.8%

### Included issues
- #236 Automatic context preservation across compact/clear
- #237 Session handoff command
- #238 Session tree visualization
- #239 Failure-first view in list
- #240 Gemini full tool audit
- #241 Codex SessionEnd reliability (stale detection)
- #242 Unified hook contract across clients
- #243 scripts/hooks test coverage
- #244 domain model/types test coverage
- #245 main/mcpserver test coverage
- #246 Hook payload normalization (exit_code)
- #247 Integration contract tests
- #248 Migration regression tests
- #249 Version check in doctor
- #250 README CLI-first restructure
- #251 Repository interfaces to domain/port
- #252 SQL extraction to go:embed
- #253 Test names English migration
- #254 Makefile improvements

## [v0.1.19] - 2026-04-10

This release improves CLI visibility, makes config failures visible before they silently weaken redaction behavior, and removes drift-prone hook asset duplication.

### Added
- `traceary doctor` now reports config health states for missing, loaded, unreadable, and invalid `config.json` files
- CLI and MCP config loading now emit operator-visible warnings when a broken config disables extra redaction patterns
- regression coverage for embedded hook script line-ending normalization and required-flag setup behavior

### Fixed
- `traceary session list` text and JSON output now surface `label`, `summary`, and `parent_session_id` consistently
- CLI docs and top-level docs now document `traceary session label` and the richer `session list` metadata surface
- tabular session metadata output now normalizes tabs/newlines to avoid terminal layout breakage
- packaged hook scripts now normalize embedded line endings to LF before installation, avoiding `/bin/bash\r` shebang regressions on Windows checkouts

### Changed
- packaged hook assets are now derived from the canonical `scripts/hooks/*.sh` sources instead of duplicate handwritten string literals
- the remaining Cobra required-flag setup panics were replaced with graceful command-construction errors while preserving required-flag semantics
- updated integration manifests to version `0.1.19`

### Included issues
- #219 Surface session metadata consistently in CLI output and docs
- #220 Make config load failures visible to operators
- #221 Make hook scripts single-source for packaging and tests
- #222 Replace remaining CLI setup panics with graceful errors

## [v0.1.18] - 2026-04-10

This release introduces a dedicated sessions table, enriches session metadata with labels, summaries, and parent-child relationships, and improves data quality.

### Added
- `sessions` table with migration and backfill from existing events
- `traceary session label <text> --session-id <id>` command to tag sessions
- `--label` filter for `session list` command
- `--summary` flag on `traceary session end` to record session summaries
- `--parent-session-id` flag on `traceary session start` for sub-agent hierarchy
- MCP tool call recording via `mcp__.*` matcher in Claude Code hooks
- Gemini CLI one-command install script (`scripts/install-gemini-extension.sh`)

### Fixed
- Audit hooks now persist repo from session start and reuse it, preventing CWD-based repo drift in sub-agents
- Audit script falls back to `tool_name` when `tool_input.command` is absent (MCP tools)
- Consolidated date validation into queryservice layer (removed redundant infra-layer validation)
- Fixed excess `localizef` arguments in doctor config checks

### Changed
- `session list` query rewritten to use sessions table with events JOIN for aggregated counts
- `SessionSummary` DTO now includes `label`, `summary`, `parent_session_id`
- Updated integration manifests to version `0.1.18`

### Included issues
- #196 Consolidate date validation into queryservice layer
- #200 Record MCP tool calls via hooks
- #201 Add searchable labels/task names to sessions
- #202 Record parent-child relationships between agent sessions
- #203 Normalize repo field to prevent CWD-based drift
- #204 Record session summary on session end
- #206 Introduce session metadata model
- #207 Improve Gemini CLI installation experience

## [v0.1.17] - 2026-04-09

This release focuses on multi-agent workflow improvements and CLI ergonomics.

### Added
- `traceary session list` command — aggregated session summaries with status, duration, event/command counts, and agent breakdown per session
- sub-agent identification for Claude Code — hooks now read `agent_type` from the payload and record hierarchical agent names (e.g. `claude/Explore`) when running inside a subagent
- `--from`, `--to` date filters for `session list` with YYYY-MM-DD validation

### Fixed
- MESSAGE column in `list`/`search` table output is now truncated to 80 characters with newline normalization — prevents terminal layout breakage from long command bodies
- `chmod(0600)` errors during DB initialization are now best-effort — read-only commands work on read-only filesystems or when the DB is owned by another user

### Changed
- enforced "1 issue = 1 branch = 1 PR (no exceptions)" rule in CLAUDE.md, AGENTS.md, and GEMINI.md
- updated integration manifests to version `0.1.17`

### Included issues
- #185 Truncate MESSAGE column in list/search output
- #186 Add session summary command (`session list`)
- #187 Support sub-agent identification for Claude Code
- #188 Make read-only commands safe on read-only filesystems
- #194 Add hook guardrail for 1-issue-1-PR rule

## [v0.1.16] - 2026-04-09

This release improves code quality, adds user-configurable audit redaction patterns, and enriches debug-level diagnostics across the CLI and MCP server.

### Added
- user-configurable audit redaction patterns via `~/.config/traceary/config.json` — extra regex patterns are applied after the built-in rules in both the CLI (`traceary audit`) and the MCP server (`add_audit`)
- debug-level logging for suppressed cleanup errors across all `infrastructure/sqlite/` files
- debug-level logging for each fallback stage in session and repo context resolution
- `CLAUDE.md`, `AGENTS.md`, and `GEMINI.md` project convention files for consistent AI agent behavior
- tests for `LoadConfig`, `compileExtraRedactPatterns`, and `setupLogger`

### Fixed
- replaced `log.Fatalf` in `init()` with a graceful error return from `run()` — invalid `LOG_LEVEL` now prints a clean error instead of a stack trace
- MCP server now loads config once at startup instead of per-request

### Changed
- added issue closing policy to agent instruction files (implementation PRs close sub-issues only; parent issues are closed by release PRs)
- excluded AI agent instruction files from the docs i18n check
- documented config.json and extra redaction patterns in the environment reference docs
- updated release-facing integration manifests to version `0.1.16`

### Included issues
- #170 Replace panic calls in CLI initialization with graceful errors
- #171 Make audit redaction patterns user-configurable
- #172 Add debug logging for suppressed cleanup errors
- #173 Clarify error propagation in session resolution logic

## [v0.1.15] - 2026-04-09

This release closes the last dogfood follow-ups from `v0.1.14` by making local-only git repositories behave like stable work contexts and by making `traceary doctor` clearer on first run.

### Fixed
- local-only git repositories now fall back to the git worktree root when `remote.origin.url` is missing, so `traceary log` / `traceary audit` reuse the active session instead of dropping back to `default`
- packaged hook scripts now use the same local-only git fallback, keeping Claude / Codex / Gemini integrations aligned with the CLI
- `traceary doctor` now reports first-run host config states as `warn` instead of generic failures and keeps JSON output machine-readable
- hook-script materialization problems that block setup guidance but do not necessarily mean a broken install are now surfaced as `warn` with clearer messages

### Changed
- documented the local-only git worktree fallback and the `warn` vs `fail` `traceary doctor` semantics across the root README and the CLI / hooks / environment docs
- updated release-facing integration manifests to version `0.1.15`
- refreshed the release guide examples to point at `v0.1.15`

### Included issues
- #165 Make doctor clearer on first-run integration states
- #166 Improve work-context detection for local-only git repositories

## [v0.1.14] - 2026-04-09

This release packages the integration/runtime fixes merged after `v0.1.13` together with the release-metadata alignment needed to publish them cleanly.

### Fixed
- made shared `SessionEnd` handling idempotent so duplicate Gemini session-end hook invocations record only one `session_ended` event
- fixed the Codex local install helper so it installs the active plugin cache, enables `codex_hooks`, and merges the Traceary-managed hooks into `~/.codex/hooks.json`
- fixed the Codex uninstall helper so nested plugin subtables are removed cleanly from `config.toml`
- corrected the GoReleaser Homebrew formula test to use `traceary --version`

### Changed
- reorganized the root README and host integration docs around plugin / extension installation before manual CLI workflows
- updated release-facing integration manifests to version `0.1.14`
- filled in the missing `v0.1.12` and `v0.1.13` changelog entries and removed stale pinned release examples from the release guide

### Included issues
- #159 Codex local install does not activate the Traceary plugin runtime
- #160 Gemini extension records duplicate `session_ended` events
- #161 Root README should prioritize plugin and extension install flows
- #163 Align release metadata with the current release line
- #164 Use --version in the generated Homebrew formula test

## [v0.1.13] - 2026-04-09

### Added
- `--json` support for `traceary log`, `traceary audit`, and `traceary session {start,end,latest,active}`
- structured filters for `traceary list`: `--kind`, `--client`, `--agent`, `--session-id`, and `--repo`

### Changed
- redefined `traceary session latest` to prefer the newest lifecycle boundary while keeping lookups scoped to the same session context
- improved manual command ergonomics around defaults, JSON output, and hooks guidance in CLI help and docs

### Fixed
- preferred the newest `session_started` event when the same session is started more than once
- ignored lifecycle boundaries from other repos or agents that reuse the same `session_id`
- added regression coverage for cross-context latest-session and active-session lookups

### Included issues
- #146 dogfood ergonomics follow-up
- #147 fix session latest semantics for ended sessions
- #148 align machine-readable output for mutating and session helper commands
- #149 improve `traceary audit` ergonomics
- #150 add structured filters to `traceary list`
- #151 surface environment variables and defaults in CLI help
- #152 improve `hooks print` discoverability
- #153 clarify and standardize manual CLI defaults

## [v0.1.12] - 2026-04-09

### Added
- a shared native integration contract for Claude Code, Codex, and Gemini CLI
- a Claude Code plugin package with the Traceary MCP server, hooks, commands, and skill surfaces
- a Codex plugin package with the Traceary MCP server, hooks, commands, and skill surfaces
- a Gemini CLI extension package with the Traceary MCP server, hooks, commands, and skill surfaces
- integration validation / packaging coverage plus install, update, uninstall, and smoke-test guidance

### Included issues
- #140 native agent integrations
- #141 define the shared integration contract
- #142 publish a Claude Code plugin
- #143 publish a Codex plugin
- #144 publish a Gemini CLI extension
- #145 add install/update/uninstall/doctor guidance and smoke tests

## [v0.1.11] - 2026-04-09

### Added
- a minimal Traceary mark for README and release surfaces

### Changed
- simplified the top-level README into a shorter landing page and moved the detailed navigation into the docs index
- reorganized `docs/README.md` / `docs/README.ja.md` as the central detailed documentation map
- rewrote the main Japanese docs and high-traffic guide pages into more natural Japanese
- moved private security-reporting guidance into `CONTRIBUTING.md` / `CONTRIBUTING.ja.md` and removed the standalone `SECURITY.md` files

### Included issues
- #133 public surface polish
- #134 rewrite Japanese docs into natural Japanese
- #135 simplify README and reduce link sprawl
- #137 reorganize docs landing pages and cross-links
- #138 reassess and minimize the security-policy footprint
- #139 add a minimal visual identity

## [v0.1.10] - 2026-04-09

### Fixed
- corrected the GoReleaser Homebrew configuration to reference the generated archive ID, allowing tagged releases to publish archives and the tap formula successfully again

## [v0.1.9] - 2026-04-09

### Added
- safer backup restore flow with interactive confirmation and `--yes`
- script-friendly `--id-only` output for mutating commands
- named `--command`, `--input`, and `--output` flags for `traceary audit`
- dedicated CLI/environment/storage/operations/interactive docs
- Homebrew distribution flow backed by GoReleaser formula automation
- `list_events` as a read-only MCP tool for recent-event parity
- `traceary completion` for Bash, Zsh, Fish, and PowerShell

### Changed
- onboarding and hooks docs now point users at guided setup and failure-mode checks earlier
- `traceary log` and `traceary audit` now reuse the latest non-stale active session for the resolved repo/work context before falling back to `default`
- the public README now includes CI/release badges plus explicit privacy / no-telemetry / support posture
- hooks, storage, and operations docs now document runtime assumptions more explicitly

### Included issues
- #106 onboarding and daily-use ergonomics
- #107 safer backup restore flow
- #108 script-friendly mutating command output
- #109 named audit flags
- #110 CLI / env reference docs
- #111 onboarding / first-run docs
- #112 Homebrew distribution flow
- #113 guided setup for supported clients
- #114 storage model / schema / gc docs
- #115 active session defaults for manual log / audit
- #116 hook edge cases and failure-mode docs
- #117 MCP read workflow parity
- #118 public OSS trust and polish
- #119 concurrency / hook-state assumptions
- #120 interactive inspection ergonomics

## [v0.1.8] - 2026-04-08

### Added
- `traceary doctor` / `traceary status` for DB and hooks diagnostics
- public `SECURITY.md` / `SECURITY.ja.md`
- `traceary backup create` / `traceary backup restore`
- dedicated backup / transfer guides under `docs/backup/`
- MCP session lifecycle tools: `start_session`, `end_session`, `latest_session`, and `active_session`

### Changed
- `hooks install` now merges Traceary-managed hooks into supported existing client config files by default instead of forcing full replacement
- portable hook scripts no longer require `python3` at runtime
- `traceary audit` now redacts common secret-like values before persistence and reports redaction in CLI / MCP output
- public README / hooks / MCP docs now align command surface and platform support expectations
- `traceary list` and `traceary search` now support stable offset pagination with `--offset`

### Included issues
- #88 operational safety and public usability
- #89 safe hooks config merge
- #90 doctor / status diagnostics
- #91 audit secret persistence hardening
- #92 public security policy
- #93 README / platform support alignment
- #94 list / search pagination
- #95 MCP session ergonomics
- #96 backup / export / import story
- #97 reduce hook runtime dependency friction

## [v0.1.7] - 2026-04-08

### Added
- added the MIT `LICENSE`
- added public `CONTRIBUTING.md` / `CONTRIBUTING.ja.md`
- added public MCP integration guides under `docs/mcp/`

### Changed
- `traceary session end` now inherits `client`, `agent`, and `repo` from the matching `session_started` event when those flags are omitted
- added public install/release distribution docs plus GitHub Actions release automation
- switched default operator-facing CLI messaging to English, with `TRACEARY_LANG=ja` as the Japanese opt-in
- changed hooks installation to materialize portable scripts outside the source checkout by default

### Included issues
- #72 public release readiness
- #73 add a project license
- #74 preserve start-time attribution on session end
- #75 make public CLI messaging viable in English
- #76 add public install and release distribution flow
- #77 make hooks install portable outside the source tree
- #78 add CONTRIBUTING guide
- #79 document public MCP server integration

## [v0.1.6] - 2026-04-08

### Changed
- clarified in help/docs that `traceary init` is an optional explicit bootstrap
- changed `traceary session end` to return the recorded event ID instead of the session ID
- improved `hooks --client` to accept `claude-code`, `codex-cli`, and `gemini-cli` as aliases
- localized Cobra-based positional-argument errors into Japanese user-facing messages

### Included issues
- #60 clarify the role of `traceary init` and lazy DB creation
- #61 normalize the `traceary session end` output contract
- #62 improve `hooks print --client` discoverability
- #63 localize CLI argument errors

## [v0.1.5] - 2026-04-08

### Changed
- improved `search --kind` discoverability
- added `TRACEARY_DB_PATH` support across all CLI commands
- standardized CLI failure stderr output to plain `Error: ...`

### Included issues
- #53 improve `search --kind` discoverability
- #54 support `TRACEARY_DB_PATH`
- #55 plain CLI error output

## [v0.1.4] - 2026-04-08

### Added
- Quick Start in `README.md` / `README.ja.md`
- `traceary hooks install`
- `traceary context` / `traceary handoff`

### Changed
- added structured filters to `search`
- added stale-session handling for active sessions
- made audit truncation configurable

### Included issues
- #40 Quick Start
- #41 hooks install
- #42 structured search filters
- #43 context handoff
- #44 stale session handling
- #45 audit truncation configuration

## [v0.1.3] - 2026-04-08

### Fixed
- removed double-wrapped no-rows errors in `session latest` / `session active`
- normalized session lookup not-found handling around a sentinel error

### Included issues
- #37 fix no-rows errors in `session latest/active`

## [v0.1.2] - 2026-04-08

### Added
- `--json` support for `traceary list`, `traceary search`, and `traceary show`
- `traceary session active`

### Changed
- fixed the no-rows behavior in `session latest`
- organized dependency injection around `RootCLIOptions`

### Included issues
- #28 fix no-rows handling in `session latest`
- #29 JSON output for major read commands
- #30 active-session retrieval flow
- #31 reconfirm command audit output search behavior
- #32 `RootCLIOptions` dependency injection cleanup

## [v0.1.1] - 2026-04-08

### Added
- `traceary show <event-id>`
- `traceary session latest`
- `traceary hooks print --client <...>`

### Changed
- made hook config examples directly available from the CLI, shortening dogfood setup steps
- changed the default binary resolution in `hooks print` to the stable `traceary` command name

### Included issues
- #19 dogfood usability improvements
- #20 `traceary show <event-id>`
- #21 `traceary session latest`
- #22 `traceary hooks print --client`
- #26 `hooks print` follow-up fix

## [v0.1] - 2026-04-07

### Added
- SQLite-based local store
- `traceary init`, `log`, `audit`, `list`, `search`, `session start/end`, and `gc`
- MCP server (`add_log`, `add_audit`, `search`, `get_context`)
- hooks integration for Claude Code, Codex CLI, and Gemini CLI

### Included issues
- #11 bootstrap CLI and SQLite store
- #12 log / list
- #13 session start / end
- #14 audit log
- #15 gc / retention
- #16 search / work context
- #17 MCP server
- #18 hooks integration

[v0.1]: https://github.com/duck8823/traceary/releases/tag/v0.1
[v0.1.1]: https://github.com/duck8823/traceary/releases/tag/v0.1.1
[v0.1.2]: https://github.com/duck8823/traceary/releases/tag/v0.1.2
[v0.1.3]: https://github.com/duck8823/traceary/releases/tag/v0.1.3
[v0.1.4]: https://github.com/duck8823/traceary/releases/tag/v0.1.4
[v0.1.5]: https://github.com/duck8823/traceary/releases/tag/v0.1.5
[v0.1.6]: https://github.com/duck8823/traceary/releases/tag/v0.1.6
[v0.1.7]: https://github.com/duck8823/traceary/releases/tag/v0.1.7
[v0.1.8]: https://github.com/duck8823/traceary/releases/tag/v0.1.8
[v0.1.9]: https://github.com/duck8823/traceary/releases/tag/v0.1.9

[v0.1.10]: https://github.com/duck8823/traceary/releases/tag/v0.1.10
[v0.1.11]: https://github.com/duck8823/traceary/releases/tag/v0.1.11
[v0.1.12]: https://github.com/duck8823/traceary/releases/tag/v0.1.12
[v0.1.13]: https://github.com/duck8823/traceary/releases/tag/v0.1.13
[v0.1.14]: https://github.com/duck8823/traceary/releases/tag/v0.1.14
