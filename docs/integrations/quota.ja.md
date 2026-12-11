# ホストの利用枠

[English](./quota.md)

Traceary は、Claude Code・Codex・Antigravity が各自のファーストパーティな仕組みで報告する利用枠（残量 % と次回リセット時刻）を記録できます。利用枠の期間とリセット時刻はホストごとに異なります。Claude Code と Codex は 5 時間枠と週次枠を報告し、Antigravity のバケットは期間の長さを文書化していません。最新のスナップショットは `traceary report quota` で読みます。

## プライバシー境界

- Traceary は Cookie、トークン、Keychain、認証情報ファイルを読みません。ログインは各ホストが管理します。
- 保存する行には、ホスト、バケット、期間種別（`five_hour` / `weekly` / `unclassified`）、残量 %、リセット時刻、disabled フラグ、取得時刻、取得元だけを含めます。生の payload、アカウント識別子、プラン種別、メールアドレスは保存しません。
- 不正な payload やサイズ超過の payload は、内容をエラーに含めずに拒否します。

## 取得元と期間の分類

| ホスト | 取得元 | 利用枠 |
| --- | --- | --- |
| Claude Code | statusline stdin の `rate_limits.five_hour` / `rate_limits.seven_day`（`used_percentage`、`resets_at`）（[ドキュメント](https://code.claude.com/docs/en/statusline)） | `five_hour` → バケット `five_hour`・種別 `five_hour`、`seven_day` → バケット `seven_day`・種別 `weekly`。枠ごとに別の行で、片方が無いときにもう片方で代用しません。 |
| Codex | `codex app-server` JSON-RPC の `account/rateLimits/read` | `primary` / `secondary` の位置ではなく `windowDurationMins` で分類します。`10080` → `weekly`、`300` → `five_hour`、それ以外の長さ → `unclassified`。バケットは `<limitId>:<ラベル>`（例: `codex:weekly`、`codex:five_hour`、`codex:1440m`）です。`windowDurationMins` が無い枠は読み飛ばします。`limitId` は `rateLimitsByLimitId` のキーごとに 1 つです（無い場合は `rateLimits`、さらに無ければ `codex`）。 |
| Antigravity | agy CLI statusline stdin の `quota` map（[ドキュメント](https://antigravity.google/docs/cli/statusline/)） | payload に期間の長さが無いため、すべてのバケットを `unclassified` とし、バケット ID ごとに 1 行、それぞれのリセット時刻で保持します。 |

Claude Code が `rate_limits` を報告するのは Pro / Max / Ultra の契約者（または spend limit 付き gateway の利用者）だけです。報告はセッションの最初の API レスポンス以降に限られ、リセットを過ぎた枠は消えます。それまでは、そのホストを `missing` と表示します。

Antigravity の `remaining_fraction` は % に換算します。`remaining_amount` は単位が文書化されていないため、量だけを報告するバケットは % を持たず `partial` になります。`reset_time` が RFC 3339 として解釈でき、Unix エポックより後であればそれを使い（`0001-01-01T00:00:00Z` のようなゼロ時刻はプレースホルダーとして扱います）、そうでなければ取得時刻に `reset_in_seconds` を加えます。バケット ID には英数字と `. _ : / -` を使えます（64 バイトまで）。バケットは 1 つずつ検証します。ID や値が不正なバケットは記録しませんが、同じ payload の他のバケットは記録し、拒否したバケットは抑制された hook エラーとして報告します（不正な ID は位置で示し、そのまま表示しません）。

## statusline 取得を有効にする（opt-in）

`traceary hook quota <claude|antigravity>` は statusline stdin を読み、stdout には**何も書きません**。statusline コマンドとして単独で設定しないでください。次のようなラッパースクリプトで、既存の表示コマンドと組み合わせます。

```bash
#!/usr/bin/env bash
tee >(traceary hook quota claude >/dev/null 2>&1) |
  "$HOME/.claude/my-statusline.sh"
```

`~/.claude/settings.json` の `statusLine.command` にこのラッパーを指定します。Antigravity では、`~/.gemini/antigravity-cli/settings.json` から参照するラッパー内で `traceary hook quota antigravity` を使います。既存の `traceary hook antigravity statusline`（使用量の取得）は別コマンドで、引き続き利用枠を無視します。2 つの `tee` プロセス置換で両方をつなげられます。

`traceary hooks install` を含め、statusline 設定を書き換えるコマンドはありません。hook はストアを開く前に stdin を最後まで読むため、ストアが遅くても組み合わせたコマンドを止めません。利用枠を含まない payload ではストアを開きません。エラーは抑制されるため、ストアに問題があってもホストの statusline は壊れません。抑制したエラーを stderr に出すには `TRACEARY_HOOK_DEBUG=1` を設定します。

## Codex を明示的に更新する

```bash
traceary report quota --refresh-codex --codex-timeout 10s --json
```

`--refresh-codex` は、ホスト自身の `codex app-server` を stdio で起動し、`initialize`、`initialized`、`account/rateLimits/read` を送ります。応答を受け取るかタイムアウトになった時点でプロセスを止めます。stdin を閉じ、サーバーの終了を最大 0.5 秒待ってから、プロセスグループごと終了させます（macOS と Linux）。そのため npm の `codex` shim 経由で起動したサーバーも読み取り後に残りません。認証は Codex が保存済みのログインで行います。Traceary はサーバーの stderr を破棄し、rate limit の枠だけを decode します。更新に失敗すると、`codex` エントリに `refresh_error`（`timeout`、`spawn_failed`、`protocol_error`、`usage_unavailable`、`request_failed`）が付きます。保存済みの Codex の値と他のホストは引き続き表示します。

## スナップショットの読み方

`traceary report quota --json` は、`hosts` にホストごとのエントリを 1 つずつ返します。各エントリは保存済みのすべての枠を `windows` に並べ、`binding` の枠を示します。

```json
{
  "generated_at": "2026-12-11T09:00:00Z",
  "stale_after_seconds": 21600,
  "hosts": [
    {"host": "claude", "status": "current",
     "binding": {"host": "claude", "bucket": "five_hour", "window_kind": "five_hour", "status": "current",
       "remaining_percent": 18, "resets_at": "2026-12-11T11:00:00Z",
       "captured_at": "2026-12-11T08:59:00Z", "age_seconds": 60, "source": "claude_statusline"},
     "windows": [
       {"host": "claude", "bucket": "five_hour", "window_kind": "five_hour", "status": "current",
        "remaining_percent": 18, "resets_at": "2026-12-11T11:00:00Z",
        "captured_at": "2026-12-11T08:59:00Z", "age_seconds": 60, "source": "claude_statusline"},
       {"host": "claude", "bucket": "seven_day", "window_kind": "weekly", "status": "current",
        "remaining_percent": 58.8, "resets_at": "2026-12-14T00:00:00Z",
        "captured_at": "2026-12-11T08:59:00Z", "age_seconds": 60, "source": "claude_statusline"}]},
    {"host": "codex", "status": "missing", "refresh_error": "timeout", "binding": null, "windows": []},
    {"host": "antigravity", "status": "partial", "binding": null, "windows": ["..."]}
  ]
}
```

`binding` は、そのホストで最初に上限に達する枠です。`current` な枠のうち `remaining_percent` が最も小さいものを選び、同じ値なら `resets_at` が早いほうを選びます。stale・partial・disabled の枠は binding になりません。`current` な枠が無いときは `binding` が `null` になり、不明な値をホストの残量として表示することはありません。テキスト出力では、ホストごとに binding の枠を先頭に（`binding` と注記して）表示し、続けて他の枠を表示します。`RESETS_IN` 列にリセットまでの時間を表示します。

枠の `status`:

- `current`: % とリセット時刻の両方が分かり、リセットが未来で、取得から `stale_after_seconds`（6 時間）以内です。
- `stale`: 取得から 6 時間を超えたか、リセット時刻を過ぎています。保存値はもう現在の枠を表しません。
- `partial`: ホストが % またはリセット時刻を報告していません。不明な値は `null` で、`0` や `100` にはしません。
- `disabled`: ホストがその枠を disabled と報告しています。

ホストの `status` は、枠が 1 つも無ければ `missing`、全枠の状態が一致すればその状態、一致しなければ `mixed` です。1 つのホストの失敗で他のホストが隠れることはありません。

Gemini CLI は対象外です。

## 保存先

スナップショットは `quota_snapshots` テーブル（migration `000088`。追加のみで、定数時間で作成）に保存します。ホストのバケットごとに最新の 1 行だけを保持し、ホストの枠ごとに別のバケットを使うため、5 時間枠と週次枠は別の行になります。遅れて届いた古い取得値が新しい値を上書きすることはありません。

statusline の payload はホストの直近の API 応答なので、アイドル状態のセッションが古い使用量を新しい取得時刻で報告することがあります。アイドルのセッションが再描画するかどうかに関係なく、古い情報でない取得値だけが保存済みの行を置き換えます。

- 同じ枠の中（相対的な `reset_in_seconds` の揺れを吸収するため、リセット時刻の差が 1 分以内）では、残量 % は増えず、既知の % を未知の値で置き換えません。
- 保存済みの枠がまだ終わっていない間は、すでにリセット済みの枠（またはリセット時刻が不明）の取得値を無視します。
- リセット時刻が後なら新しい枠として置き換えます。リセット時刻が前でもまだ未来なら、ホストがリセットを前倒ししたものとして置き換えます。
- 同じ値は `captured_at` を更新するためだけに最大 1 分に 1 回書き直します。そのため `captured_at` はホストがその値を最後に報告した時刻（ホストが再描画している間は最大 1 分遅れ）で、ホストの API 応答の時刻ではありません。
