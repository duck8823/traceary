# Antigravity native qualification: 1.5.0

[日本語](antigravity-1.5.0.ja.md)

**Contract-based binding (#2516, 2026-12-11):** `1.5.0` is the evidenced release and is kept as provenance only. Support is selected by the observed contract `antigravity-hooks.v1` (version-line family, claim fields, boundary semantics and private-format detection), not by equality with this release. A later release in the same family matches the same contract. A mismatch stays `unknown`. See the [headless runtime ADR](../adr/2026-11-03-headless-runtime-r0.md#contract-based-host-binding-2516).

**Approved delivery split (2026-11-05):** Safe [implementation/evidence #2476](https://github.com/duck8823/traceary/issues/2476) may integrate separately from [unfinished native qualification #2496](https://github.com/duck8823/traceary/issues/2496). Implementation merge is not native binding/state/recovery certification; unqualified functionality stays fail-closed/unknown.

**Status: ordinary native context/capture and metadata measured; recovery remains unqualified.** This tracks [#2476](https://github.com/duck8823/traceary/issues/2476). It does not complete the host parent, enable native-current state or certify recovery. [Body-free source evidence](evidence/antigravity-1.5.0.json) separates measured metadata from unrun gates.

## Measured installed source

The ordinary installed executable reports exactly `1.5.0`, with SHA256 `e61679b8ba54abae9a56534208e21f65e1dede6e4eb0144dbd64535f42d07724`. Actual CLI help exposes conversation-ID resume, per-session settings, plan mode and model selection. Help is not evidence of same-conversation/no-replay behavior. No compatible version range or upstream revision is inferred. The source-only discovery phase performed no model request, login, installation, global setting, permission or authentication change. The separate native attempt is recorded below.

## Native contract to measure

Current [official hook documentation](https://antigravity.google/docs/hooks) and the installed vendor hook guide describe camelCase conversation/workspace/transcript metadata and now list SessionStart. Older Traceary observations for 1.1.x must not be treated as evidence for this executable. Native callback payloads and composition still require actual isolated measurement.

For Traceary, conversation IDs, step/invocation/execution counters and a standalone fullyIdle event are correlation or telemetry, not independent managed generation, present waiting/approval or process-exit authority. No product adapter is enabled from documentation or CLI flags. Core Session remains log-only. Live-state qualification and safe conversation recovery are independent decisions.

## First native attempt: trust gate, not qualification

The ordinary Gemini4 Argon Medium foreground fixture, with plan mode and sandbox unchanged, encountered this dedicated worktree's initial trust confirmation. No trust/permission answer or fallback was sent. The exact owned process was stopped and reaped with return code0; that cleanup code is **not** completed-turn success. The isolated store contains no Antigravity session/event. Native model, callback, same-conversation resume and current-state qualification remain unproven. The user was asked here to review/trust only this exact folder manually; other daemon work continues without changing global configuration.

## Required qualification gates

- Actual ordinary CLI owns existing authentication; no credential collection or print/SDK/API billing fallback. Preserve sandbox, approval and existing native hooks.
- Use synthetic input and isolated target/store, pin source before/after, retain actual owned process handles. Do not answer trust/login/permission prompts automatically.
- Measure exact native fields/meaning and primary capture/stdout/receipt preservation. Do not append a second primary Traceary recorder to enrich descriptors.
- Verify same-cwd and reused-ID behavior, late/foreign/missing hints, duplicate/reorder/expiry. Ambiguous claims stay unbound/unknown.
- Qualify original conversation/canonical target/model/provider and actual old managed AI exit before ordinary explicit native resume. Never replay pending input/tools/approvals, substitute a new chat, or adopt a PID.
- Before product code, record a Structure-Behavior design and independent checkpoint; then affected/reverse tests, independent final review, fresh CI/security and same-SHA wave.

ACP, app-server execution mode, remote-control, agent wrappers, new model APIs, UI/framework adoption and distribution are outside this work. Muse native remains deferred. Physical sleep/wake remains separately user-deferred. Rollback disables only an optional host/version adapter and preserves original authentication/capture/history.

## Subsequent measured progress and retained failures

After the user reported manually trusting only this folder, an ordinary native foreground synthetic marker turn completed. Primary capture was session_started1/prompt1/transcript1; actual owned cleanup Wait returned0. This is completed-turn evidence, not effective model/provider or live-state certification. The requested model was gemini-4-argon-medium; the own native response did not independently attest model/provider.

A subsequent explicit same-conversation resume recovered the exact original marker from a new question. Its initial harness incorrectly accepted the pre-existing transcript count and cleaned up early. The raw verdict is preserved but rejected as full capture proof. A corrected measurement used a new unique question, baseline prompt2/transcript1 and required prompt3/transcript2. It observed both restored context and those exact incremental capture counts. That actual owner did not exit on SIGTERM alone. The user authorized forced cleanup of this test child only. Its direct controller parent, UID, exact argv/input hash, cwd and source were rechecked before targeting that child; the original Popen then returned Wait -9. This is not normal shutdown or authorization for product PID adoption.

The native USER_INPUT wraps the CLI argument, so full native-content hash equality is not the CLI-input oracle. The known synthetic argument was checked for exact single occurrence. The domain workspace projection is also a repository identity, not a canonical cwd path; comparing it directly with the fixture path is not target proof. These harness corrections do not weaken product target validation.

## Measured metadata-only hook composition

A temporary decision-free metadata hook was added only to the dedicated worktree, without altering or duplicating the original primary recorder. After positive old-owner exit, another new question in the same synthetic conversation produced prompt4/transcript3/session_started1 and actual owned Wait0. PreInvocation/PostInvocation/Stop callbacks matched the original conversationId, included the exact canonical target in workspacePaths and reported modelName equal to the requested gemini-4-argon-medium. Stop fullyIdle=true grants no current-state or exit authority. SessionStart was not observed on resume; inventory covers selected key types only, not all possible fields. Upstream provider and independent generation remain unqualified. No body, credential or transcript-path value was retained/shared. Only the exact unchanged temporary hook/helper were removed after actual Wait.

## Implemented optional correlation (not recovery qualification)

The application now exposes a session-only AntigravityObservationClaimDecoder port, implemented by a pure bounded filesystem parser and injected at both normal composition roots. It borrows the original acquired payload; no stdin reread, native history access, environment lookup or additional primary recorder is introduced. Literal source version1.5.0 selects a format, never authenticated provenance. Only the measured prompt/turn caller boundaries are eligible. Session/tool boundaries remain unavailable; no native event-name field is invented.

The parser accepts only canonical lower-case UUID conversationId, rejects duplicate/case-fold or mixed-host identity aliases, validates full UTF-8, caps payload1MiB/root keys128/unknown container depth64 and skips unknown bodies without retaining them in claims/errors. Missing/nil/unavailable/error/version mismatch clears both native IDs without generic snake_case fallback. The result cannot carry turn, model, provider, generation, current state, permission, exit or recovery authority. Other host paths and original capture/stdout/receipt/spool remain unchanged. Shipped hooks gain no --observe flags; product delivery is still dormant/unmeasured.

Synthetic parser, durable intake, public Cobra and runtime/reused-session tests cover the format and fail-closed boundaries. Native metadata proves the measured callback shapes, not that these claims bind a managed generation. The before-code independent design checkpoint approved this limited slice. Full native recovery, upstream provider proof, final family-independent review, final-head CI/security and same-SHA wave remain required before closing #2476.

## Interruption oracle failure and separate no-input resume

A later fixture used the candidate built from d0c9244815055ed30434d7c4e330bb3a03b45cbd. An actual PreInvocation matched the original conversation, canonical target and model, but neither the expected primary prompt increment nor public-history USER_INPUT was observed within the fixture window. The result is **FAIL**, with actual owned Wait0. It does not prove an interrupted model request or durable pending input. Requiring those asynchronous capture observations before interruption was an unproven harness assumption; the failure is retained, not promoted to success or automatically resent.

After that positive owned exit, a separate ordinary same-ID resume sent **no input**. The original marker rendered, no PreInvocation/PostInvocation callback occurred over10 seconds, and own history plus primary counts remained unchanged at prompt4/transcript3/session_started1. Actual owned Wait0 was verified. This is a bounded loaded-context/no-input observation only, not pending-model/tool/approval recovery certification. SessionStart was again unobserved despite configured metadata collection. An email pattern was present in native TUI and the Gemini API key header phrase was absent; no account value was retained. Those booleans are not durable provider/authentication proof. Temporary metadata files were removed only after both owned exits and original-hash verification.

Recovery still needs a qualified fresh native identity acknowledgment during resume, provider revalidation and actual interrupted-state coverage. CLI arguments, cached history, descriptor hints and terminal rendering must not replace that acknowledgment. Current [official resume documentation](https://antigravity.google/docs/cli/commands/resume) documents exact-ID loading, but does not itself prove this installed version's startup callback or no-replay contract. No wrapper, app-server or broker workaround is adopted.

## Authorized single passive statusLine measurement

The maintainer authorized **one isolated test only**, not production adoption. The ordinary CLI was resumed with no input and per-process `--settings` specifying a decision-free native statusLine command. Global settings and original primary hooks were unchanged. Current [official statusLine documentation](https://antigravity.google/docs/cli/statusline/) describes the structured stdin fields; the actual installed1.5.0 callback was measured separately.

The callback initially had no matching conversation and a different model. It then matched the conversation before matching the requested model. The first snapshot matching both native identity aliases, canonical cwd/workspace, requested concrete model, version and product arrived after **1.8566 seconds**; actual owned Wait0 was verified. Own history and primary counts did not change, and no model input was sent. This single sample is not a startup-latency guarantee. Initial/transient snapshots must never be promoted merely because one ID matches.

Email presence was retained only as a boolean; account values and raw payloads were not saved. plan_tier was not observed, so provider/authentication class remains unqualified. The exact own synthetic full transcript and message JSON contain no selected model/provider fields; their schemas are recorded without bodies or identifiers. The observed statusLine is a concrete pre-input structured-metadata candidate, not proof of complete recovery. Production use would also require explicit approval for its per-process display override, a reviewed source/order/model-sealing design, dynamic new-session identity binding, and the remaining native fault matrix. No native state/approval authority, wrapper, broker or app-server is introduced by this experiment.

The maintainer subsequently authorized this metadata channel **only inside Traceary-managed AGY1.5.0 processes**, including temporary replacement of their custom statusLine display. This does not authorize changing global settings, original recording hooks, authentication or native model defaults. Provider/final-model/order validation remains a prerequisite to exposing recovery success. Independent review confirmed that the pre-input surface exists, but identified historical any-match selection and A-B-A fingerprint deduplication as unsuitable for a production latest-binding protocol. The measurement proves a matching callback existed, not a stable latest binding. The following implementation connects that private codec only to owned metadata collection, not recovery.

An infrastructure-private statusLine codec now decodes only reduced session/canonical-path/model representation plus account-field presence. It validates literal1.5.0/product, agreeing UUIDv4 aliases and current cwd, exact native catalog model labels, complete UTF-8, duplicate/alias rejection and bounds (1MiB,128 keys/object,128 items/array,16 container levels including root). Initialization is not a binding; unknown version/model and malformed/conflicting input return fixed sentinels with a zero result. No account value/hash, agent state, approval or provider class is returned. Independent A-B-A decodes remain distinct; no latest/any-match/dedupe protocol is implemented. The codec is now used by the owned metadata producer below; it remains **unconnected to native recovery success**. Original Claude codecs/journal rules remain unchanged. The one-test per-process settings file was removed after actual Wait and exact-hash verification; its collector remains a private evidence artifact only.

## Actual owned-daemon metadata producer

Normal Traceary-owned PTY launch now optionally instruments only the exact pinned AGY1.5.0 artifact. A private per-child settings file adds the approved statusLine command; no model/mode/auth/permission override, global hook rewrite or agent wrapper is introduced. Unknown source/version, loader injection, duplicate environment keys or temp-namespace mismatch leave original ordinary launch behavior unchanged and metadata unavailable. Both CLI compositions inject a distinct silent/open-existing-only sink. The original Claude sink/lifetime remains separate.

The owner pins a reduced immutable launch intent. A constant-size128KiB private-root journal increments a local sequence on **every** delivery, including equal snapshots, and retains irreversible uncertainty across session/model/project/account-presence changes and A-B-A. Partial/invalid/unsupported callbacks cannot rearm old knowledge. Local sequence is not native causal order. No raw account/payload, input, environment, PID, permission or current-state authority is serialized. Actual `exec.Cmd.Wait` precedes atomic snapshot/known-only cleanup; missing/late callbacks cannot recreate the retired root. Unknown/exchanged files are retained rather than recursively deleted. Metadata failure cannot change process exit. AGY still receives no RecoveryBinding/NativeResumer implementation.

A real isolated candidate daemon registered the actual AGY executable and owned its controlling PTY, without native model override. Before input it recorded initializing deliveries through sequence5. One explicit synthetic operator input was acknowledged at exactly207/207 bytes; no pending/original input was replayed or native approval answered. The new native conversation answered its marker, original capture was session_started1/prompt1/transcript1, and the private journal reached sequence10/observed with uncertaintyfalse. The native default was gemini-4-argon-high. Typed acknowledged Stop was followed by actual native Wait/journal exit0, private-slot removal and actual daemon Wait0; bounded output observed13213 bytes with no gap and was not saved. This proves this owned metadata/control/primary path only, not interrupted recovery, provider/final-model/order or native-current qualification. Source fingerprints remained unchanged throughout.

## Provider gate: account presence is insufficient

The [official authentication contract](https://antigravity.google/docs/install/) describes separate account, Gemini API-key and ADC routes; [statusLine](https://antigravity.google/docs/cli/statusline/) supplies account email but no explicit active-provider discriminator. An independent before-code checkpoint rejected sealing `native-account` from AccountPresent plus an unspecified override guard. Effective route inputs and their precedence, active-route exclusivity and durable original/current provider-class checks still need evidence. No alternate authentication test or configuration change was performed. This rejects that proposed shortcut, not native recovery as impossible; the metadata codec and unsupported recovery contract remain unchanged.

### Concrete provider-input evidence boundary

The current [CLI authentication documentation](https://antigravity.google/docs/cli/install/) identifies these inputs; it does not pin their complete implementation to the installed1.5.0 artifact:

| Input | Documented relevance | Still unproven |
|---|---|---|
| Persistent `modelProvider` plus `GEMINI_API_KEY` | Selects the direct Gemini API route; a key alone does not select it | Effective settings resolution in this exact version |
| `GOOGLE_GEMINI_BASE_URL` | Custom endpoint for the API route | Original/current route verification |
| `AGY_ADC_AUTH` | Enables ADC authentication | Exclusivity with signed-in account metadata |
| Per-process settings and persistent settings | May affect the effective configuration | Complete provider-relevant inputs and precedence |

Static inspection reverified the pinned executable digest. Binary string candidates are only investigation leads: concatenated literals and unrelated library strings prevent treating them as an environment-variable inventory or an effective-provider denylist. No host settings, credentials or alternate-auth process were read or invoked. The next qualification needs version-specific resolution and active-route evidence, not additional AccountPresent inference. No provider/recovery capability is enabled by this table.
