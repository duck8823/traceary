# ホスト hook 対応マトリクス

[English](./host-coverage.md)

このページでは各ホスト AI agent について、Traceary の [ライフサイクルイベント](./lifecycle-events.ja.md) が実際の hook に紐づいているか、ホストが公開しているが Traceary 側で未配線か、そもそもホストが公開していないかを記録する。

凡例:

- `●` 配線済（Traceary パッケージ統合に含まれる）
- `○` ホスト側に hook はあるが Traceary 未配線
- `✕` ホスト自体が公開していない

### ステータスの意味

ステータスはホストの能力ではなく、**Traceary 側の配線状態**を表します。

- **wired** — Traceary のパッケージ統合がこの lifecycle event を今日記録できます。慣例として wired セルは live 検証済みの host contract（payload probe 済み、fixture コミット済み）に裏付けられますが、matrix 自体が表明するのは配線の有無のみです。その host で Traceary DB に現れることが期待できるのは wired のイベントです。Verification 列の `traceary list --kind <event>` で確認できます。
- **available** — ホストはこのイベントの hook や signal を公開していますが、Traceary は（まだ）配線していません。これは記録の保証では**ありません**。その host では該当イベントが Traceary DB に現れません。例: Grok の `SessionEnd`（文書化済みだが probe では未発火）、Kimi の `SessionEnd`（文書化済みで plugin も宣言しているが 0.38.0 の `-p` では dispatch されない）、v0.29.0 以前の Kimi `PreCompact`/`PostCompact`。
- **unsupported** — ホストがこのイベントの利用可能な signal を公開していません（例: Codex/Antigravity の session end。代わりに `traceary session end` または stale GC で終了します）。

機械可読な [host contract](./host-contract.json) との関係: contract で `supported` / `best_effort`（live fixture あり）に分類されるイベントが **wired** セルの根拠になり、ホスト側に signal はあるが Traceary 未配線のイベント（contract では `unavailable` でもホスト側 signal が存在するもの。例: Grok `SessionEnd`）が **available** セルの、ホスト側に利用可能な signal がないイベントが **unsupported** セルの根拠になります。matrix 本体は `application/hostcoverage/matrix.json` にあり、この表はそこから生成されます — 下の生成ブロックは編集しないでください。

**最終確認日: 2026-08-21（Kimi Code 0.38.0 の隔離 `-p` probe（throwaway store、plugin 0.46.0）: `session_started`/`prompt`/`transcript` は記録されたが host が SessionEnd を一度も dispatch しなかったため、Kimi の `session_ended` cell は `available` へ降格。最終 live 観測は 0.27.0。Grok Build 1.0.5 の隔離 `-p`（user-level `~/.grok/hooks/traceary.json`、#2252）で throwaway store に `session_started`/`prompt`/`command_executed`/`transcript` を記録。plugin は listing のみ。compact と SessionEnd は `available`。Gemini CLI v0.46.0 dogfood の `-p` probe（throwaway store）: host アカウントが `IneligibleTierError`（Gemini Code Assist for individuals 提供終了）で拒否され、`session_started`/`session_ended` のみ記録された。配線自体は健全なため Gemini の `prompt` cell は `wired` を維持し ineligible-tier の caveat を付記する。アカウント単位の eligibility は doctor の `gemini-host-eligibility` check が報告する。過去分: Kimi Code 0.27.0 の live hook probe と統合 (#1393)。Grok Build 0.2.101 の未観測 hook 再 probe + 0.2.99 fixture、Antigravity CLI 1.1.1 と現行公式 hook contract。Gemini CLI は 2026-06-10 に 0.43.0 で再確認済み）。** Traceary 統合パッケージのバンプ、もしくは host CLI のリリースで hook surface が変化したときに更新する。

> **v0.21.1 注記:** このマトリクスに掲載されている Gemini CLI の hook カバレッジは**レガシー互換のみ**です。Gemini CLI はレガシーの Google AI エージェントホストであり、後継は Antigravity（`/Applications/Antigravity.app`）です。**v0.21.1 以降、Antigravity はサポート対象の hook client** であり、文書化された公開 hook surface に対する packaged plugin（`integrations/antigravity-plugin/`）を提供します。[Antigravity hooks / plugin ガイド](../integrations/antigravity.ja.md) を参照してください。

## ライフサイクルイベント → ホスト hook マトリクス

<!-- host-coverage-matrix:begin -->
<!-- DO NOT EDIT: generated from application/hostcoverage/matrix.json via `go run ./cmd/repo-tooling docs generate-host-coverage`. -->
| Traceary lifecycle event | Claude Code (`claude-plugin`) | Codex CLI 0.145.0 (`plugins/traceary`) | Gemini CLI (`gemini-extension`) | Antigravity (`antigravity-plugin`) | Kimi Code 0.38.0 (`kimi-plugin`) | Grok Build 1.0.5 | Muse Code 1.0.3 (`muse-plugin`) | 確認方法 |
|---|---|---|---|---|---|---|---|---|
| `session_started` | ● `SessionStart` | ● `SessionStart` | ● `SessionStart` | ● `PreInvocation`（`conversationId` を key にした冪等開始。Antigravity に `SessionStart` はない） | ● `SessionStart`（`source` = startup|resume。resume は同一 session_id で再発火し、冪等に記録） | ● Grok Build 1.0.5 では user-level `~/.grok/hooks/traceary.json` の `SessionStart`（隔離 `-p` throwaway store、2026-08-21、#2252）。native plugin は listing のみ（`hookType=file`）。 | ● `SessionStart` を `traceary hook muse session-start` へ | `traceary list --kind session_started --limit 5` |
| `prompt` | ● `UserPromptSubmit` | ● `UserPromptSubmit` | ● `BeforeAgent` — 配線済みだがアカウント eligibility に依存: `IneligibleTierError` で拒否されるアカウント (Gemini Code Assist for individuals は提供終了) では `-p` が `SessionStart` 直後に中断し prompt は記録されない (2026-08-21 dogfood probe)。ホスト単位の確認は `traceary doctor --client gemini` (`gemini-host-eligibility`) | ● `Stop`（直接の prompt field は無い。`transcriptPath` の最新 `USER_INPUT` / `USER_EXPLICIT` 行から復元） | ● `UserPromptSubmit`（`prompt` の content block 配列をテキスト化） | ● Grok Build 1.0.5 では user-level command hook の `UserPromptSubmit`（隔離 `-p`、2026-08-21、#2252） | ● `UserPromptSubmit` を `traceary hook muse user-prompt-submit` へ | `traceary list --kind prompt --limit 5` |
| `command_executed` | ● `PostToolUse` + `PostToolUseFailure` (Bash, `mcp__.*`, built-in tool matcher) | ● `PostToolUse` | ● `AfterTool` | ● `PreToolUse` + `PostToolUse`（`run_command`。command args は `conversationId + stepIdx` で 2 event をまたいで突き合わせ） | ● `PostToolUse`（`tool_output` 文字列）+ `PostToolUseFailure`（`error` object を平坦化。`PreToolUse` は検証のみで記録しない） | ● Grok Build 1.0.5 では user-level command hook の `PostToolUse`（`true` を実行した隔離 `-p`、2026-08-21、#2252） | ○ `PostToolUse` + `PostToolUseFailure` は integrations/muse-plugin/hooks/hooks.json で宣言済みだが live の tool-dispatch capture probe はない。wired 主張ではない | `traceary list --kind command_executed --limit 5` |
| `transcript` | ● `Stop` | ● `Stop` (`last_assistant_message`) | ● `AfterAgent` | ● `Stop`（`transcriptPath`、best-effort な寛容 JSONL 走査） | ● `Stop`（best-effort: `session_index.jsonl` → session の `wire.jsonl` 最終ターンの `content.part` think/text block） | ● Grok Build 1.0.5 では user-level command hook の `Stop`（隔離 `-p`、2026-08-21、#2252）。`Stop` は turn 境界。 | ○ `Stop` は turn 境界用に登録済み。handler は transcript は記録しない（#2426） | `traceary list --kind transcript --limit 5` |
| `compact_summary` | ● `PostCompact` (+ `PreCompact` marker, `SessionStart matcher=compact` で resume) | ● `PreCompact` + `PostCompact` marker（`trigger` のみ。Codex は圧縮後サマリー本文を公開しない） | ● `PreCompress` (marker のみ — Gemini に post-compress 側 hook はない) | ✕ 文書化された compact hook なし | ● `PreCompact` + `PostCompact`（`trigger` の marker として記録。auto は live 観測済み、manual は未 probe。payload の token 数は保存しない） | ○ `PreCompact`/`PostCompact` は user-level ファイルに入っているが、2026-08-21 の 1.0.5 `-p` probe では compact しなかった | ○ `PreCompact` + `PostCompact` は宣言済み。exec/TUI/resume での dispatch は未観測 | `traceary list --kind compact_summary --limit 5` |
| `session_ended` | ● `SessionEnd` | ✕ host のセッション終了信号なし — Codex `Stop` は応答ごとの turn 境界でありセッション終了ではない (#1170)。終了は `traceary session end` または stale GC 経由 | ● `SessionEnd` | ✕ host のセッション終了信号なし — Antigravity `Stop` は execution 単位の境界でありセッション終了ではない (#1170)。終了は `traceary session end` または stale GC 経由 | ○ `SessionEnd` は文書化済みで plugin も宣言しているが、0.38.0 の隔離 `-p` probe（2026-08-21）では `session_started`/`prompt`/`transcript` は記録されても SessionEnd は dispatch されなかった。最終 live 観測は 0.27.0 | ○ `SessionEnd` は文書化済み。1.0.5 は user-level hook（cmux）へ dispatch するが、Traceary の user ファイルはまだ購読していない | ○ binary の HookEventKind に `SessionEnd` はあるが packaged hooks.json は購読しない。durable な session.end は log event であり hook 証明ではない（#2350 findings §4） | `traceary list --kind session_ended --limit 5` |
| `consolidation_request` | ● `Stop` exit 2 | ● `Stop` exit 2 + `UserPromptSubmit` `additionalContext` | ● `BeforeAgent` `additionalContext` | ● `Stop` `{decision:continue,reason}` | ● `Stop` exit 2 | ○ `Stop` `{decision:block,reason}` 出荷済み。host 受容は未検証（x.ai changelog v0.2.107, 2026-07-20） | ✕ 使える host 信号なし。Stop-exit-2 相当は明示的に unknown（#2350 §4） | `traceary doctor --json` → `consolidation-conversion` check |
<!-- host-coverage-matrix:end -->

> **Antigravity headless `agy --print`:** 現行 CLI は `PreInvocation`、必要に応じて `PreToolUse`/`PostToolUse`、および `transcriptPath` 付き `Stop` を発行します。Traceary は Stop で prompt と transcript を復元します。実行時の欠落は `antigravity-event-coverage` が DB 証拠から検出します。hook event は `client=hook`, `agent=antigravity` で記録されるため、`traceary list --agent antigravity` で確認してください。

> **Codex headless `codex exec`:** Codex CLI 0.145.0 で marker だけを返すローカルプローブを実行し、通常実行と `--ephemeral` の両方で、text 出力と `--json` 出力から `SessionStart`、`UserPromptSubmit`、`Stop` を確認しました。両 mode の安定した final-turn source は `Stop.last_assistant_message` で、ephemeral payload は `transcript_path` を含みません。Traceary は `Stop` の欠落を別 rollout の走査で補いません。実行時の証拠が無い間、`codex-capture` は `final_turn_not_observed` を返します。

> **Grok Build contract（fixture 0.2.99、再 probe 0.2.101 / 2026-07-16）:** sanitized な空 workspace で `SessionStart`、`UserPromptSubmit`、`PreToolUse`、`PostToolUse`、`Stop`、`PreCompact`、`PostCompact` を live capture しました。0.2.101 再 probe でも standalone な `PostToolUseFailure` / `PermissionDenied` / `SessionEnd` は発火せず、missing-file Read は `PostToolUse` 配下の `FileNotFound` でした。subagent 起動は `spawn_subagent` tool と tool audit のみで、`SubagentStart` / `SubagentStop` hook payload も parent/child identity も観測されませんでした。Traceary は未観測 hook を合成しません。field 単位の証拠は [`host-contract.json`](./host-contract.json) にあります。

> **Grok native runtime:** `traceary hooks install --client grok` は `.grok/hooks/traceary.json`（`--global` では `~/.grok/hooks/traceary.json`）へ書き込みます。core と compact event は `client=hook`、`agent=grok` で保存します。`Stop` は turn 境界のままです。subagent capture は parent/child identifier payload を検証するまで利用不可です。

> **Grok Build 1.0.5 probe（2026-08-21、隔離 store）と記録経路（#2252）:** **plugin のみ**導入した headless `grok -p` と短い TUI では Traceary event は **0 件**でした。host が dispatch したのは `~/.grok/hooks/*.json` の command hook だけで、plugin は `hookType=file` / event `(plugin)` の listing でした。1.0.5 の capture は user-level ファイル `~/.grok/hooks/traceary.json`（`traceary hooks install --client grok --global`。`scripts/install-grok-plugin.sh` が導入する）です。plugin が listing のみの間はこのファイルを削除しないでください。Traceary は `session_ended`（および他の event）をプロセス終了から合成しません。user-level ファイル付きの throwaway store `-p` で `session_started`・`prompt`・`command_executed`・`transcript` を記録し、それらの cell は wired です。compact と SessionEnd は `available` のままです。

> **Kimi Code 0.38.0 probe（2026-08-21、隔離 store）:** headless `kimi -p` 実行（使い捨て `TRACEARY_DB_PATH` / `TRACEARY_HOOK_STATE_DIR`、Homebrew Traceary 0.46.0、`SessionEnd` を宣言する packaged plugin）では `session_started`・`prompt`・`transcript` は記録されましたが `session_ended` は**記録されませんでした**。`TRACEARY_HOOK_DEBUG=1` でも session-end / suppressed-error の行はなく、終了コード 0 の後も残存した `kimi-<pid>` hook-state ファイルが session id を保持したままでした — これは host が SessionEnd を発火しなかった証拠であり、closer ではありません。したがって Kimi の `session_ended` cell は `available`（最終 live 観測 0.27.0）とします。plugin は SessionEnd の宣言を維持し、`Stop` は turn 境界のままで、終了しなかった Kimi session は `traceary session end` または stale GC で閉じます。Traceary は `session_ended` をプロセス終了や残存 hook state から合成しません。

> **Gemini CLI v0.46.0 probe（2026-08-21、隔離 store）:** headless `gemini -p "…" --approval-mode plan` 実行（使い捨て `TRACEARY_DB_PATH`、project `.gemini/settings.json` に hook 導入済み）は stderr で `IneligibleTierError`（"no longer supported for Gemini Code Assist for individuals"）に拒否され、`session_started` と `session_ended` のみが記録されました。ineligible なアカウントでは host が `SessionStart` 直後に run を中断するため `BeforeAgent`/`AfterAgent` は一度も実行されません。これは Google アカウント tier 側の拒否であり Traceary の配線不良ではないため、Gemini の `prompt` cell は `wired` のまま ineligible-tier の caveat を付記します。eligible なアカウント（Gemini Code Assist Standard/Enterprise、有償 API キー）では引き続き prompt が capture されます。ホスト単位の状態は `traceary doctor --client gemini` の `gemini-host-eligibility` check（この probe の bounded な再実行）が報告します。Google アカウントの eligibility は Traceary では変更できません。

### トークン usage の取得（2026-08-16 実測、live store）

ライフサイクル hook ではなく、additive な `usage_observations` の経路です。

| Host | Additive 源 | 実測 coverage | 判断 |
|---|---|---|---|
| Codex | `rollout_jsonl` | 連続して取得できている | 維持 |
| Claude | `transcript_calls`（Stop-hook の transcript 走査） | 8/1 以降の Claude session 666 に対し additive 25 行 | extractor は camelCase の `inputTokens`/`outputTokens` も読む。対話 transcript は usage 自体を省略することが多く、その turn は availability-only のまま。bare zero にはせず `report` が excluded/unavailable を開示する（#2018）。 |
| Grok | `headless_stream` のみ | additive 3 行、2026-07-23 以降なし。7/24 以降の Grok session は 287 | Grok `Stop` は per-turn トークンを出さない。`stop_hook` 行は availability-only。additive は headless stream に限る。 |
| Kimi | `main_wire` | 最終行 2026-08-13 は最終 Kimi session と一致 | 回帰ではない。known token の `main_wire` は stop_hook との二重計上を避けるため excluded。 |

#### transcript の読み方（Codex と Claude）

`Stop` ごとに、前回の `Stop` 以降に追記された分だけを読みます。位置は counter と turn の識別子とともにローカルの `usage_source_cursors` table に保存します。transcript の本文と path は保存しません。

- 1 回の `Stop` は、64 MiB または 1,000 sample に達した後の最初の行末で読み取りを止めます。残りはそのセッションの次の `Stop` で読みます。以後 `Stop` が来ないセッションは自動では追いつきません。
- ファイルが縮んだ場合や、先頭または保存位置の直前の内容が変わった場合は、最初から読み直します。記録済みの sample は二重に数えず、最初に記録した値を残します。
- 書きかけの最終行は次の `Stop` に回します。
- 8 MiB を超える行や、この版で解釈できない行があると、その transcript は blocked になります。位置はその行の手前に留まり、それ以降の usage は記録されません。ただし Codex の rollout では、JSON でない行は読み飛ばします。
- `traceary doctor` の `usage-capture` は、過去 7 日のうち未読または blocked のセッションを表示します。
- 以前の版でファイル全体の上限を超えて dead-letter になった hook spool は、再投入の対象です。

### Traceary 未配線のホスト hook

上のライフサイクルマトリクスに既出の hook はここでは省略している。

| Host | Hook | 状態 | 備考 |
|---|---|---|---|
| Claude Code | `SubagentStart` (`PreToolUse matcher=Task\|Agent`) | ● 配線済（subagent 補足、lifecycle event ではない） | `note` body marker として記録 |
| Claude Code | `SubagentStop` | ● 配線済（subagent 補足） | 同上 |
| Claude Code | `Notification`, `PreToolUse` (他 matcher), `StopFailure`, `UserPromptExpansion`, `PermissionRequest`, `PermissionDenied`, `PostToolBatch`, `TaskCreated`, `TaskCompleted`, `TeammateIdle`, `InstructionsLoaded`, `ConfigChange`, `CwdChanged`, `FileChanged`, `WorktreeCreate`, `WorktreeRemove`, `Elicitation`, `ElicitationResult` | ○ 利用可 | 現行パッケージでは未配線 |
| Codex CLI | `SubagentStart`, `SubagentStop` | ● 配線済（child session capture） | `agent_id` で対応付け、`agent_type` を child agent 名に使用 |
| Codex CLI | `PreToolUse`, `PermissionRequest` | ○ 利用可 | 未配線 |
| Gemini CLI | `BeforeTool`, `BeforeToolSelection`, `BeforeModel`, `AfterModel`, `Notification` | ○ 利用可 | 未配線 |
| Antigravity | `run_command` 以外の tool に対する `PreToolUse` | ○ 利用可 | audit 対象は `run_command` のみ |
| Grok Build | `PostToolUseFailure`, `PermissionDenied`, `SessionEnd`, `StopFailure` | ○ 文書化済み、0.2.99 および再 probe 0.2.101 でも live 未確認 | live payload を確認するまで Traceary では利用不可。missing-file と tool denial は現状 `PostToolUse` で到達 |
| Grok Build | `SubagentStart`, `SubagentStop` | ○ 文書化済み、0.2.101 で live 未発火 | 利用不可。spawn は `spawn_subagent` tool audit のみで parent/child hook payload なし（#1299） |
| Grok Build | `Notification` | ○ 文書化済み、未検証 | Traceary lifecycle event への対応付けがなく、利用不可 |

## ホスト別参照

- Claude Code: https://code.claude.com/docs/en/hooks · パッケージ config: [`integrations/claude-plugin/hooks/hooks.json`](../../integrations/claude-plugin/hooks/hooks.json)
- Codex CLI: Codex CLI 0.145.0 の公式 hook reference（`SessionStart`, `SubagentStart`, `PreToolUse`, `PermissionRequest`, `PostToolUse`, `PreCompact`, `PostCompact`, `UserPromptSubmit`, `SubagentStop`, `Stop`）。 パッケージ config: [`plugins/traceary/hooks.json`](../../plugins/traceary/hooks.json)
- Gemini CLI: ローカルインストール同梱の hooks reference (`/opt/homebrew/Cellar/gemini-cli/0.43.0/libexec/lib/node_modules/@google/gemini-cli/bundle/docs/hooks/reference.md`。文書化された hook surface に post-compress event はなく、`PreCompress` は compression 前に非同期で発火する advisory-only hook). パッケージ config: [`integrations/gemini-extension/hooks/hooks.json`](../../integrations/gemini-extension/hooks/hooks.json)
- Antigravity: 公開 hook surface は https://www.antigravity.google/docs/hooks および https://antigravity.google/assets/docs/editor/ide-hooks.md、plugin packaging は https://antigravity.google/assets/docs/cli/cli-plugins.md に文書化（2026-06-20 JST 確認）。パッケージ config: [`integrations/antigravity-plugin/hooks.json`](../../integrations/antigravity-plugin/hooks.json)
- Grok Build: 公式 hook surface は https://docs.x.ai/build/features/hooks（最終更新 2026-07-02）。0.2.99 の live payload contract は [`host-contract.json`](./host-contract.json)、sanitized fixture は [`presentation/cli/testdata/grok_hooks/v0.2.99`](../../presentation/cli/testdata/grok_hooks/v0.2.99/) を参照

## 更新方法

上のライフサイクルマトリクス表は機械可読な正本
[`application/hostcoverage/matrix.json`](../../application/hostcoverage/matrix.json)
から生成されます。doctor の host-capability / event-coverage 期待値も同じ embedded matrix を読みます。

更新手順:

1. 確認したい host CLI をバンプ／再インストール。
2. `application/hostcoverage/matrix.json` を更新（status、日英 summary、`last_verified`）。
3. `go run ./cmd/repo-tooling docs generate-host-coverage` で marker 付き表セクションを再生成。
4. `●` セルごとに「確認方法」コマンドを実行し、`~/.config/traceary/traceary.db` に新しい行があることを確認。
5. `go run ./cmd/repo-tooling docs verify-host-coverage` を実行（CI でも強制）。

`/schedule` 経由の日次 drift check は #814 で配線する。
