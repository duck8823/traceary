# Capture contract

[English](./capture-contract.md)

Traceary はコマンド / ツール実行を `command_executed` event と `command_audits` 行として記録します。この文書は **何を保存するか** の operator 向け契約です。

## 分類

| 分類 | 保存するもの | 対象 |
| --- | --- | --- |
| 全文キャプチャ | `command_text`、`input_text`、`output_text`（それぞれ `audit.max_input_bytes` / `audit.max_output_bytes` で上限をかけたあと redaction） | mutating ツール、shell、MCP（`mcp__*`）、未認識ツール、手動の `traceary audit`、および **失敗・denied の** 読み取り専用ツール |
| metadata のみ | 今日と同じ `command_text` / `input_text`。`output_text` は空。アクセス事実は `output_metadata` JSON | 分類済みの成功した read / list / grep（および Claude `WebFetch`） |
| コピーを除いた全文 | 全文キャプチャと同じ。ただし `output_text` 内の画像とファイル全文のコピーは、サイズと digest に置き換える | 画像を返した成功ツールすべて、成功した Claude `Edit` / `Write` |

読み取り専用ツールの全文キャプチャを戻す opt-in はありません。`audit.max_output_bytes` は成功した metadata-only 行には **効きません**（出力本文を保存しないため）。metadata の `truncated` は、redaction 後の応答が設定上限を **超えていたかどうか** を報告します。

## metadata JSON

```json
{"bytes":12345,"capture":"metadata_only","paths":["README.md"],"sha256":"…","truncated":false}
```

- `paths`: tool input から取ったアクセス対象（最大 8、各 512 byte）。空なら省略
- `bytes`: **redaction 後** 応答の `len`
- `sha256`: 同じ redaction 後テキストの lower-case hex digest（redaction 前の秘密に対して取らない）
- `truncated`: redaction 後の全文が設定上限を超えたか
- metadata-only 行の `output_original_bytes` は `0` のまま。サイズは `output_metadata.bytes`

`show` は空の `OUTPUT:` 本文の代わりに metadata を出します。`list` のテキストモードはもともと audit 出力を出さないので追加しません。`list --json` は event envelope のまま（`command_audit` オブジェクトなし）。`show --json` は `output_metadata` を持ち、`"output": ""` を残します。

## 画像とファイルのコピー

audit が残すのはツールが何をしたかであり、画像やファイルの複製ではありません。成功した JSON 応答では、次の文字列を出力上限の適用前に置き換えます。

| 内容 | 判定方法 | Host |
| --- | --- | --- |
| 画像 | base64 の `data:` URL を持つ `image_url`、または `image/` で始まる `media_type` / `mimeType` と並ぶ base64 の `data` / `blob` | すべて |
| ファイル全文のコピー | `Edit` の `originalFile`、`Write` の `content` と `originalFile` | Claude |

```json
{"bytes":123456,"omitted":"image","sha256":"…"}
```

`omitted` は `image` か `file` です。`bytes` と `sha256` は置き換えた文字列の redaction 後の値に対するもので、画像は base64 のままのサイズになります。それ以外の内容は残ります（screenshot に添えられたテキスト、path、patch、編集した文字列）。画像ツールの path と `Write` に渡した本文は `input_text` に残ります。`output_truncated` が立つのは、残ったテキストがなお上限を超える場合だけです。

JSON のエスケープで redaction をすり抜けた値がある場合も、`sha256` は付きません。

redaction によって応答が JSON として壊れることがあります。その場合は redaction の前にコピーを置き換えるため、`sha256` は付かず、`bytes` は redaction 前のサイズになります。さらに応答の key が整列していない場合は、redaction だけを行い、コピーは残ります。

失敗した呼び出し、単一の JSON 値ではない応答、shell コマンドが出力した画像データは変更しません。

## host ごとの読み取り専用テーブル

分類は `domain/types/tool_access.go` の `(host, tool_name)` に対する exact / 大文字小文字区別の一致です。未知の host や未知のツールは全文キャプチャのままです。この表を第二の正本にしないでください。

| Host | 読み取り専用ツール | 注記 |
| --- | --- | --- |
| Claude | `Read`, `NotebookRead`, `Grep`, `Glob`, `WebFetch` | 確認済み。`WebSearch`、`Bash`、`mcp__*` は全文。`Edit`/`Write` もファイルのコピーを除いて全文 |
| Grok | `read_file`, `grep`, `list_dir` | 30 日分の operator store 集計で確認。`read_file` の path キーは `target_file` |
| Kimi | `Read`, `Grep`, `Glob`, `ReadMediaFile` | 同じ集計で確認。Kimi の `Read` は `file_path` ではなく `path` が多い |
| Gemini | `read_file`, `read_many_files`, `list_directory`, `glob`, `search_file_content` | 前方互換のための分類。現行 `AfterTool` matcher は `run_shell_command` のみなので、今日は audit hook に届かない |
| Codex | *(なし)* | 30 日集計は shell 風コマンド（argv としての `read`/`grep`/`ls`）のみ。Codex の read ツール名を推測すると shell 出力を落とす |
| Antigravity | *(なし)* | hook は `run_command` だけを合成し、全文キャプチャのまま |

失敗・denied の読み取り専用呼び出しは全文を残します（`audit.max_output_bytes` 上限）。MCP は画像を除いて全文（Traceary 自身の read MCP は hook suppression でそもそも記録しない）。

## 履歴行

既存の `output_text` は書き換えも purge もしません。古いバイナリは nullable な `output_metadata` 列を無視します。archive v1 セグメントはこの列を持てません。bundle の export/import はフィールドを運びます。

## 検索

新しい metadata-only 行はファイル本文では全文検索できません（本文はディスク上に残っています）。`command_text` と `input_text` はツール名と path を index します。
