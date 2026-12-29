# 環境変数と実行時の前提

[English](./README.md)

このページでは、Traceary の環境変数、実行時の前提、公開上の対応方針をまとめています。

## DB と CLI 向け環境変数

| Variable | Purpose |
| --- | --- |
| `TRACEARY_DB_PATH` | 全 CLI コマンドで使う SQLite DB path を上書きする |
| `TRACEARY_LANG` | operator 向け CLI message を切り替える (`en` 既定, `ja` 対応) |
| `TRACEARY_CLIENT` | `log` / `audit` / session command の既定 `client` attribution |
| `TRACEARY_AGENT` | `log` / `audit` / session command の既定 `agent` attribution |
| `TRACEARY_SESSION_ID` | `log` / `audit` / `session end` の既定 session ID |
| `TRACEARY_WORKSPACE` | 補助的な work-context identifier を上書きする |
| `TRACEARY_ALLOW_SECRETS` | `traceary audit` の best-effort secret redaction を無効化する |
| `TRACEARY_MAX_AUDIT_INPUT_BYTES` | `traceary audit` の input 保存サイズ上限の既定値 |
| `TRACEARY_MAX_AUDIT_OUTPUT_BYTES` | `traceary audit` の output 保存サイズ上限の既定値 |

## Hook 関連の環境変数

| Variable | Purpose |
| --- | --- |
| `TRACEARY_BIN` | generated hooks が使う `traceary` binary path を上書きする |
| `TRACEARY_HOOK_STATE_DIR` | hook session state の一時保存先 directory を上書きする |
| `TRACEARY_HOOK_STATE_KEY` | 既定 key が合わないときに process ごとの state key を上書きする |

## Logging / diagnostics 関連の環境変数

| Variable | Purpose |
| --- | --- |
| `LOG_LEVEL` | structured log の verbosity を設定する (`debug`, `info`, `warn`, `error`) |
| `LOG_OPTION` | `development` を指定すると source 付き text log、既定は JSON log |

## 設定ファイル

Traceary はオプションの JSON 設定ファイルを `~/.config/traceary/config.json` から読み込みます。

| キー | 型 | 用途 |
| --- | --- | --- |
| `audit.max_input_bytes` | integer | command audit payload の input 保存 byte 上限。`0` は組み込み既定値を使います。CLI / hook process では `traceary audit --max-input-bytes` と `TRACEARY_MAX_AUDIT_INPUT_BYTES` がこの値を上書きします。 |
| `audit.max_output_bytes` | integer | command audit payload の output 保存 byte 上限。`0` は組み込み既定値を使います。CLI / hook process では `traceary audit --max-output-bytes` と `TRACEARY_MAX_AUDIT_OUTPUT_BYTES` がこの値を上書きします。 |
| `ui.language` | string | `TRACEARY_LANG` が未設定のときに使う operator 向け CLI/TUI language。利用可能な値: `en`, `ja`。`TRACEARY_LANG` は引き続き process-local override として優先されます。 |
| `redact.extra_patterns` | 文字列配列 | 後方互換の追加正規表現パターン。各エントリは Go の `regexp` パターンとしてコンパイルされ、マッチした内容が `[REDACTED]` に置換されます。CLI（`traceary audit`、`traceary log --kind transcript`、Claude Stop-hook の transcript capture）で、組み込みルールの後に適用されます。 |
| `redact.rules` | object 配列 | `extra_patterns` と併用できる構造化 redaction rule。rule には `name`、target scope（`audit.input`, `audit.output`, `log.message`）、独自 `replacement` を設定できます。対応 type は `regex`（`pattern`）、`field`（`fields` または dotted JSON `paths`）、`url`（`query_params` と URL credential masking）、`context`（`fields` + JWT / 長い hex / 長い base64 などの secret 形状、任意の `min_length`）です。組み込み redaction は安全床として常に残り、無効化できません。 |
| `read.fields` | 文字列配列 | `traceary list` / `list --follow` / `search` のテキスト出力で `--fields` が指定されなかった場合に使用するコンパクトカラムのデフォルト順。利用可能なフィールド名: `ts`, `kind`, `session`, `ws`, `client`, `agent`, `message`, `exit_code`, `id`, `source_hook`。未知・空・重複エントリはコマンド実行時に拒否されます。設定値は `--wide` と、明示的な `--fields` がない JSON には影響しません。JSON で明示した `--fields` は直列化するキーを制御し、本文を選ばない場合はメタデータ読み取りを使用します。 |
| `read.presets` | object | `traceary list` / `list --follow` / `search` 向けの保存済みビュー。`--preset <name>` で適用します。各 entry は `fields`（`read.fields` と同じ registry）と `filters`（`kind`, `failures`, `workspace`, `session_id`, `client`, `agent`）を持てます。明示した CLI フラグは常に preset を上書きします。built-in preset（`failures`, `prompts-only`, `compact-summaries`）と同名のエントリは built-in を上書きしますが、実行時に stderr へ `[WARN]` を出します。 |
| `read.color` | string | `traceary list` / `list --follow` / `search` のコンパクトテキスト出力に対する `--color` の既定値。許容値: `auto`, `always`, `never`。`auto` は stdout が TTY のときだけ色を付けます。`NO_COLOR` 環境変数や明示の `--color=never` は常にこの設定より優先されます。`--wide` / `--json` 出力には色は付きません。 |
| `consolidation.min_commands` | integer | Stop hook の consolidation 仕事量閾値。**main** セッション（`parent_session_id` なし、`subagent_kind` 空、`agent` に `/` なし）は、現行 refinement の `covers_to` より後（無い場合はセッション全体）の `command_executed` 件数がこの値に達すると畳みを依頼されます。キーまたは設定ファイル未指定時の既定は **20**。明示の **0 でトリガーを無効化**します。設定ファイルが存在するが読めない、または JSON が不正な場合もトリガーは **無効化**（0）され、既定値には戻りません。サブエージェントセッションは依頼しません。届け方はホストごと: Claude / Codex / Kimi は `Stop` exit 2 + stderr。Codex は次の `UserPromptSubmit` にも `additionalContext` 形式で注入。Gemini は `BeforeAgent` の `hookSpecificOutput.additionalContext`。Antigravity は `Stop` の `{decision:continue,reason}`。Grok は `Stop` の `{decision:block,reason}` を **exit 0** で書く（host が envelope を受け取るかは未検証 — docs.x.ai は `Stop` を passive と記述）。`stop_hook_active: true` の Stop では依頼しません。判定失敗は fail-closed（依頼しない）。`wake_injection.budget_bytes` とは独立です。 |
| `consolidation.stop_cadence` | integer | 同じセッションへの再依頼までに必要な、直前の consolidation request より後の `transcript` 件数。**最初の**依頼に窓は不要です。既定 **8**。明示の **0 で無効化**。壊れた設定は 0。ホストごとの channel 集合・サブエージェント除外・`stop_hook_active`・fail-closed な判定は `min_commands` と同じです。`wake_injection.budget_bytes` とは独立です。 |
| `consolidation.codex_prompt_only` | boolean | Codex 専用の opt-in 配送モード。既定 **false** は Stop exit 2 を維持します。**true** の場合、due の Codex Stop は永続的な pending メタデータを記録して exit 0 になり、次の Codex `UserPromptSubmit` が境界付きの refinement action を `additionalContext` の JSON 形式で 1 回だけ出力します。通常の prompt body、transcript、前回 summary は注入しません。Codex の承認レビューからはコマンドの出力は見えても hook の文面は見えないため、action は最初に `session refine --show-request` を実行させます。次の prompt が来なければ request は pending のままで、operator は通常の manual refinement workflow を実行できます。配信前の書込み失敗は lease を解放して再試行可能です。stdout 成功後にだけ配信を確認します。stdout と確認の間で crash した場合は意図的に at-least-once です。durable lease が失効すると後続 prompt が境界付き action を再送できます。Traceary が host UI を抑制できるとは主張しません。 |
| `consolidation.threshold_bytes` | integer | **v0.48 で非推奨。** パースはするが無視します。body バイトはトリガーになりません。キーを明示した場合、Stop-hook プロセスは stderr に `[WARN]` を 1 回出します。次の minor で削除します。 |
| `memory.auto_extract` | boolean | session / turn の境界で memory 候補を自動抽出します。既定は **false** で、設定ファイルがない・読めない・壊れている場合も無効です。`traceary memory admin extract` はどちらでも使えます。[Durable memory](../memory/README.ja.md#抽出する経路) を参照してください。 |
| `wake_injection.budget_bytes` | integer | 起床時に hook の stdout へ書く完成済みセッション要約の最大バイト数 (#1684)。Claude / Codex / Gemini / Grok は `SessionStart` stdout、Kimi は初回 `UserPromptSubmit` で注入します。キーまたは設定ファイル未指定時の既定は **2048**（2 KiB）。明示の **0 で注入を無効化**します。設定ファイルが存在するが読めない、または JSON が不正な場合も注入は **無効化**（budget 0）され、既定値には戻りません — 壊れた設定が、オペレータが明示的に切った注入を再有効化しないためです。負数は無効として扱います。セッションは最新の活動順に並べます。最新の要約が入らない場合は、その要点だけを、全文を表示するコマンドを添えて書きます。入る場合は、それより古い要約も全文が入る間だけ追加します。コンパクトな画面表示より多くの起床時コンテキストを優先する場合は、明示的に大きな値を設定してください。`consolidation.min_commands` とは独立です。Antigravity は対象外 (#1714)。 |

例:

```json
{
  "audit": {
    "max_input_bytes": 65536,
    "max_output_bytes": 65536
  },
  "ui": {
    "language": "en"
  },
  "redact": {
    "extra_patterns": ["my_custom_secret", "internal_auth_header:\\s*\\S+"]
  },
  "read": {
    "fields": ["ts", "kind", "session", "ws", "message"],
    "presets": {
      "my-view": {
        "fields": ["ts", "kind", "message"],
        "filters": {
          "kind": "prompt",
          "failures": true
        }
      }
    }
  }
}
```

Rule の適用順は、組み込み safety redactor、audit/transcript payload 向けの組み込み構造化 URL/context safeguard、設定された構造化 rule、設定された regex rule（`extra_patterns` を含む）の順です。`field` / `context` rule は JSON payload を parse し、任意の深さの key を redaction します。`paths` は `request.headers.authorization` のような dotted object path です。`url` rule は `http://` / `https://` URL の basic-auth userinfo と設定された query parameter を redaction します。

ファイルが存在しない場合、Traceary は組み込みのデフォルトを config 由来の全機能で使用します。
ファイルが存在しても unreadable または不正な JSON の場合、Traceary は組み込みのデフォルトへ fallback し、config 由来の機能が使われる場面では operator 向け warning を出し、`traceary doctor` でもその壊れた状態を報告します。

## Runtime 前提

- Traceary は local-first で、データは現在の machine の SQLite に保存します
- core CLI は macOS / Linux を主対象として検証しています
- release archive も現状は macOS / Linux 向けです
- hooks は現在 `bash` と Unix-like shell semantics を前提にしています
- `git` は任意です。使える場合、Traceary はまず `remote.origin.url` を正規化して使い、無い場合はローカル Git worktree のルートへ fallback して work-context を解決します
- Windows の native PowerShell / `cmd.exe` 向け hook 実行はまだ正式対応していません。Windows で hooks を使う場合は WSL などの POSIX 互換環境を使ってください

## Privacy posture

- Traceary はホスト型サービスを前提にしていません
- Traceary 自身の backend へ telemetry を送信しません
- `traceary audit` の payload は、redaction / truncation がかからない限り、ローカル SQLite store に保存されます
- command audit の input/output payload は、設定された上限を超えると保存前に切り詰められます。切り詰め後も head / tail の文脈、`original_bytes` marker、構造化された `input_truncated` / `output_truncated` metadata は残ります。省略された byte は `traceary show` でも復元できません
- command string も、保存前に組み込みの best-effort secret redactor を通ります。`input_redacted` / `output_redacted` は input/output payload の redaction だけを表し、command redaction 専用 flag はまだ出しません
- `prompt` イベント（`UserPromptSubmit` hook 経由）と `compact_summary` イベント（`PostCompact` hook 経由）は、redaction / truncation なしでそのまま保存されます — ユーザーの意図を記録することが Traceary の目的であるため、これは設計上の選択です
- `transcript` イベント（Claude `Stop` hook、`traceary log --kind transcript` 経由）は、`audit` と同じ方式で redaction されます（組み込み redactor + `redact.rules` + `redact.extra_patterns`）。assistant の transcript は shell 出力やファイル内容を再掲することが多く、secret を含む可能性が高いためです
- secret redaction はベストエフォートであり、完全な DLP ではありません

## 関連ドキュメント

- CLI リファレンス: [`../cli/README.ja.md`](../cli/README.ja.md)
- Hooks ガイド: [`../hooks/README.ja.md`](../hooks/README.ja.md)
- バックアップ手順: [`../backup/README.ja.md`](../backup/README.ja.md)
