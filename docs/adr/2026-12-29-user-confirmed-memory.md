# User-confirmed memory

Status: accepted for v0.55.0 (#2583). [日本語](2026-12-29-user-confirmed-memory.ja.md)

## Context

Automatic extraction is off by default (#2581). An explicit "remember this" only creates a candidate, and candidates of that kind were not being accepted. Facts worth keeping need another way in that does not depend on a later review.

When the agent writes a session refinement, it may ask the user once whether to remember up to three facts. A yes stores them as accepted. No, or no answer, stores nothing, and the same fact is not asked again.

## Decisions

### 1. The question is prepared by `session refine --ask`

`traceary session refine ... --ask "<fact>"` takes at most three facts, each one line of at most 200 characters. The command stores the refinement and prints only the facts that may be asked. The agent asks about exactly those, once, at the end of its reply. With `--json` they are in `ask`, which is absent when there are none.

- Nothing to ask is printed when the refinement was not stored. A replay of the same `--covers-to` is such a case, so the agent passes `--ask` on its first run.
- An update that only advances coverage asks nothing.
- An invalid `--ask` (more than three, empty, too long) fails the command before anything is stored.

There is no new hook, schedule or request. The refinement request keeps its current thresholds and cadence.

### 2. "Do not ask again" lives inside the refinement

Each fact that is printed is also written as one line at the end of the stored refinement:

```text
Asked to remember: <fact>
```

- It is written before the question is asked, so no answer and no are handled the same way.
- Traceary carries these lines forward when a later refinement of the session replaces the text, even if the agent left them out. This happens where the refinement is written, so it covers every writer, and it is decided again after a concurrent write. The latest 20 are kept.
- A fact is dropped from the question when, ignoring case, spacing and final punctuation, it equals a line already asked in the same workspace, or an accepted or rejected memory. Workspace memories count for their own workspace; agent and session-family memories count everywhere.
- Rewording defeats an exact comparison. The skill therefore tells the agent to search for the key term first; `traceary search` covers refinements and memories.

The lines are records, not part of the summary. Traceary removes them from the previous summary it hands back to the agent and from the essentials given to a new session. The full refinement and `traceary search` show them, with the prefix.

A refinement is one row per session and is replaced in place, so this adds no row, table or index. The worst case is 20 short lines per session. A rejected memory row per question was considered and dropped: it adds rows and stores something after a no.

### 3. A confirmed fact is stored by `memory store propose --user-confirmed`

- The memory is saved as `accepted`, confidence `verified`, source `remember-intent`. Evidence with the current session is required.
- The command refuses when that session is not recorded, is a subagent session or is unattended (decision 4). The agent can then store a candidate without the flag.
- `remember-intent` already means that the user asked for it. Together with `accepted` it says that the user confirmed the fact. A new source value would make older versions fail to read the row.
- When the same fact, compared as in decision 2, is already accepted in that scope, the existing memory is returned. When it is waiting as a candidate, that candidate is accepted with confidence `verified` and the session evidence, and keeps its source. Neither adds a row.
- A hidden extracted candidate is not reused, because lists leave it out. A fact that was rejected before is stored as a new memory, because the user has now asked for it.
- Without the flag, `propose` still creates a candidate.

The agent may use the flag only after a clear yes to that exact fact, or an explicit "remember this" from the user. Anything else the agent infers stays a candidate at most.

### 4. Nobody to answer means no question

`--ask` prints nothing to ask, and records nothing as asked, when the run is unattended:

- the session is a recorded subagent session;
- `CLAUDE_CODE_ENTRYPOINT` starts with `sdk` (`claude -p` and the Agent SDK);
- the Codex rollout of the session says `source: exec` or a subagent source. The session named by `CODEX_THREAD_ID`, which runs the command, is checked too, so a headless Codex run cannot confirm by naming an attended session.

These are host details, not documented contracts. An unknown value counts as attended, and the skill repeats the rule for the other hosts, where Traceary has no signal.

### 5. Facts the host already keeps

The agent already has its host's instruction and memory files in context. The skill tells it not to ask about anything stated there. Traceary does not read those files for this check. Once #2580 lands, the search in decision 2 covers them too.

## Limits

- The no-repeat rule is exact for the same wording and best effort for a reworded fact. A question older than the latest 20 of its session can come back.
- A fact counts as asked once it is printed. If the turn ends before the agent asks, the question is lost.
- A Claude Code subagent that refines with its parent's session ID looks like the parent. Only the skill's rule covers it. The same is true when it names another attended session as evidence.
- A process started from an unattended run inherits its environment, so it also counts as unattended.
- The command cannot prove that the user said yes. As with every agent-written record, the rule is stated in the skill, and the source and session evidence make it possible to check later.

## Checks

- Tests: accepted storage, duplicate and candidate reuse, the limit of three, carry-forward, no repeat in the same and in another session, unattended runs.
- Live in Claude Code and Codex with a throwaway store: yes, no, no answer, subagent, headless.
