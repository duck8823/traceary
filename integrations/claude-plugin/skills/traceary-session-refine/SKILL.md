---
name: traceary-session-refine
description: Use when Traceary asks for a session refinement (consolidation threshold), or when the user asks to summarize/refine the current session so event bodies can later be discarded. Trigger phrases — "session refine", "refine this session", "session summary", "write a refinement", "セッション要約", "refinement を書いて". Do not use for durable L3 memory facts (that is traceary-memory-remember) or inbox review.
version: 1.3.0
---

# Traceary session refine

Use this skill to write an **agent-authored session refinement** (L2 summary).
Traceary stores the text you hand it; it never composes the summary itself.
A body is discardable only once a refinement covers it, so this skill is the
record pillar's write path.

## What the summary must contain

Required:

1. **Motivation** — why this work was undertaken.
2. **The change** — what was actually changed.

Optional, when there is room:

3. **How it went** — the course of events, including approaches tried and rejected.

A summary that answers 1 and 2 is worth keeping. A list of what happened without
saying why is not — that is what the mechanical fallback already produces for free.

## Workflow

1. **Identify the session**. Prefer the session id from the hook nudge
   (`[Traceary] Session <id> …`). If that line is absent, run a bounded
   `traceary context --limit 1` (or the session-history Discovery `list`
   query) and take the session id. Do not resolve the session from a
   session-listing command.

2. **Discover coverage and prior summary**. When the request came from a hook,
   its `covers-to` is the coverage and what you already know of this session is
   the material: skip discovery. Otherwise use staged reads from
   `traceary-session-history` (list → context → show) to learn the latest event
   that should be covered and whether a previous refinement already exists.
   When the consolidation message includes a previous summary and
   `covers_to=…`, treat that text as the base to **merge**, not a blank slate.

3. **Pick `--covers-to`**. Choose the latest event id this summary honestly
   covers. Do not claim coverage past events you did not read. Replaying the
   same covers-to range is a no-op.

4. **Compose the summary** with Motivation and The change first. Add How it
   went only if it still fits. When merging, keep durable facts from the prior
   summary and fold in new work since the previous `covers_to`.

5. **Store the refinement**:

   ```sh
   traceary session refine <session-id> \
     --covers-to <event-id> \
     --summary "<Motivation + The change; optional How it went>" \
     --produced-by agent
   ```

   Add `--keywords` when short search terms help later retrieval. Use `--json`
   when you need the outcome / generation fields. When there are facts worth
   asking about, add them to this same command (next section): a second run for
   the same covers-to range is a no-op and asks nothing.

6. **Confirm to the operator** that the refinement was stored (or was a no-op
   for an unchanged covers-to range).

## Ask whether to remember a fact

A refinement is also the moment to ask the user, once, whether to keep a fact for
later sessions. Most refinements have none; then skip this section.

1. **Pick at most three facts** that will still matter in another session: a
   decision and its reason, a constraint, a preference, a lesson. Write each as
   one self-contained sentence of at most 200 characters. Leave out progress,
   anything the code or its history already shows, anything your instruction and
   memory files already say, and anything secret.
2. **Check that it is new.** For each fact, run
   `traceary memory search "<key term>" --limit 5`, which covers Traceary memories, and
   `traceary search "<key term>" --limit 5`, which covers session summaries and other hosts' memory.
   Drop it when a memory or an `Asked to remember:` line already says the same,
   even in other words.
3. **Pass each one with `--ask "<fact>"`** on the `session refine` command. The
   command prints the facts you may ask about. It prints none when they were
   settled before or when nobody can answer.
4. **Ask once, at the end of your reply**, about the printed facts only, in the
   user's language. Ask in plain text and do not wait or hold up other work.
5. **After a clear yes**, store that fact with `traceary-memory-remember`
   (`memory store propose --user-confirmed`). After a no, another topic or no
   answer, store nothing and do not ask again.

Never use `--ask` in a subagent, or in a headless or scheduled run. Traceary
detects this only for some hosts.

## Guardrails

- **Required content only is mandatory.** Motivation and The change must be present; How it went is optional.
- **Merge, do not rewrite.** When a previous summary is supplied, extend it rather than discarding earlier motivation/change.
- **No durable L3 memory here.** Explicit "remember that …" facts and confirmed facts go to `traceary-memory-remember`.
- **Leave the `Asked to remember:` lines alone.** Traceary writes and keeps them at the end of the summary. Do not write them yourself, and do not treat them as facts: they only say that a question was asked.
- **No secrets.** Do not put secret-shaped values into `--summary` or `--keywords`.
- **Do not invent coverage.** If you cannot name a real `--covers-to` event id, stop and re-run Discovery instead of guessing.

## Codex: show the request first

Codex asks a reviewer to approve the write, and that reviewer cannot see hook
text. It sees what your commands print, so show it the request before you store.

1. Run `traceary session refine <session-id> --show-request` inside the sandbox.
   It only reads and needs no approval.
2. If it prints an open request, summarize the session up to that `covers-to`
   event and run the printed `session refine` command. Mention later work only
   as not covered yet, or leave it for the next refinement.
3. If it prints no open request, store nothing for the hook.
4. Do not run other Traceary reads for this. They need an approval of their own.
   When a memory check for `--ask` is declined, leave `--ask` out.
5. If the write is declined, do not retry or work around it. Say so in one
   sentence and continue with the user's task.

## Codex prompt-only delivery

When a bounded Codex prompt requests consolidation, preserve the primary task artifact and run the refinement as maintenance. Do not copy the ordinary prompt or transcript into the summary. The request may refer to a prior summary only when performing an actual merge.
