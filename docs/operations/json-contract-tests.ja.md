# JSON / snapshot contract tests

[English](./json-contract-tests.md)

Traceary は、公開 CLI の JSON / newline-delimited JSON (NDJSON) / 構造化テキスト出力が意図せず変わらないように golden test を使います。golden fixture は、レビュー済みの byte-for-byte な surface output contract です。

contract surface は次の 3 種類です。

- **CLI `--json` 出力** — `presentation/cli/testdata/<command>/<case>.golden.json`。新しい CLI `--json` flag を追加するときは、同じ変更で対応する golden fixture も追加してください。代表的なカバー対象は `event list` / `event search` / `event show`、`session start` / `session end`、`memory search --all` / `memory search` / `memory show` および `memory inbox` / `memory admin hygiene` 系一式、`bundle import --json`、`timeline --json`、`doctor --json` です。
- **CLI 構造化テキスト出力** — `presentation/cli/testdata/session_handoff/*.golden` など。`traceary context --handoff` の構造化テキストは、`--json` の形（`*.json.golden`）と並んで、prompt-injection / resume tooling が直接 parse する public contract です。これらの golden は field label (`SESSION_ID:` / `WORKING_STATE:` / `RECENT_COMMANDS:` / `RECENT_COMMAND_ITEMS:` / `MEMORIES:` / `OTHER_SESSIONS:`) と並び順を守ります。
- **MCP tool registry snapshot** — v0.35.0 (#1871) で MCP server 退役に伴い削除。

v0.30.0 以降、CLI `traceary report --json` は application の `ReportSnapshot` 読み取りモデルを直列化します。レポート契約にはデータ源ごとの集計範囲が含まれ、部分集計では先頭部分から誤解を招く割合を出さず、該当フィールドを省略します。v0.32.0 以降、このモデルには取得可否と cost origin を明示した usage 集計と、重複排除済み run fact 集計も含まれます。旧 MCP `get_report` の対になる経路は v0.35.0 (#1871) で削除されました。モデル変更時は CLI golden を更新してください。

旧 `traceary sessions --snapshot --json` envelope は v0.42.0 で削除されました（#2061）。旧 `traceary session tree --json` contract は v0.35.0 で削除されました（#1869）。

CLI コマンドの公開出力に対応する fixture が無い場合は、ad-hoc な string assertion ではなく、merge 前に fixture を追加してください。

## golden test の実行

開発中は対象の contract test だけを実行できます。

```sh
go test ./presentation/cli -run TestEventShow_JSON_Golden
```

contract 変更がまとまったら CLI test を実行します。

```sh
go test ./presentation/cli
```

helper は実際の出力と fixture を byte-for-byte の string diff で比較します。time / ID / ordering / whitespace の transformer は適用しないため、assertion に渡す前の test data を決定的にしてください。

## fixture の更新

意図した contract 変更では、標準の Go test flag で fixture を再生成します。

```sh
# CLI golden (JSON / NDJSON / structured text)
go test ./presentation/cli -run TestEventShow_JSON_Golden -update
go test ./presentation/cli -run TestSessionHandoff_TextGoldens -update
```

その後、`-update` なしで再実行し、check-in される fixture が clean であることを確認します。

```sh
go test ./presentation/cli -run TestEventShow_JSON_Golden
```

commit 前に fixture diff を必ずレビューしてください。生成された byte 列は downstream script が依存しうる API contract です。

## `-update` を使ってはいけない場合

失敗した test を通すためだけに `-update` を使わないでください。golden diff は次のような意図しない breaking change を示している可能性があります。

- CLI JSON field の rename / removal
- timestamp format の変更や NDJSON stream の順序変更
- 構造化テキスト contract (例: handoff) の whitespace / ラベルの変更

`-update` は、その出力変更が意図したものであり、新しい public contract にする、と判断した後だけ使います。

## contract review process

1. diff の対象 surface (CLI コマンド + flag、または構造化テキストコマンド) と fixture を特定する。
2. 出力変更が互換かどうかを判断する。CLI の shape 変更が breaking / user-visible なら migration note や release note を追加する。
3. その判断後にだけ `-update` で fixture を更新する。
4. `-update` なしで focused golden test を再実行する。
5. commit 前に通常の validation suite を再実行する。

```sh
go build ./...
go test ./...
go tool golangci-lint run
```

golden fixture を更新する PR では、contract が変わった理由と downstream impact の有無を説明してください。
