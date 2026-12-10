# 週次クォータの取得

[English](./weekly-quota.md)

Traceary は、Claude Code・Codex・Antigravity が各自のファーストパーティな仕組みで報告する週次クォータ（残量 % と次回リセット時刻）を記録できます。最新のスナップショットは `traceary report quota` で読みます。

## プライバシー境界

- Traceary は Cookie、トークン、Keychain、認証情報ファイルを読みません。ログインは各ホストが管理します。
- 保存する行には、ホスト、バケット、期間種別（`weekly` / `unclassified`）、残量 %、リセット時刻、disabled フラグ、取得時刻、取得元だけを含めます。生の payload、アカウント識別子、プラン種別、メールアドレスは保存しません。
- 不正な payload やサイズ超過の payload は、内容をエラーに含めずに拒否します。

## 取得元

| ホスト | 取得元 | 週次ウィンドウ |
| --- | --- | --- |
| Claude Code | statusline stdin の `rate_limits.seven_day.used_percentage` / `resets_at`（[ドキュメント](https://code.claude.com/docs/en/statusline)） | `seven_day` のみを使います。`five_hour` は無視し、代用もしません。 |
| Codex | `codex app-server` JSON-RPC の `account/rateLimits/read` | `primary` / `secondary` のうち `windowDurationMins` が `10080` のウィンドウを使います。位置では判定しません。`rateLimitsByLimitId` のキーごとに 1 行です（無い場合は `rateLimits`）。 |
| Antigravity | agy CLI statusline stdin の `quota` map（[ドキュメント](https://antigravity.google/docs/cli/statusline/)） | payload に期間の長さはありません。バケット ID に `weekly` トークンを含む場合（例: `gemini-weekly`）だけを週次とします。文書化されていない Claude/GPT 共有バケットを含むその他のバケットは、別の `unclassified` 行として保持し、週次としては表示しません。 |

Claude Code が `rate_limits` を報告するのは Pro / Max / Ultra の契約者（または spend limit 付き gateway の利用者）だけです。報告はセッションの最初の API レスポンス以降に限られ、リセットを過ぎたウィンドウは消えます。それまでは、そのホストを `missing` と表示します。

Antigravity の `remaining_fraction` は % に換算します。`remaining_amount` は単位が文書化されていないため、量だけを報告するバケットは % を持たず `partial` になります。`reset_time` が RFC 3339 として解釈できればそれを使い、できなければ取得時刻に `reset_in_seconds` を加えます。

## statusline 取得を有効にする（opt-in）

`traceary hook quota <claude|antigravity>` は statusline stdin を読み、stdout には**何も書きません**。statusline コマンドとして単独で設定しないでください。次のようなラッパースクリプトで、既存の表示コマンドと組み合わせます。

```bash
#!/usr/bin/env bash
tee >(traceary hook quota claude >/dev/null 2>&1) |
  "$HOME/.claude/my-statusline.sh"
```

`~/.claude/settings.json` の `statusLine.command` にこのラッパーを指定します。Antigravity では、`~/.gemini/antigravity-cli/settings.json` から参照するラッパー内で `traceary hook quota antigravity` を使います。既存の `traceary hook antigravity statusline`（使用量の取得）は別コマンドで、引き続きクォータを無視します。2 つの `tee` プロセス置換で両方をつなげられます。

`traceary hooks install` を含め、statusline 設定を書き換えるコマンドはありません。エラーは抑制されるため、ストアに問題があってもホストの statusline は壊れません。抑制したエラーを stderr に出すには `TRACEARY_HOOK_DEBUG=1` を設定します。

## Codex を明示的に更新する

```bash
traceary report quota --refresh-codex --codex-timeout 10s --json
```

`--refresh-codex` は、ホスト自身の `codex app-server` を stdio で起動し、`initialize`、`initialized`、`account/rateLimits/read` を送ります。応答を受け取るかタイムアウトになった時点でプロセスを止めます。認証は Codex が保存済みのログインで行います。Traceary はサーバーの stderr を破棄し、rate limit のウィンドウだけを decode します。更新に失敗すると、`codex` エントリに `refresh_error`（`timeout`、`spawn_failed`、`protocol_error`、`usage_unavailable`、`request_failed`）が付きます。保存済みの Codex の値と他のホストは引き続き表示します。

## スナップショットの読み方

`traceary report quota --json` は、`hosts` にホストごとのエントリを 1 つずつ、それとは別に `unclassified` の一覧を返します。

```json
{
  "generated_at": "2026-12-11T09:00:00Z",
  "stale_after_seconds": 21600,
  "hosts": [
    {"host": "claude", "status": "current", "buckets": [
      {"host": "claude", "bucket": "seven_day", "window": "weekly", "status": "current",
       "remaining_percent": 58.8, "resets_at": "2026-12-14T00:00:00Z",
       "captured_at": "2026-12-11T08:59:00Z", "age_seconds": 60, "source": "claude_statusline"}]},
    {"host": "codex", "status": "missing", "refresh_error": "timeout", "buckets": []},
    {"host": "antigravity", "status": "partial", "buckets": ["..."]}
  ],
  "unclassified": []
}
```

バケットの `status`:

- `current`: % とリセット時刻の両方が分かり、リセットが未来で、取得から `stale_after_seconds`（6 時間）以内です。
- `stale`: 取得から 6 時間を超えたか、リセット時刻を過ぎています。保存値はもう現在のウィンドウを表しません。
- `partial`: ホストが % またはリセット時刻を報告していません。不明な値は `null` で、`0` や `100` にはしません。
- `disabled`: ホストがそのバケットを disabled と報告しています。

ホストの `status` は、週次バケットが無ければ `missing`、全バケットの状態が一致すればその状態、一致しなければ `mixed` です。1 つのホストの失敗で他のホストが隠れることはありません。

Gemini CLI は対象外です。

## 保存先

スナップショットは `quota_snapshots` テーブル（migration `000088`。追加のみで、定数時間で作成）に保存します。ホストのバケットごとに最新の 1 行だけを保持します。遅れて届いた古い取得値が新しい値を上書きすることはありません。
