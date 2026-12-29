# Claude Code plugin

[日本語](./claude-plugin.ja.md)

The Claude package lives under `integrations/claude-plugin/` and is published through the repository-root Claude marketplace manifest at `.claude-plugin/marketplace.json`.

## What it wires automatically

- `SessionStart` / `SessionEnd` hooks
- a `Stop` usage hook that records provider-reported Claude token counters from the local transcript before transcript-event capture
- `PostToolUse` / `PostToolUseFailure` audit hooks for `Bash`, `mcp__.*`, and the built-in tool matcher (`Read`, `NotebookRead`, `Edit`, `MultiEdit`, `Write`, `NotebookEdit`, `Grep`, `Glob`, `Agent`, `Task`, `TodoWrite`, `WebFetch`, `WebSearch`, `ExitPlanMode`)
- contextual skills (one per job; see [skills](./skills.md)): `traceary-session-history`, `traceary-session-refine`, `traceary-memory-review`, and `traceary-memory-remember`. All four route through the Traceary CLI. `traceary-memory-review` triggers on review-intent phrases ("Traceary inbox", "review memory candidates", "session recap"); `traceary-memory-remember` triggers on explicit-write phrases ("remember that", "覚えておいて") or a yes to a fact the agent asked about, and stores it via `traceary memory store propose --user-confirmed`; `traceary-session-refine` writes Motivation + The change refinements via `traceary session refine`.

## Usage accounting

Traceary uses two mutually exclusive Claude capture modes:

- Native interactive sessions read the local Claude transcript at `Stop` and
  record each unique assistant provider response once. Identity is derived
  from `requestId` plus the message id; duplicate transcript rows do not add
  usage twice.
- A Traceary-owned print run records only the terminal `result.usage` summary:

```sh
traceary session run -- claude -p --output-format stream-json "your prompt"
```

The wrapper selects one-shot mode before starting Claude, forwards JSON output
unchanged, and suppresses transcript-call accounting for that run. Input,
cache-creation, cache-read, and output counters retain provider field
semantics, including known zero. Missing fields and unsupported/aborted paths
remain explicitly unavailable; Traceary does not infer totals, model names, or
cost.

The usage reader decodes only session/call/model/counter/terminal metadata.
Available usage from a stored transcript must carry an RFC 3339 timestamp;
Traceary rejects a missing timestamp instead of assigning the Unix epoch. An
unavailable terminal without a provider timestamp uses the inspected local
transcript file time, so it remains in its actual report period. A
Traceary-owned headless result without a host timestamp uses its UTC ingestion
time, which remains reportable without claiming a provider event time.
Prompt, response, thinking, tool, account, transcript-path, and arbitrary error
content are not copied into the usage ledger or durable hook retry spool.

## Memory activation strategy

Claude integration uses Traceary's accepted memory store through
instruction-file export and host-native activation. To make reviewed memories
visible in Claude project instructions, you have two options.

**Option 1 — instruction-file export (still supported).** Export accepted
memories into a Traceary-managed block inside `CLAUDE.md` directly:

```sh
traceary memory admin export --target claude --out CLAUDE.md
```

**Option 2 — host-native activation (v0.13.0+, recommended for projects).** Use
`traceary memory admin activate --target claude` to manage a small import stub inside
`CLAUDE.md` and an external memory file under `.traceary/memories/claude.md`.
The activation pair preserves user-authored content outside the managed
regions, refuses unsafe targets (symlinks, directories, malformed markers,
newer marker versions), and is idempotent. Traceary never writes into Claude's
host-owned auto memory under `~/.claude/projects/<project>/memory/`; that
store remains owned by Claude itself.

```sh
# inspect the live host pair (read-only)
traceary memory admin activate --target claude --status

# preview the planned changes (dry-run, no writes)
traceary memory admin activate --target claude --dry-run --diff

# apply the pair with safe per-file writes (idempotent)
traceary memory admin activate --target claude --apply
```

Defaults:

- activation root: nearest `.git` ancestor, or the working directory when no
  `.git` is present
- host context file: `<root>/CLAUDE.md`
- external memory file: `<root>/.traceary/memories/claude.md`
- import line rendered into `CLAUDE.md`: `@./.traceary/memories/claude.md`

Override with `--root <dir>` or `--path <file>`; see the v0.13 host-native
memory activation [ADR](../architecture/host-native-memory-activation.md) for
the full contract (managed marker layout, status states, and tracked-file
policy) and the [durable memory guide](../memory/README.md#recovering-from-invalid-state)
for `invalid` recovery steps. `traceary doctor --client claude` surfaces a
`claude-memory-activation` check with the same dry-run / apply remediation
commands.

If you own a direct Anthropic SDK loop, the experimental native memory-tool
backend remains available via
[`anthropic-memory-tool`](./anthropic-memory-tool.md), but that store is
separate from the curated `memories` aggregate.

## Install

1. Install the Traceary CLI first.

```sh
brew tap duck8823/traceary https://github.com/duck8823/traceary
brew install traceary
# or
GO111MODULE=on go install github.com/duck8823/traceary@latest
```

2. Add this repository as a Claude marketplace.

```sh
/plugin marketplace add duck8823/traceary
```

3. Install the Traceary plugin from that marketplace.

```sh
/plugin install traceary
```

Run these commands inside Claude Code. Project/local scoping is controlled by Claude Code during the `/plugin install` flow.

## Update

Headless (user and local scopes). The full `plugin@marketplace` id is required;
`claude plugin update traceary` fails with "Plugin not found" even when
`claude plugin list` shows the short name.

```sh
claude plugin marketplace update traceary-plugins
claude plugin update traceary@traceary-plugins
claude plugin update traceary@traceary-plugins --scope local
```

Restart Claude Code after the update ("Restart to apply changes"). Then:

```sh
traceary doctor --client claude --json
```

Interactive alternative:

```sh
/plugin marketplace update traceary-plugins
/plugin update traceary
```

> **Important**: `brew upgrade traceary` refreshes the CLI binary but **does not touch the Claude plugin cache**. When new Traceary releases add hooks (for example the v0.8 transcript and built-in-tool matcher hooks), you must also run the update above before the newer hooks become active. Resumed sessions may keep running old snapshot hooks until every session is fully restarted; `traceary doctor --client claude` surfaces a `claude-plugin-cache` check when the cached version is behind the marketplace manifest.

## Uninstall

```sh
/plugin uninstall traceary
```

If you no longer need the marketplace at all:

```sh
/plugin marketplace remove traceary-plugins
```

## When the plugin is installed, `hooks install` is not needed

`traceary hooks install --client claude` writes Traceary hooks into a Claude settings file. The plugin installation already delivers the same hooks to Claude Code, so **running `hooks install` on top of the plugin would cause every audit event to be recorded twice**.

- `traceary hooks install --client claude` detects the active plugin (reads `~/.claude/settings.json`'s `enabledPlugins`) and skips with a message; use `--force` if you really want both registrations (for plugin development)
- `traceary doctor --client claude` reports this situation as a `warn` when the plugin is active and settings.json also contains Traceary-managed hooks

## Doctor and smoke test

Primary runtime check:

```sh
traceary doctor --client claude --json
traceary doctor --client claude --fix
traceary doctor --client claude --fix --dry-run
```

`--fix` is intentionally conservative: it can install or upgrade Traceary-managed hooks when the plugin is not active It does not auto-update plugin versions or remove double registrations; those remain guided warnings with the upgrade/removal command in the doctor output.

Local package validation:

```sh
claude plugins validate .claude-plugin/marketplace.json
claude plugins validate integrations/claude-plugin
```

End-to-end smoke test from this repository:

```sh
./scripts/smoke_test_integrations.sh claude
```
