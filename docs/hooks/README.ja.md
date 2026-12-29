# Hooks ガイド

[English](./README.md)

> 2026-09-27 の採否と最新 host 仕様は [ライフサイクル監査](lifecycle-audit.ja.md) を参照してください。過去の live evidence は更新した runtime subscription の実機検証を意味しません。

Traceary は、Claude Code / Codex CLI / Gemini CLI から送られる hook イベントを、隠しサブコマンド `traceary hook ...` で受け取って session 境界、command audit、compact summary、prompt を記録します。

生成される hook 設定と配布済みの host package は、この Go runtime entrypoint を直接呼ぶ前提です。`scripts/hooks/` 配下の shell script は、配布物や既存環境との互換性を保つための薄いラッパーとして残していますが、主 runtime 実装ではありません。

生成済みの hook 設定は、対応しているクライアント設定ファイルであれば既存 JSON にマージして追加できます。既定では、既存設定を破壊的に置き換えません。

host ごとのネイティブ連携パッケージを使いたい場合は、まず [ネイティブ連携ガイド](../integrations/README.ja.md) を参照してください。

> **v0.21 — Gemini CLI → Antigravity 移行通知**: Gemini CLI は現在 **レガシー互換パス** として位置付けています。既存の Gemini CLI hook 設定はそのまま動作します。後継の Antigravity は v0.21.1 から Traceary のサポート対象 hook クライアントです（v0.21.0 は capability 診断のみ）。`traceary hooks install --client antigravity` で `hooks.json` を配線し、セッション開始とツール監査を記録します。`Stop` が読み取り可能な `transcriptPath` を渡す場合は、最終 turn の prompt / transcript event も記録します。現行の headless `agy --print` はこの `Stop` payload を発行します。最新状況は [Antigravity hooks / plugin ガイド](../integrations/antigravity.ja.md) を参照してください。

## 含まれるファイル

- `scripts/hooks/*.sh`: **canonical** な互換ラッパー（`traceary hook ...` へ委譲）
- `examples/hooks/claude.settings.json`: Claude Code の設定例
- `examples/hooks/codex.hooks.json`: Codex CLI の設定例
- `examples/hooks/gemini.settings.json`: Gemini CLI の設定例
- `integrations/` と `plugins/` の配布パッケージには、bundle 形式の都合で必要な wrapper copy も含まれます

編集は `scripts/hooks/` のみ行い、続けて `go run ./cmd/repo-tooling integrations sync-hooks` を実行して Claude / Codex / Gemini / Grok パッケージのコピーをバイト一致に保ちます。コピーがドリフトすると `integrations verify`（CI）が失敗します。

新しく生成する hook 設定では、`~/.config/traceary/hook-scripts` へ portable script をインストールしません。新しい runtime 経路を使うには、hook 設定を再生成するか、配布済み integration package を使ってください。

## 前提条件

- `traceary` が `PATH` にある、または `--traceary-bin` / `TRACEARY_BIN` で使いたいバイナリを指定している
- `git` は任意です。使える場合は `remote.origin.url` を優先し、無いときはローカル Git worktree のルートを使い、それも無理な場合だけ hook の `cwd` にフォールバックします
- `bash` が必要なのは packaged compatibility wrapper を使う経路だけです
- 現在の hook 例は shell ベースの client を前提にしているため、Unix 系環境を想定しています
- Windows の PowerShell / `cmd.exe` 向け hook 実行はまだ正式対応していません。Windows で使う場合は、WSL などの POSIX 互換環境を利用してください
- generated hooks は、対象 client が外部 command 実行と、以下で説明する JSON payload / stdin の受け渡しに対応している前提です

## 共通環境変数

- `TRACEARY_BIN`: `traceary` バイナリの絶対パス。`PATH` に依存しないときに使います
- `TRACEARY_DB_PATH`: 既定の `~/.config/traceary/traceary.db` ではなく、明示した SQLite パスを使いたいときに指定します
- `TRACEARY_WORKSPACE`: 明示的な work-context 文字列。自動判定を上書きしたいときに使います
- `TRACEARY_HOOK_STATE_DIR`: 一時 session state の保存先を上書きします
- `TRACEARY_HOOK_STATE_KEY`: 既定の `PPID` ベース key が合わないときに、process ごとの state key を上書きします
- `TRACEARY_HOOK_DEBUG`: hook runtime のエラーは引き続き握りつぶしますが、抑止した error を stderr に出したいときに使います

## クライアントごとの差分

| Client | Settings file | Session start | Session end | Audit hook | 起床注入 (#1684) | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| Claude Code | `.claude/settings.json` or `~/.claude/settings.json` | `SessionStart` | `SessionEnd` | `PostToolUse` + `PostToolUseFailure` with `matcher: "Bash"` / `matcher: "mcp__.*"` / 組み込み tool matcher (`Read\|NotebookRead\|Edit\|MultiEdit\|Write\|NotebookEdit\|Grep\|Glob\|Agent\|Task\|TodoWrite\|WebFetch\|WebSearch\|ExitPlanMode`) | `SessionStart` stdout（完成済み要約のみ） | 現行 Anthropic docs では `Stop` は session-end hook ではなく per-response hook と定義されています |
| Codex CLI (`codex-cli 0.144.1`) | `~/.codex/hooks.json` | `SessionStart` | なし (`traceary session end` / stale GC) | `PostToolUse` | `SessionStart` stdout（完成済み要約のみ） | Codex CLI 0.144.1 では `SubagentStart` / `SubagentStop` と `PreCompact` / `PostCompact` も利用できる。`SessionEnd` はなく、`Stop` は assistant 応答ごとに発火するため、Traceary は turn 境界の transcript として扱い session 終了とはしません (#1170) |
| Gemini CLI (`gemini-cli 0.36.0`) *（レガシー互換）* | `.gemini/settings.json` or `~/.gemini/settings.json` | `SessionStart` | `SessionEnd` | `AfterTool` with `matcher: "run_shell_command"` | `SessionStart` stdout（完成済み要約のみ） | hook payload は JSON-over-stdin / JSON-over-stdout。`SessionEnd` は best-effort です。Gemini CLI はレガシーパスで、Antigravity が現役の後継です（v0.21.1 からサポート） |
| Grok Build | packaged plugin hooks | `SessionStart` | なし (stale GC) | `PostToolUse` | `SessionStart` stdout（完成済み要約のみ） | ネイティブ `traceary hook grok session-start` が stdout を注入チャネルとして使う |
| Kimi Code | packaged plugin hooks | `SessionStart`（ホストは無視） | `SessionEnd` | `PostToolUse` | 初回 `UserPromptSubmit` stdout | Kimi の `SessionStart` は fire-and-forget のため、初回 prompt で 1 度だけ注入する |
| Antigravity (v0.21.1 からサポート) | `.agents/hooks.json` or `~/.gemini/config/hooks.json` | `PreInvocation`（`SessionStart` なし） | なし (`traceary session end` / stale GC) | `PreToolUse` + `PostToolUse` を `stepIdx` で突き合わせ（`run_command` のみ） | 対象外 (#1714) | `hooks.json` は top-level の hook-group マップ（共有の `{"hooks": {...}}` 形式ではない）。`Stop` は execution 単位の turn 境界でセッション終了ではない (#1170)。詳細は [Antigravity hooks / plugin ガイド](../integrations/antigravity.ja.md) |

## 何が記録されるか

### Session hooks

`traceary hook session <client> <start|end|stop>` は次の順で session ID を解決します。

1. hook input の `session_id`
2. `TRACEARY_HOOK_STATE_DIR` に保存済みの ID
3. `traceary session start` が新しく生成した ID

解決した session ID は process ごとの state file に保存されるため、client が毎回 `session_id` を送らない場合でも、後続の audit / prompt / compact hook で再利用できます。

`source: "compact"` の `SessionStart` は、セッションの新規登録ではなく継続として扱います。root の compact では、作業ディレクトリが変わっていても、記録済みの agent・workspace・parent を維持します。payload に `agent_id` がある場合は subagent の compact なので、その子セッションの活動状態だけを更新し、root セッションと実行中の他の subagent は変更しません。その subagent を登録済みの子に対応づけられない場合、compact 後の再開出力には別 agent の要約を出さず、何も出力しません。`source: "resume"` の `SessionStart` は、別のディレクトリから再開した場合でも、記録済みの agent・workspace・parent のまま継続し、前のプロセスが残した subagent の状態を消します。それ以外の `source` で記録済みの identity と矛盾する場合は、従来どおり失敗します。

**起床注入 (#1684).** `SessionStart`（Claude / Codex / Gemini / Grok）では、同じ workspace の **完成済みセッション要約** を stdout に書き、ホストがモデル文脈へ注入できるようにします。パッケージ済み wrapper は既にその stdout を通し（`preserve_stdout=1`）、チャネルには plain text の想起要約だけが乗ります（生の event body や bare session id は出しません）。セッションは最新の活動順に並べます。最新の要約は必ず渡します。予算に入らない場合は、目的・変更点・残りの作業（既知の見出しが無ければ先頭部分）に短縮し、全文を表示するコマンドを添えます。AI 呼び出しは行わず、注入した文は保存しません。注入するものが無いときは **何も書きません**。注入は session あたり最大 1 回です（resume / compact の再発火は no-op）。Kimi は `SessionStart` が fire-and-forget のため、初回 `UserPromptSubmit` で注入します。Antigravity の起床注入は #1714 で別途扱います。予算は [設定](../environment/README.ja.md) の `wake_injection.budget_bytes` です。

### Audit hooks

`traceary hook audit <client>` は次を記録します。

- `command`: `tool_input.command`
- `input`: `tool_input` の compact JSON
- `output`: `tool_response` の compact JSON。失敗時は `{error, is_interrupt}`

`input` / `output` に含まれる secret らしい値は、SQLite に書き込む前に既定で伏せ字化されます。これは完全保証ではなく、ベストエフォートの保護です。

次の場合、hook は何も記録せず成功終了します。

- `traceary` が入っていない
- hook payload に `tool_input.command` が無い
- まだ session ID を解決できない
- `TRACEARY_NO_AUDIT` が truthy、または対象 tool が `traceary list --json`、`traceary search --json` のような Traceary の read / self-inspection command

巨大な JSON を Traceary 自身の command audit に戻したくない ad-hoc 調査では `TRACEARY_NO_AUDIT=1` を付けてください。既知の read-only self-inspection surface は既定でも skip します。一方で、`traceary log` / `traceary memory store` のような write 系 CLI は引き続き audit 対象です。

### Prompt hooks

`traceary hook prompt <client>` は、ユーザーが送ったプロンプト本文を `prompt` イベントとして記録します。tool audit だけでは見えない「なぜその操作に至ったか」の判断履歴を残せます。現時点で配線されているのは:

- Claude Code の `UserPromptSubmit`
- Codex CLI (`codex-cli 0.121.0` 以降) の `UserPromptSubmit`

payload の `prompt` フィールドをそのまま記録し、redaction は適用しません。ユーザーの意図を正確に残すのが目的なので、サニタイズが必要な場合は Traceary の手前で行ってください。

次の場合、hook は何も記録せず成功終了します。

- payload に `prompt` フィールドが無い
- まだ session ID を解決できない

### SubagentStop (Claude Code 2026-01+)

`traceary hook subagent-stop claude` は Claude Code の `SubagentStop` フックで発火し、Task-tool の子エージェントが完了するたびに 1 回呼ばれます。`session_ended` イベントとして `[phase:subagent]` プレフィックス付きで保存し、`PostToolUse` 上の `agent_type` 推定に頼らずに明示的な subagent ライフサイクル境界を記録できます。Claude Code は、prompt の提案などのために内部で動かす agent についてもこのフックを送ります。その場合は `agent_type` が空なので、既知の子セッションに対応するものを除き、何も記録しません。

Claude Code は、subagent 内で発火した hook にだけ `agent_id` を付け、main session の hook には付けません。Traceary は `agent_id` のない event を、subagent の実行中でも、終了通知が届かなかった場合でも、main session に記録します。`agent_id` のある event は、その subagent の子セッションに記録します。対応づけには、Claude Code が subagent の transcript の隣に書く `agent-<agent_id>.meta.json` にある、起動元の tool use を使います。対応づけられない subagent は、別の subagent の子ではなく、独立した `agent-<agent_id>` の子セッションに記録します。

### PreCompact (Claude Code 2026-01+)

`traceary hook compact claude pre-compact` は Claude Code の `PreCompact` フックで発火し、会話が実際に圧縮される前に呼ばれます。`compact_summary` イベントを `[phase:pre-compact]` プレフィックス付きで保存し、replay / 振り返りで「圧縮前スナップショット」と「圧縮後サマリ」を区別できます。`loadCompactSummary` はこのプレフィックスを skip するため、キャンセルされた compact サイクルが pre-compact スナップショットを最新行として残しても `session_handoff` / `memory_pack` は引き続き正しい post-compact summary を返します。

### Codex の compact / subagent hook（Codex CLI 0.144.1 以降）

`PreCompact` / `PostCompact` は対応する phase で `traceary hook compact codex` を呼び出します。Codex が渡すのは `trigger`（`manual` または `auto`）だけで圧縮後サマリー本文は含まれないため、Traceary は phase 別の `compact_summary` 境界 marker として保存します。`SubagentStart` / `SubagentStop` は共通の child session runtime を呼び出し、`agent_id` を対応付け key、`agent_type` を child agent 名として使用します。

## 導入フロー

### CLI で設定を出力する

`traceary hooks install --dry-run --client <claude|codex|gemini|antigravity|grok|kimi>` は、貼り付け用の config を出力します。`claude-code`, `codex-cli`, `gemini-cli`, `agy`, `grok-cli`, `kimi-cli` も alias として使えます。

`--dry-run` は stdout に config、stderr に `想定 config path: <resolved>` を出します。書き込みは `traceary hooks install --client <c>`、確認は `traceary doctor --client <c>`、host を動かした後の検証は `traceary list --limit 10` です。client ごとの注記は下の節にあります。

例:

- `traceary hooks install --dry-run --client claude > .claude/settings.json`
- `traceary hooks install --dry-run --client codex > ~/.codex/hooks.json`
- `traceary hooks install --dry-run --client gemini > .gemini/settings.json`

既定では生成コマンドが `'traceary' 'hook' ...` を呼ぶため、hook は `PATH` 上の安定した `traceary` コマンドを参照します。

特定のバイナリパスに固定したい場合は `--traceary-bin` を使います。

### 標準パスに設定を書き出す

`traceary hooks install --client <claude|codex|gemini>` は、生成した config を Traceary 側で標準パスに書き出します。`claude-code`, `codex-cli`, `gemini-cli` も alias として使えます。

例:

- `traceary hooks install --client claude`
- `traceary hooks install --client codex`
- `traceary hooks install --client gemini`

既定の出力先:

- Claude: `<project>/.claude/settings.json`
- Codex: `~/.codex/hooks.json`
- Gemini: `<project>/.gemini/settings.json`

### Claude の PostToolUse matcher preset (`--matcher`)

Claude client に限り、`hooks install`（`--dry-run` を含む）で `--matcher <preset>` が使えます。`PostToolUse` / `PostToolUseFailure` の対象を切り替えます。

- `minimal` — `Bash` + `mcp__.*` のみ。v0.8-6 以前の Traceary と同じセットです。built-in tool の監査が `list --follow` / `list --blocks` のノイズになり過ぎるときに選びます。
- `default`（`--matcher` を省略したとき） — v0.8-6b で導入した built-in tool 列 (`Read`, `NotebookRead`, `Edit`, `MultiEdit`, `Write`, `NotebookEdit`, `Grep`, `Glob`, `Agent`, `Task`, `TodoWrite`, `WebFetch`, `WebSearch`, `ExitPlanMode`) を含みます。配布 plugin も同じセットです。
- `all` — built-in 列の代わりに `.*` を適用し、すべての tool を拾います。plugin 独自 tool やプロジェクト固有 tool も含まれるため、明示的にオプトインする用途向けです。

`codex` / `gemini` client は元から全 tool を監査するため、このフラグは無視されます。

Claude Code plugin が有効な場合、`hooks install --client claude` は `--matcher` の値に関わらず skip されます (二重記録回避)。plugin 配布の `hooks.json` は default matcher で固定なので、preset を切り替えたい場合は plugin を無効化してから `hooks install --matcher <preset>` を実行してください。

### user-level へのインストール (`--global`)

`--global` を指定するとプロジェクト配下ではなく user-level の設定に書き込みます。

- Claude: `~/.claude/settings.json`
- Gemini: `~/.gemini/settings.json`
- Codex: 元から user-level のため `--global` は no-op (従来通り `~/.codex/hooks.json` を使用)

`--global` と `--output` は排他です。user-level hooks はマシン上の全プロジェクトに適用されるため、複数のリポジトリで Traceary を使うがプロジェクトごとに `.claude/settings.json` を commit したくない場合に適しています。

既存ファイルがある場合、Traceary は上書きせずエラーにします。まず差分を確認し、本当に置き換えてよいときだけ `--force` を使ってください。
対応している JSON config であれば、`hooks install` は既存設定へ Traceary 管理下の hook entry をマージし、無関係な設定は保持します。`--force` を付けた場合だけ完全上書きします。

### 非破壊マイグレーション (`--upgrade`)

Traceary のリリースで新しい hook event (例: `UserPromptSubmit`) が追加されたとき、ユーザー追加の hook を触らずに新規分だけ反映したい場合は `--upgrade` を使います。

```
traceary hooks install --client codex --upgrade
```

`--upgrade` はデフォルト install と同じ merge パスを明示的に実行し、さらに以下を保証します。

- 既存ファイルを決して上書きしない (`--force` とは排他)
- ユーザー追加の非 Traceary hook はそのまま残す
- Traceary 管理分のみ最新の定義で置き換える (バイナリパス変更や script 形式 → 直接呼び出し形式へのリライトも対象)
- 現行リリースで廃止された event に残っている Traceary 管理 entry は削除し、稼働中のバイナリと Traceary フットプリントを一致させる (`削除` として表示)
- イベント単位のサマリを表示 (`追加: UserPromptSubmit`、`更新: ...`、`削除: ...`、`変更なし: ...`)
- idempotent — アップグレード後に再実行すると「既に最新」と表示し、ファイルはバイト同一で維持される

`hooks install` の実行後には、そのまま確認に使える `doctor` コマンドも出力します。

**Claude Code plugin との関係**: Traceary の Claude Code plugin が有効な場合（`~/.claude/settings.json` の `enabledPlugins` で検知）、`hooks install --client claude` は settings file への書き込みをスキップして通知を出します。plugin がすでに同じ hook を Claude Code に提供しているため、重ねて install すると audit が 1 ツール呼び出しにつき 2 回記録されてしまいます。両方に登録したい場合（plugin 開発など）のみ `--force` を使ってください。

**Codex plugin との関係**: `hooks install --client codex` と `--upgrade` は、まず Codex app-server に有効な Traceary plugin hook を問い合わせます。Codex が現在の package 契約の hook すべて（usage hook を含む）を enabled かつ trusted と報告した場合に限り、`--force` を指定しても手動 `~/.codex/hooks.json` の書き込みをすべて skip します。plugin エントリまたは `plugin_hooks` feature flag だけはこの証拠になりません。plugin hook が missing・disabled・incomplete・untrusted・changed・検査不能の場合は、recording を止めないよう手動 fallback を維持します。plugin の reload/refresh は Codex の有効 hook 状態を変えますが、disk 上の既存手動 file は削除しません。trusted plugin route と手動 entry が共存する場合は、既存の明示的な `traceary doctor --fix --dry-run --client codex` で reconcile を preview し、その後 `traceary doctor --fix --client codex` を実行してください。この経路は無関係な entry を保持し、flag の存在だけで cleanup しません。

### merge の条件と失敗条件

`hooks install` が既存ファイルへマージできるのは、次をすべて満たす場合です。

- destination file がすでに存在する
- root が JSON object である
- 既存 `hooks` field が未設定か、Traceary が期待する `map[string][]hookMatcher` の形になっている

次の場合は、推測で書き換えずに失敗します。

- 既存 file が valid JSON ではない
- JSON root が object ではない
- 既存 `hooks` field の shape が Traceary の想定と違う

その場合はファイルを自分で確認し、本当に置き換えてよいときだけ `--force` を使ってください。

### timeout kill 時の保全

すべての非公開 `traceary hook ...` entrypoint は、SQLite に触れる前に host payload を `~/.config/traceary/hooks/spool/` 配下の mode `0600` record へ保存します。record は atomic に公開され、hook operation が成功した後だけ削除されます。SIGTERM は command context を cancel します。host が競合中または低速な hook を kill しても、先に公開した record が残るため event は黙って消えません。

各 hook は、現在の delivery を in-flight filename で公開し、実行後にその file を削除または replay queue へ移してから、残りの host timeout で backlog を replay します。並行する drain は実行中の delivery を選択しません。失敗または cancellation では原子的に replay queue へ移し、host に kill されて残った in-flight file は1分後に replay 可能になります。現在の処理が成功した後に限り、filename 順の bounded batch を選択して payload を decode します。replay に失敗した v1 spool record は保持したまま、未試行 record の後ろへ原子的に移動します。このため、恒常的に失敗する最古 record が後続の正常な delivery の再生を妨げ続けません。`traceary doctor` は残存 record と読めない record を `hook-spool` check で報告します。`traceary doctor --fix` は 1 round あたり最大 200 件の選択 record を drain したあと、`spool/dead/` の復旧できる record を同じ件数ずつ再キューします。残りがなくなるか、共有の 45 秒 fix wall に達するまで繰り返し、replayed・failed・正確な remaining 件数と、再実行で復旧できる件数 `dead_recoverable` を表示します。store に migration が必要な場合や保守中の場合は drain を止め、record の試行回数は減らしません。手動削除前に spool ディレクトリの payload を確認してください。経過時間だけでは自動削除しません。

record は 3 回まで試行します。3 回目が store の混雑（lock、timeout、ping の失敗）で失敗した場合、record は `zz-wait-<時刻>-<id>.json` として spool ディレクトリに残り、10 分後、1 時間後、6 時間後、その後は 1 日ごとに、約 1 週間で 10 回まで再試行します。hook は file 名から時刻を読み、その時刻まで file を開きません。また hook は、混雑による失敗が 1 件あった時点で drain を止めます。最後の試行に失敗した場合や、ほかの理由で失敗した場合は `spool/dead/` へ移します。`traceary doctor --fix` は待機中の record もすぐに、1 回の実行につき 1 度試行します。

replay は、元の delivery の事実を記録します。event、session の開始と終了、取得元に時刻がない usage には、replay した時刻ではなく delivery を受け取った時刻が入ります。実行中のプロセスがどの session に属するかは変わりません。ただし、プロセスにまだ session がなく、replay が新しい session を登録した場合は、その session を使います。Claude の `Stop` を replay するときは、transcript file に新しい turn が追加されている場合があるため、payload の返答を保存します。payload に返答がない host では、これまでどおり host の transcript file の最後の turn を読みます。

SQLite が writer 競合を待つのは最大1秒です。packaged host hook の budget は必ずこの待機時間を上回る必要があります。Gemini の生成・同梱 hook timeout は10秒で、DB attempt が失敗して spool record を保持したまま host deadline より前に制御を戻せます。この関係は意図的です: `SQLite busy_timeout < host hook timeout`。

host 向け hook プロセスは、パッケージ済み 10s budget より少し短い内部 soft deadline（既定 **8s**、`TRACEARY_HOOK_SOFT_DEADLINE` で上書き、`0`/`off` で無効）も適用します。multi-GB ストアの cold open が数秒かかる場合でも、先に自分で cancel することで spool 保持を決定的にします。detached worker（`memory-extract-worker` / `grok-transcript-worker`）は soft deadline の対象外です。live SQLite がおおよそ 1 GiB を超えると `traceary doctor` は `store-size` を WARN します。

### メモリ抽出キュー

自動抽出は既定で無効です。無効のあいだ hook は依頼を積まず、worker も起動せず、以前の版が積んだ依頼を hook 1 回につき最大 50 件ずつ破棄します。`hook-memory-extract` は PASS になります。破棄する依頼に memory は含まれず、対象の session は `traceary memory admin extract` でいつでも抽出できます。この節の残りは、`~/.config/traceary/config.json` の `memory.auto_extract` を `true` にした場合の動作です。

session end、turn boundary、subagent stop の hook は、主要な event を先に commit してから、メモリ自動抽出を `~/.config/traceary/hooks/memory-extract/` に enqueue します。job に入るのは抽出条件と運用 metadata だけで、mode は `0600` です。同じ database・session・workspace への繰り返し要求は1件にまとめます。host hook が終了した後、分離した内部 worker が既存の extractor を呼び出します。成功時は job を削除し、失敗または中断された場合は再試行できる状態で残します。これにより、抽出処理は host hook timeout を消費せず、主要 event の commit を遅らせません。

`traceary doctor` は `hook-memory-extract` check で、未処理件数、以前失敗した件数、terminal（試行上限到達）件数、読めない件数、最古の経過時間を報告します。抽出内容や保存された条件は表示しません。後続 hook は同一 session に限らず oldest-first の bounded batch で queue 全体を drain し、`traceary doctor --fix` で大きめに drain できます。試行上限に達した job は terminal になり、retention 後に GC されます。terminal 以外の失敗が残る場合は debug log を確認してください。

各 drain pass は、job 本体ではなく job から派生した sidecar file も掃除します: job 完了後に取り残される `.json.lock` flock sidecar（`.json` 本体は既に無い）と、writer が crash して残った `.memory-extract-*.tmp` write-temp です。どちらも同じ retention window を超えて古くなった場合のみ削除するため、作成途中の lock や temp を orphan と誤認することはありません。sweep は drain の bounded batch size を共有するので、大きな backlog でも 1 回のディレクトリ全走査ではなく複数 pass に分けて漸進的に drain されます。

## トラブルシュート

hooks やローカル SQLite ストアの挙動がおかしいときは `traceary doctor --client <claude|codex|gemini|antigravity|grok>` を実行してください。Antigravity と Grok は既定の client 一覧に含まれないため、明示的な指定が必要です。

この診断コマンドでは次を確認します。

- DB path の解決と store 初期化可否
- 想定される client config path と、そこに Traceary 管理下の hook が入っているか
- Traceary の optional config（追加 redaction pattern など）が壊れていないか
- Claude の場合、global `~/.claude/settings.json` で Traceary plugin が有効かどうか、および project の settings と併存していないか（併存時は二重記録になるため `warn`）

hooks 未導入などの初回状態では `warn` が出るのが自然です。たとえば host 側 config file がまだ無い場合は `fail` ではなく `warn` になります。
`fail` は、DB アクセス不良、config 読み込み失敗、invalid な config shape のような「壊れている状態」に限って使います。

`doctor` は対象 client 自体を起動するわけではありません。file path、DB access、Traceary 管理下の hook entry の存在までは確認できますが、第三者 client が検証時と同じ形で hook を発火することまでは保証しません。

SQLite concurrency の前提、PPID ベース hook state の注意点、その他の既知の運用前提は [`../operations/README.ja.md`](../operations/README.ja.md) を参照してください。

### Claude Code

1. `examples/hooks/claude.settings.json` を `.claude/settings.json` にコピーし、既存設定とマージする
2. `PATH` に依存しない場合は、生成された config が使いたい Traceary バイナリを指していることを確認する
3. project で Claude Code を起動する
4. 短い session のあと `traceary list --limit 10` を実行し、`session_started`, `session_ended`, `command_executed`, `compact_summary`, `prompt` が入っていることを確認する

### Codex CLI

1. `examples/hooks/codex.hooks.json` を `~/.codex/hooks.json` にコピーする
2. `traceary` が `PATH` に無いなら、`--traceary-bin` 付きで config を再生成して絶対パスへ固定する
3. Codex session を開始し、`traceary list --limit 10` を確認する

Codex の `Stop` は assistant 応答ごとに発火するため、Traceary は turn 境界の transcript として記録し session は開いたままにします (#1170)。Codex session は明示的な終了 (`traceary session end`) または activity-aware stale GC で終了します。GC は通常の hook start 後にデータベースごと最大 6 時間に 1 回自動実行され、手動・定期実行のフォールバックは `traceary doctor --fix` です。

終了まで監督できる単発実行には `traceary session run -- codex exec ...` を使います。Traceary がプロセスを監督して終了理由を 1 回だけ確定し、`Stop` をセッション終了とは解釈しません。詳細は [ライフサイクルイベント](./lifecycle-events.ja.md#traceary-が終了を確定できる完結型セッション) を参照してください。

### Gemini CLI *（レガシー互換）*

> Gemini CLI はレガシー hook パスです。後継の Antigravity は v0.21.1 からサポートされています（下記参照）。

1. `examples/hooks/gemini.settings.json` を `.gemini/settings.json` または `~/.gemini/settings.json` にマージする
2. `hooksConfig.enabled` が既に `true` になっていることを確認する。Traceary はここを自動変更しません
3. Gemini CLI を起動して、少なくとも 1 回 shell command を実行する
4. `traceary list --limit 10` または `traceary search "<command>"` で記録結果を確認する

### Antigravity

1. Traceary hook をインストールする: `traceary hooks install --client antigravity --project-dir .`（workspace は `.agents/hooks.json`）または `--global`（`~/.gemini/config/hooks.json`）。`agy` / `antigravity-cli` alias も使えます
2. Antigravity の conversation を開始し、少なくとも 1 回 `run_command` tool を実行する
3. `traceary list --limit 10` で記録結果を確認する
4. `traceary doctor --client antigravity --json` で install を確認する。doctor は `antigravity-capability` に加えて install 経路ごとの check（`antigravity-hooks-workspace`・`antigravity-hooks-user`・`antigravity-cli-plugin`）と集約サマリー `antigravity-hooks` を報告します。各経路は任意で、user-level または CLI plugin の経路が健全なら、存在しない workspace `.agents/hooks.json` は `warn` ではなく `skip` 扱いです。doctor が warn するのは、どの経路も `traceary` グループを登録していないときだけです

Antigravity に `SessionStart` はなく、Traceary は `PreInvocation` から session を冪等に開始します。Codex 同様 `Stop` は execution 単位の turn 境界なので session は開いたままで、`traceary session end` または stale GC で終了します。audit 対象は `run_command` tool のみです（`PreToolUse` の command args と `PostToolUse` の結果を突き合わせます）。詳細は [Antigravity hooks / plugin ガイド](../integrations/antigravity.ja.md) を参照してください。

Traceary CLI が失敗したときの stderr は plain `Error: ...` です。wrapper 経由の hook 実行でも、exit code と stderr text をそのまま扱えます。

## 参考

- [ライフサイクルイベント](./lifecycle-events.ja.md) — hook が発行する canonical Traceary event kind 一覧。
- Claude Code hooks reference: https://code.claude.com/docs/en/hooks
- Claude Code hooks guide: https://code.claude.com/docs/en/hooks-guide
- Gemini CLI hooks reference used during local validation: `/opt/homebrew/Cellar/gemini-cli/0.36.0/libexec/lib/node_modules/@google/gemini-cli/bundle/docs/hooks/reference.md`

> 新購読には現公式 contract 対応 host が必要です。hook refresh 前に対応確認・必要な host 更新を行ってください。過去 fixture は導入最低バージョンや実機対応の保証ではありません。新 passive command は現 HEAD / 次 release の機能で、installed Traceary 0.52.0 や host settings を本変更で更新しません。
