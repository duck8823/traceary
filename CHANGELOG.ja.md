# Changelog

[English](./CHANGELOG.md)

このファイルは、Traceary の各リリースで何が入ったかを時系列で追いやすくするための changelog です。  
release note と同じ粒度で、版ごとの要点だけをまとめています。

## [Unreleased]

## [v0.55.4] - 2026-12-30

v0.55.4 は、保存に失敗した記録の扱いを修正します。未保存の記録は削除されなくなり、元の時刻のまま保存し直せます。store の混雑で失敗した記録は自動で再試行します。また、大きな store での記録が大幅に速くなりました。store の schema は変わりません (#2622)。

### Fixed

- **あとから再試行で保存した記録に、元の時刻が残るようになりました。** hook が保存できなかった記録は、再試行した時刻で保存されていたため、過去の作業が今日の履歴に表示されていました。今後は hook が記録を受け取った時刻を使います。また、再試行によって実行中のプロセスのセッションが切り替わることがなくなりました。Claude の返答も、transcript ファイルの最新の返答ではなく、その turn の返答を保存します（#2623）。
- **store が大きくなっても、記録が遅くならなくなりました。** これまでは、prompt やコマンドを 1 件記録するたびに、event ごとに 1 行増える attestation ファイル（`traceary.db.attest`）を全部読んでいました。今後は末尾だけを読みます。110 万 event の store で、1 件あたり約 1.2 秒かかっていた処理が約 5 ミリ秒になります。`traceary doctor` は引き続きファイル全体を検証し、ファイル形式も変わりません（#2627）。
- **`doctor --fix` が、未保存の記録を削除しなくなりました。** これまでは、失敗の理由にかかわらず、14 日より古い hook の失敗記録を 1 回につき最大 200 件削除していました。今後は、保存できる内容がないファイルと、別の失敗記録とまったく同じ控えだけを削除します。store の移行待ちが原因で失敗した記録も、小分けにして保存し直せるようになりました。`dead_recoverable` が表示されている間は、もう一度実行してください。移行が残っている間や store の保守中は、再試行の回数を使い切らずに止まります。また、複数の hook が同時に再試行したときに同じ記録が 2 件に増えることがなくなりました（#2624）。
- **store の混雑で失敗した記録を、自動で再試行するようになりました。** これまでは 3 回の試行を数秒で使い切ることがあり、`doctor --fix` を手動で実行するまで保存されませんでした。今後は、10 分後、1 時間後、6 時間後、その後は 1 日ごとに、約 1 週間再試行します。待機中の記録が hook の処理を増やすことはなく、混雑を検出した hook は古い記録の再試行をその時点で止めます（#2625）。

## [v0.55.3] - 2026-12-29

v0.55.3 は、Codex のセッション要約を修正します。Traceary が依頼した要約の保存が、根拠不足で却下されにくくなりました。store の schema と保存済みのデータは変わりません (#2617)。

### Fixed

- **Codex が、依頼されたセッション要約を保存できるようになりました。** Codex の承認レビューからは hook の文面が見えず、依頼の対象セッションと範囲を確認できないため、保存がほとんど却下されていました。依頼はまず新しい `traceary session refine <session-id> --show-request` を実行させ、未対応の依頼をストアから表示します。このコマンドは Codex の sandbox 内で承認なしに動き、何も保存しません。出力は承認レビューからも見えます。sandbox や承認の設定は変わりません。要約が作られていないときの `doctor` の案内にも、承認の却下を原因の候補として加えました（#2616）。

## [v0.55.2] - 2026-12-29

v0.55.2 は、更新後に記録を確認するスクリプトを修正します。Codex のコマンド記録を確かめられるようになりました。記録機能、store の schema、保存済みのデータは変わりません (#2610)。

### Fixed

- **更新後の確認で、Codex のコマンド記録を確かめられるようになりました。** `verify-post-upgrade-live-capture.sh --require-command codex` は、コマンドを実行しないまま記録を求めていたため、必ず失敗していました。今後は 2 回目の読み取り専用 probe でコマンドを実行します。Muse と Gemini では、この確認からコマンドを実行できないため、指定すると理由を示して受け付けません。記録機能そのものには影響ありません (#2611)。

## [v0.55.1] - 2026-12-29

v0.55.1 は、Claude Code の session の記録に関する不具合を 3 件修正します。subagent の終了後も main session の作業が main session に記録され、内部 agent が空の session を残さず、別のディレクトリからも session を再開できます。store の schema は変わりません。空の session が作られなくなるため、store の増加は遅くなります (#2601)。

### Fixed

- **Claude Code の main session の記録が、終了した subagent に入らなくなりました。** これまで prompt・コマンド・transcript は、session が終わるか 24 時間たつまで、直近の subagent に記録されていました。今後は、並列の subagent がある場合も、送信元の session に記録します。subagent の終了通知は、その subagent の子セッションを終了させます。記録済みのデータは書き換えません (#2600)。
- **Claude Code の内部 agent が、空の子セッションを作らなくなりました。** Claude Code は、prompt の提案などのために内部で動かす agent の終了も通知します。これまではそのたびに、開始と終了だけの子セッションが増えていました。今後は記録しないため、store の増加が遅くなります。利用者が起動した subagent は従来どおり記録します (#2602)。
- **別のディレクトリから session を再開できるようになりました。** これまではディレクトリが記録済みのものと違うため開始が拒否され、再試行の後に破棄されていました。再開した session は、記録済みの identity を維持します (#2603)。

## [v0.55.0] - 2026-12-29

v0.55.0 では、別のアプリで作業を続けやすくしました。新しい session には直近の作業の要点が必ず渡り、引き継ぎでは直近の実作業とほかの候補を表示し、検索では Claude Code と Codex がその repository について覚えていることも読みます。Codex には要約の依頼が再び届きます。memory の自動抽出は既定で行わず、代わりに、覚えておくかをエージェントが一度だけ聞けます。macOS Desktop と非推奨の flag 2 つは削除しました。store の schema は変わりません。記録済みの 12 session を再生した比較で、store は v0.54.0 より大きくなりませんでした（#2567）。

### Added
- **`search` と `context --handoff` が、ほかのアプリの記憶も表示するように（#2580）。** Git repository の中では、Claude Code と Codex がその repository について保存している記憶ファイルも読みます。片方のアプリが覚えたことを、もう片方から見つけられます。結果は `HOST MEMORY` として分けて表示し、JSON では `host_memory` に入ります。各項目にアプリ名、ファイル、更新日時が付きます。何も保存せず、ファイルも変更しません。表示した内容は呼び出し元のアプリの記録には残るため、1 アプリ 3 件・全体 2 KiB までとし、引き継ぎでは 16 KiB の残りだけを使います。
- **覚えておくかをエージェントが一度だけ聞けるように（#2583）。** session の要約を書くとき、`session refine --ask` で最大 3 件の事実を挙げ、返答の最後にユーザーへ聞けます。「はい」なら accepted で保存します。「いいえ」と無回答では何も保存せず、同じ事実は二度聞きません。「覚えておいて」と頼んだ事実も、`memory store propose --user-confirmed` で accepted になります。subagent、`claude -p`、`codex exec` では聞きません。質問の記録は既存の要約の中の短い行だけで、テーブル・索引・行は増えません。
- **`context --handoff --json`（#2577）。** session、ほかの最近の session、省いた項目の件数を返します

### Changed
- **hook による memory の自動抽出を既定で無効に変更（#2581）。** すべてのホストと `traceary session --end` が対象です。ある大きな store では約 91,000 件の memory のほぼすべてが自動抽出で、そのうち採用されたものは 1 件もありませんでした。以前の動作（prompt 中の「remember this:」の検出を含む）を続けるには、`~/.config/traceary/config.json` で `memory.auto_extract` を `true` にします。既存の memory は残り、`traceary memory admin extract` と session の要約はこれまでどおりです。キューに残っている抽出の依頼は破棄します
- **session ID なしの `context --handoff` が直近の作業を表示する（#2577）。** これまでは最後に開始した session を表示し、ほぼ空の subagent が選ばれることがよくありました。最後の活動が最も新しく中身のある top-level session を表示し、呼び出し元の Claude Code / Codex の session は除きます。ほかの最近の session も最大 3 件、ホスト・最後の活動時刻・一行の説明つきで並べます。出力は最大 16 KiB です。`--session-id` を指定したテキスト出力は変わりません
- **新しい session に直近の作業の要点を必ず渡す（#2582）。** これまで 2 KB の予算を超える要約は丸ごと捨てていたため、大きな workspace の多くで何も渡っていませんでした。目的・変更点・残りの作業に短縮し、全文を表示するコマンドを添えて渡します。session は開始時刻ではなく最新の活動順に選びます。AI 呼び出しは行わず、渡した文は保存しません

### Fixed
- **`search` がページのそろった時点で止まる（#2579）。** これまでは件数の上限を適用する前に、範囲内の event をすべて読んでいました。新しい順に読み、それより古い event がページに影響しなくなった時点で止まります。結果、並び順、ページングは変わりません。ディスクが混雑した状態の 18 GB の store で、最近の一致が十分にある語は 37〜68 秒から 1〜4 秒になりました。一致がページの件数に満たない語は、これまでどおり全範囲を読みます。索引は追加していません
- **大きな store で `context --handoff` が遅い問題を修正（#2577）。** 1 session の直近コマンドと最新の compact summary を読むために、store 内の同じ種別の event をすべて調べていました。18 GB の store での初回実行は約 19 秒から約 2 秒になりました
- **Codex に refinement の依頼が届いていなかった問題を修正 (#2578)。** 依頼文は `[Traceary]` で始まります。Codex は `[` か `{` で始まる prompt hook の出力を JSON として解釈するため、文面を捨てていました。一方 Traceary は配信済みと記録していました。依頼は `UserPromptSubmit` の `additionalContext` 形式で送ります。`doctor` の `consolidation-conversion` は、過去 30 日に 5 件以上の依頼を届けたのに refinement が 1 件も作られていないホストも警告します。

### Removed
- **macOS Desktop（#2584）。** 読み取り専用の SwiftUI アプリ、`make desktop/test` と `make desktop/app`、対話型アプリの計測計画を削除しました。アプリはソースのみの提供で、リリースに含めたことはありません。`traceary daemon` と `traceary runtime` は試験的なコマンドとして残し、既定のディレクトリも変えません。`traceary report quota` と `doctor --json` の詳細も残します
- **`context --allow-stale` / `--stale-after`（#2593）。** どちらも v0.53 以降は効果のない flag でした。指定すると unknown flag として失敗するため、script から外してください。session の選び方と出力は変わりません。

## [v0.54.0] - 2026-12-28

v0.54.0 では、session の大きさにかかわらず usage を記録し、画像とファイル全文のコピーを監査から省き、ホストの利用枠を表示します。新しいホストのバージョンは、完全一致の一覧ではなく contract で受け入れます。あわせて、agent CLI の起動、出力の受信、停止と、Claude Code の会話の明示的な再開ができる **実験的** な opt-in のローカル daemon を追加します。daemon が自動で起動することはなく、なくても記録は従来どおり動きます。操作できる Desktop は v0.55.0（#2567）へ移しました。

### Added
- **ホストの利用枠（#2512、#2533）。** `traceary report quota` は、ホストの枠ごとに残り %、次のリセット、取得時刻を表示します。Claude Code と Antigravity の値は、opt-in の `traceary hook quota <claude|antigravity>` を通した statusline 入力から取得します。Codex の値は、ホスト自身の `codex app-server` を実行する `--refresh-codex` で取得します。ホスト間の合算はせず、値がない場合は missing と表示します。Traceary が認証情報を読むことはありません。
- **実験的なローカル daemon と管理対象の実行（#2460〜#2467、#2472、#2478）。** `traceary daemon serve` は、所有者だけが使える Unix socket を foreground で開きます。`traceary runtime` は project、worktree、host profile を登録し、daemon が所有する PTY で agent CLI を起動します。再接続できる出力の受信、明示的な入力、サイズ変更、停止ができます。同じ native 会話の明示的な再開に対応するのは Claude Code だけです。公開 TCP port、wrapper、PATH shim はなく、自動の起動・停止・再開も行いません。daemon を止めると所有する agent も終了することがあるため、shutdown は確認を求めます。コマンドと形式は今後変わる可能性があります。実機のスリープ復帰と native の全項目の確認は未実施です。
- **読み取り専用の macOS Desktop（ソースのみ、#2430、#2513）。** `make desktop/app` で、履歴、監査、memory 候補、利用枠をインストール済み CLI 経由で表示する SwiftUI アプリ（macOS 26 以降）をビルドできます。release archive と Homebrew formula には含まれません。

### Changed
- **画像とファイルのコピーを監査から省略（#2560）。** tool 応答内の base64 画像と、Claude の `Edit` / `Write` 応答に含まれるファイル全文のコピーを、サイズの記録に置き換えます。伏せ字にした値に依存し得ない場合は SHA-256 も残します。隣接するテキスト、tool の入力、shell の出力、失敗した呼び出しは従来どおり残します。既存の行は変わりません。
- **ホストを完全一致のバージョンではなく contract で受け入れ（#2516、#2531、#2543）。** 同じ major で contract の最小バージョン以上のホストは、Traceary の release を待たずに受け入れます。未知の contract は引き続き拒否します。`doctor` に `<client>-host-contract` を追加し、Codex が検証済みバージョンから大きく離れると警告します。
- **stale 用 flag は v0.55 まで維持（#2568）。** `context --allow-stale` / `--stale-after` は非推奨の no-op のままです。告知していた削除予定を v0.54 から v0.55 へ変更しました。
- **依存関係と toolchain（#2502、#2504、#2517）。** release は、標準ライブラリのセキュリティ修正を含む Go 1.26.12 でビルドします。

### Fixed
- **大きな transcript で usage の記録が止まる問題（#2557）。** Claude の transcript と Codex の rollout を、`Stop` のたびに先頭から読むのではなく、保存した位置から読みます。以前のサイズ上限を超えた session も再び記録されます。未読分が多い場合は、数回の `Stop` に分けて追いつきます。`doctor` に、未読や停止中の source を示す `usage-capture` を追加しました。
- **subagent の compact が開始の競合として拒否される問題（#2558）。** compact は再登録ではなく記録済み session の継続として扱うため、dead-letter に入らなくなりました。
- **subagent の実行中に root の usage が記録されない問題（#2559）。** Claude と Codex の両方で、通常経路でも replay でも、ホストが示した session に usage を結び付けます。
- **doctor の Codex hook coverage（#2555）。** package に含まれる passive hook を正しく受け入れ、存在しない Codex コマンドを案内しなくなりました。
- **Muse の transcript capability（#2426）。** Muse の transcript 取得を wired ではなく available と表示します。

### Upgrade notes
- 新しいバージョンのコマンドまたは hook が最初にストアを開いた時点で、schema が 87 から 89 へ移行します。`list`、`search`、`report`、`doctor` などの読み取りも含みます。どちらの移行も table と index の追加だけで、既存の行には触れません。テストでは v0.53.0 で移行後のストアの一覧表示と記録ができましたが、downgrade はサポート対象ではありません。戻す可能性がある場合は、新しいバージョンの他のコマンドや hook より前に `traceary store backup create` を実行してください。
- ホストの plugin を binary と一緒に更新し、ホストの session を再起動してください。[アップグレード後の plugin 更新](./docs/release/post-upgrade-plugins.ja.md) を参照してください。

## [v0.53.0] - 2026-10-16

v0.53.0 は session を実行中・終了済みを管理する対象ではなく、ログをまとめる識別子として扱います。記録、再開、遅れて届くログ、handoff は session の終了や経過時間に依存しなくなり、supervisor が所有する one-shot 結果は保護されたままです。あわせて、hook の workspace を capture 時点で固定し、metadata-only の `list --follow` を本文なしに保ち、`doctor --json` に host capability と Codex capture の機械可読な詳細を追加します。

### Added
- **doctor の構造化診断（#2415）。** `doctor --json` は `<client>-host-capabilities`（matrix の `wired` / `available` / `unsupported`、出典、検証日）と `codex-capture`（検査状態、reason、各境界の状態、usage の状態、観測期間、集計値）に、言語に依存しない任意の `details` オブジェクトを追加します。検査していない状態ではゼロで埋めずに集計値を省略し、bounded large-store 経路では `codex-capture` を明示的な `not_inspected` の skip として出力します。既存の check フィールドと exit code は変わりません。これらは hook が記録された証拠であり、プロセスの生存確認ではありません。
- **受け身の lifecycle note（#2393）。** Codex の SessionEnd/Interrupt、Claude の StopFailure、Kimi の Interrupt を、制御出力なしの最小化された固定 note として記録します。Antigravity の完了処理は `fullyIdle` が false または不正な場合に保護します。

### Changed
- **通常 session の log-only grouping (#2401)。** 同一 ID・メタデータの Start は元の開始境界を返し、競合は拒否します。End は個別の明示境界と指定要約の coverage を記録し、終了状態や子孫の cascade を変更しません。manual/context/extract と Active/ActiveOnly 互換検索は記録済み grouping を対象とし、doctor/GC は stale 終了を合成しません。古いローカル終了 marker は capture を抑止しません。native receipt と任意のローカル spool receipt で実際の retry を重複排除し、空の推測 close note を廃止する一方、failure/interrupt は保持します。既存の保存形式・履歴と supervisor 専有の one-shot outcome は維持します。
- **Log-only context と handoff（#2399）。** handoff と compact-only は古い未終了 session を拒否しなくなり、生成する `STATUS` ヘッダーを削除します。identity 選択、記録済み内容、人間のサマリー、生 context JSON オブジェクトは維持します。

### Deprecated
- **Context stale 互換 flag（#2399）。** `--allow-stale` と `--stale-after` は v0.53 の移行期間中、置き換え先のない no-op として受理し、削除予定は v0.54 です。明示指定では集約 `DEPRECATED:` stderr notice を invocation ごとに 1 回出します。内容選択は lifecycle eligibility に依存しなくなるため、機能は失われません。実際の削除には別 PR/checkpoint 承認が必要です。

### Fixed
- **one-shot outcome の supervisor 専有（#2400）。** 通常 end、stale GC/doctor、親 cascade、競合 bundle import は保存済み one-shot 結果や wrapper binding を変更できません。host end/replay は結果を捏造せず ownership 拒否を無害に処理します。プロセスの exit/usage と過去の raw metadata は維持し、自動 completion refinement は生成しなくなります。
- **hook の workspace を capture 時点で固定（#2410）。** spool された hook delivery は capture 時に解決した workspace を保持するため、後の replay で別の workspace に記録されることはありません。
- **metadata-only follow の本文なし化（#2416）。** metadata-only モードの `list --follow` は初回読み取りと各 poll で本文を読みません。NDJSON の形、filter、cursor の意味は変わりません。
- **テストの分離（#2403、#2419）。** bounded large-store doctor の fixture と `doctor --fix` のテストは、repository の checkout に host 設定を書き込まなくなります。
- **SQLite テストの時間計測を分離（#2395）。** ロック競合時の hook 書き込み時間テストを package 内で直列実行し、attestation 検証テストは fixture 初期化後に呼び出し元の期限を開始します。timeout 値、検証条件、本番の競合 retry は変更しません。

### Docs
- **ログをまとめる識別子としての session（#2394）。** 英日の ADR に log-only の方針を記録します。Traceary はログ、event、refinement を記録し、session はそれらをまとめる単位であって、実行中・終了済みを管理する対象ではありません。
- **log-only 移行の検証と復旧（#2402）。** 運用文書に、隔離環境での CLI・native host・復旧の検証結果、Gemini/Kimi の fixture のみ・Muse の echo のみという制約、store 全体の backup からの復旧手順を記録します。

## [v0.52.0] - 2026-09-10

v0.52.0 は、明示的に有効化した Codex consolidation request を非ブロッキング化し、この workflow を支える hook と pre-commit の安全境界を強化します。あわせて、起床注入の既定出力予算を 8 KiB から 2 KiB に縮小します。

### Added
- **Codex の非ブロッキング consolidation prompt (#2379)。** opt-in の `consolidation.codex_prompt_only` は、due request を Stop で記録しつつ consolidation 起因の blocking exit を返さず、次の prompt で境界付き refinement action を 1 回だけ配送します。後続 prompt がなければ request は pending のままで、manual refinement を実行できます。

### Fixed
- **信頼済み Codex plugin hook ownership (#2378)。** hook install は信頼済み Codex plugin route を保持し、競合する重複 route を登録しません。
- **pre-commit の Git environment isolation (#2380)。** staged selection と formatting は committing worktree の context を維持し、test subprocess は Git-local variable を除去するため、fixture repository が実 checkout を変更できません。

### Changed
- **自動要約出力が agent UI を埋めないようにしました（#2376）。** 起床注入の既定出力予算を 8 KiB から 2 KiB に縮小し、オペレータが明示した予算の意味は維持します。consolidation reminder に含める直前 refinement の preview は空白を畳み、240 rune で上限を設けます。保存済み要約は変更しません。

## [v0.51.0] - 2026-09-07

v0.51.0 は offline upgrade の transient 使用量に上限を設け、実サイズ store での VACUUM 時 abort をなくします。テストループも高速・段階化します（parallel safe test、commit 単位の選択、wave E2E evidence）。

### Fixed
- **実サイズ store で offline upgrade が disk と memory を使い果たす (#2347)。** preflight は source + migrated candidate + `VACUUM INTO` 出力（source の 3 倍＋spool＋margin）を予約し、収まらない場合は copy 前に refuse します。apply loop は migration ごとに `TRUNCATE` checkpoint で candidate の WAL を折りたたみ、compaction は `VACUUM INTO`＋candidate への `O_TRUNC` copy-back（publication の inode fence は不変）、dedupe-archive restore は rowid 順 200 行ずつ commit します。`doctor --fix` は実測 footprint（`source`、`peak_owned`/`peak_wal`、`build_ms`）を出し、large-store doc に release ごとの disk budget を記録します。

### Changed
- **parallel-safe unit test と sharded CI job (#2340)。** safe な test を並列化し、CI の test job を shard して feedback を高速化します。
- **staged commit/PR/wave test strategy (#2341)。** commit は staged selector（owning package＋reverse deps）を走らせ、PR は最終 head で full unit suite を保ち、wave E2E は evidence を wave ID・SHA・timestamp に束縛します。

## [v0.50.1] - 2026-09-07

v0.50.1 は patch release です。実サイズの dogfood 実行はリリースゲートではありません。リリースごとの保証は 3 つの scripted gate（plugin refresh identity、live capture、新規 synthetic record/search/refine マトリクス）です。

### Fixed
- **Compact rollback guard（#2329）。** 公開 store が rollback inode の知らないレコードを持っている場合、`store compact rollback` は swap を拒否し、破棄リスク件数を明示します。ack 済みイベントの silent な消失を防ぎます。
- **Doctor muse-plugin 形状（#2362）。** `muse-plugin` チェックは record-nested な `plugins list --json` 形状から identity、有効状態、版、package root を読み取ります。

### Changed
- **Dogfooding 方針（#2349）。** 方針文書は実サイズ実行がゲートではないことを明記し、3 つの scripted gate を指します。新規 `scripts/verify-record-search-refine.sh` が境界付き使い捨て store 上で record / search / session-refine / memory を証明します。
- **依存更新。** actions/deploy-pages 5.0.0 から 5.0.1、modernc.org/sqlite 1.58.0 と anthropic-sdk-go 1.69.0 を含む go_modules 7 件（#2337、#2338）。

## [v0.50.0] - 2026-09-06

v0.50.0 は Traceary CLI とパッケージ済みホスト plugin をすべて **0.50.0** にピンします。Muse Code を native ホストとして追加し、ホストごとの plugin 版保証を維持します。実サイズの operator store での dogfooding はリリースゲートではありません（owner 決定 2026-09-06）。merge 後作業（git tag、GitHub Release workflow 監視、Homebrew formula PR、live plugin refresh）はここに owner 付きで列挙し、リリース準備 PR では実行しません。

### Added
- **Muse Code plugin（#2352, #2353）。** `integrations/muse-plugin/` を同梱します。SessionStart / UserPromptSubmit / PreToolUse / PostToolUse / PostToolUseFailure / Stop / PreCompact / PostCompact と 4 つの共有 skill。`traceary doctor --client muse` は `muse-plugin`（版揃え）に加え `muse-cli` / `muse-hooks` / `muse-skills` を報告します。SessionEnd は購読しません。compact と tool dispatch は宣言のみで未観測 — それらのセルは available / unsupported のままであり、wired の主張ではありません。[Muse Code plugin](./docs/integrations/muse.ja.md) と host coverage matrix を参照してください。

### Changed
- **ホストごとの plugin 保証。** 0.50.0 binary へ upgrade したあと、対応ホスト（Claude, Codex, Gemini legacy, Antigravity, Grok, Kimi, Muse）は版が揃った plugin check を報告するか、明示的な unused-host skip でなければなりません。`scripts/verify-post-upgrade-plugin-refresh.sh` は Muse を含めます。Grok は引き続き `grok-plugin`、Muse は `muse-plugin`（`muse-plugin-version` ではない）を使います。pass+skip の dual-path 許容は Antigravity だけです。古い installed package（`warn`）はゲート FAIL です。

### Docs
- **unsupported と unknown は fail-closed のままです。** このリリースが配線しない、またはもう出荷しないホスト・flag・command は unknown です（非ゼロ、隠れた no-op なし）。matrix の unsupported / available は capture の主張ではありません。CLI **0.50.0** と対応する plugin manifest を揃えてください。古い plugin とこの binary（またはその逆）の混在は doctor WARN かつ plugin-refresh ゲート FAIL です。

### Release operations (not in this PR)
- `v0.50.0` を tag して push — merge 後の release workflow owner。
- tagged release workflow を監視し `gh release view v0.50.0` を確認 — 同じ owner。
- Homebrew formula PR（`maintenance/homebrew-v0.50.0`）を merge し `brew upgrade traceary` が 0.50.0 を出すことを確認 — 同じ owner。
- 公開 binary が PATH に乗ったあとの live plugin refresh — 同じ owner。

## [v0.49.0] - 2026-09-06

v0.49.0 は削除リリースです。search、archive / retention-plan、memory graph、degraded refinement、およびそれらが連れていく flag のユーザー可視な振る舞いが変わります。store の upgrade は明示的な offline 経路だけです（review 済み copy への `traceary doctor --fix`）：candidate rewrite、catalog 順 suffix 078–086、verification、atomic publish、rollback 保持。通常の store open は pending を報告して戻り、この作業は行いません。

### Removed
- **耐久 search index はなくなりました。** phrase search が動きます。旧 index では扱えなかったハイフン付き語も含みます。結果は session refinement を先に、raw record の unindexed scan を次に見ます。大きな store では 1〜2 秒かかることがあります（#2318, #2319）。
- **archive package と retention-plan 機能はなくなりました（#2326）。** `store compact --archive` / `--archive-verify` / `--archive-restore`、20 個の archive/retention flag、`hook archive_auto`、`config.json` の `retention.mode=archive_then_gc` は hidden no-op ではなく unknown です。既存 archive package の取り出しは Traceary 0.48.2 です。この binary に converter はありません。
- **memory graph はなくなりました（#2327）。** domain model、usecase、datasource、GC target `memory_edges`、bundle export writer は削除です。`bundle import --orphan-edges` は unknown flag です。残 edge の取り出しは 0.48.2 に pin します。
- **degraded refinement はなくなりました（#2325）。** orphan consolidation が機械的に作っていた経路は discard 機構ごと削除され、refinement は agent が書いたものだけです。
- **`store compact` から消えた flag**: `--projection-rebuild`、`--projection-abort`、`--index-family-bytes`、`--decoded-bytes`、`--recent-age`、`--lock-time`（#2319, #2320）。残る compact surface は `--db-path` と `--work-dir` です。
- **usage report から lineage 帰属が消えます（#2317）。** repository、ticket、pull-request 番号、batch id、packet bytes、tool-output bytes は usage report から消えます。observation 本体と host / run id は残ります。
- **新しい bundle は `run_lineages` と `memory_edges` entry を出しません。** ゼロ行の legacy entry は import できます。行があるものは件数と 0.48.2 の取り出し手順を出して原子的に拒否します。
- **残っていた互換 surface を削除します（#2322）。** offline migration 86 は非 NULL 値を拒否したあと `event_metadata_projection.legacy_source_hook`（と CHECK）を DROP し、両方の trigger を列なしで作り直し、`minimum_reader_version` を 42 に上げます。initialize が既に保証する対象への runtime capability probe は削除です。`maximum_payload_format` は #2323 で既に削除済みです。

### Changed
- **store が縮むのは明示的な upgrade を通したときだけです。** DROP はページを freelist へ移します。ファイル自体が縮むのは candidate が rewrite されて publish されたときです。通常の open はこの作業を行いません。pending を報告して戻ります。リリース PR のサイズは operator store の copy で測った値です（freelist 回収と物理ファイルサイズを分け、payload codec 削除による増加も含む）。約束の数字ではありません。
- **live store から行を消すには明示的な bound approval が必要です。** 残っているデータを壊す削除では `traceary doctor --fix` は止まり、失われる内容を出します。その store / run / set digest に対する `--approve-drop N:<hex>` および/または `--approve-unavailable-retention M:<hex>` のあとだけ進みます。
- **downgrade はサポートしません。** `minimum_reader_version` が上がり、古い binary は誤読せず store を拒否します。
- **search-projection サブシステムを削除します（#2319）。** offline migration 80 が 13 表と未読の `search_projection_recent_fts` を DROP し、`minimum_reader_version` を 36 に上げます。適用は #2328 の verified candidate 上で、store open では走りません。
- **report usage は repository/ticket/PR/batch 帰属と packet/tool byte のために `run_lineages` を結合しません（#2317）。** 集計キーは `{provider,engine,model}` と `{engine}`。observation の `run_host`/`run_id` は残します。
- **forward migration 079 は `usage_observation_runs` を FK なしで rebuild したあと `run_lineages` を DROP し、`minimum_reader_version` を 35 に上げます（#2317）。** 空 store は inline bootstrap。非空 store は #2328 candidate 上で `traceary doctor --fix`。残行は `--approve-drop N:<hex>` なしでは止まります。
- **archive package と retention-plan surface を削除します（#2326）。** offline migration 84 は空の `archive_segments` を #2328 candidate 上で DROP し、`minimum_reader_version` を 40 に上げ、非空テーブルは件数と 0.48.2 の restore/export 手順を出して拒否します。
- **memory graph を削除します（#2327）。** offline migration 85 は空の `memory_edges` を #2328 candidate 上で DROP し、`minimum_reader_version` を 41 に上げ、非空テーブルは件数と 0.48.2 の `bundle export` 手順を出して拒否します。

## [v0.48.2] - 2026-08-30

### Fixed
- **書き換え成功後の search-projection complete は、store-open を 1s のバッチ `WallTime` に計上しない（#2304）。** Resume inspect は呼び出し元 context のまま。各 Select/Apply は ping 後に `StoreWorkContext` で WallTime を開始するので、数 GiB の open が Query/Apply を期限切れにできない。既定 WallTime は 1s のまま。store サブコマンド追加なし。親 #2307 は open のまま。
- **大きいストアの `doctor` が bounded path で `consolidation-conversion` を出す（#2305）。** 7 日の asked-versus-refined 検査は 2 GiB 早期 return で落ちず、`mode=metadata_only_large_store` で `pass`/`warn`（未設定時だけ明示 skip）になる。読み取りは O(1) の `mode=ro`（`busy_timeout(0)`、coordinated lease なし）。その早期 return 後の他 inspect は明示 skip。スキーマ変更なし。親 #2307 は open のまま。
- **plugin-cache WARN は古い cache 版を消す前にホストを再起動するよう伝える（#2306）。** 両 locale と `docs/release/post-upgrade-plugins` の対が、再起動→削除の順を示す。稼働中セッションが削除済み snapshot へ書き続けない。親 #2307 は open のまま。

## [v0.48.1] - 2026-08-29

### Fixed
- **書き換え成功後に search-projection complete が timeout しても、`store compact` は `compact_strategy` JSON を出す（#2298）。** `Compact()` は書き換え結果と projection エラーを同時に返す。Resume inspect は 1s のバッチ `WallTime` ではなく呼び出し元 context で ping する（数 GiB の read-only store を 1s では開けない）。store サブコマンド追加なし。親 #2300 は open のまま。
- **in-place `store compact` は earliest `events.created_at` が空の orphan 候補を飛ばす（#2296）。** 空文字は NULL ではないため、discovery が RFC3339 parse で落ちて mechanical cover 全体が止まっていた。スキーマ変更なし。store サブコマンド追加なし。親 #2300 は open のまま。
- **replica 領域不足のあとの in-place compact エラーを捨てず wrap する（#2293）。** オペレータは in-place 失敗と replica 側の空き不足の両方を見る。store サブコマンド追加なし。親 #2300 は open のまま。

### Docs
- **session-keyword / fingerprint プロジェクション表の `WITHOUT ROWID` 変換（#2266）は計測済み no-go としてクローズする。** #2265 の完了ゲートはオペレータ store copy で `state=complete` に達していないため、変換は出荷しない（filed の go/no-go であり、スコープ削減ではない）。記録した FAIL: `docs/release/v0.48.0-projection-completion-evidence.json`（cleanup leftover-page の timeout。family 10,481,233,920 B = 目標 1,464 MiB の 6.83 倍）と、その後の copy 実行（iteration 61、`inspect projection before resume: failed to ping read-only SQLite DB: context deadline exceeded`。family 8,427,220,992 B = 5.49 倍）。スキーマ変更なし。store サブコマンド追加なし。親 #2300 は open のまま。

## [v0.48.0] - 2026-08-29

### Added
- **due な refinement 依頼を Gemini / Antigravity / Grok と Codex の prompt 第二経路でも届ける（#2276）。** 仕事量トリガー（`min_commands` 20 / `stop_cadence` 8）と #2273 ledger は変えない。Claude / Codex / Kimi の `Stop` は従来どおり exit 2。Codex `UserPromptSubmit` は plain text（exit 0）。Gemini `BeforeAgent` は `additionalContext` JSON を 1 オブジェクトだけ書く。Antigravity `Stop` は ledger 行が書けたときだけ `{decision:continue,reason}`。Grok `Stop` は `{decision:block,reason}` を書き **常に exit 0**（docs.x.ai は `Stop` を passive と記述。changelog v0.2.107 2026-07-20 と local user-guide は envelope を名指し。host 受容は未検証）。Stop envelope と prompt context は `additional_context` token を共有し、channel は `(client, delivery)`。スキーマなし、SKILL.md 編集なし、store サブコマンド追加なし。rollback は `consolidation.min_commands: 0` または `consolidation.stop_cadence: 0`。親 #2263 は open のまま。
- **consolidation 依頼を metadata-only の ledger に残す（#2273）。** 各依頼は session、client、pressure、threshold、再依頼フラグ、delivery path を記録する。`traceary session refine` は直近 request に outcome を stamp する。`doctor` は直近 7 日のホスト別 asked-versus-refined を出す。store サブコマンドは増やさない。親 #2263 は open のまま。
- **projection-rebuild 完了ゲートがオペレータ copy 上で body-free JSON を残す（#2265）。** `scripts/verify-projection-completion.sh` は bounded な `store compact --projection-rebuild` を駆動し（`~/.config/traceary/` は拒否）、`wall_seconds`、lifecycle 遷移、`family_bytes.by_table`、doctor 行を記録する。完了しない rebuild は lifecycle 状態と理由付き FAIL として記録し、skip しない。family bytes と 1,464 MiB 目標の比較は記録のみで、ゲート条件にはしない。親 #2263 は open のまま。

### Changed
- **Stop-hook の consolidation は仕事量ベース（`min_commands` 20 / `stop_cadence` 8）になり、body バイトでは発火しない（#2274）。** main セッションは `covers_to` 以降の `command_executed` が 20 件に達すると依頼される。最初の依頼に cadence 窓は不要。再依頼は直近 request の後に transcript が 8 件必要（refine outcome を問わない）。サブエージェントセッションは依頼しない。`stop_hook_active` は引き続き抑制する。`consolidation.threshold_bytes` はパースして無視し、明示時はプロセスあたり 1 回 `[WARN]`。次の minor で削除。cadence / count の lookup 失敗は fail-closed（依頼しない）。ledger insert は fail-open（依頼は届ける）。スキーマ変更なし。親 #2263 は open のまま。
- **既定の `store compact` が未 refine の破棄対象へ機械要約を書いて本文を破棄する（#2268）。** `--force` は削除（unknown flag。渡しているスクリプトは失敗する）。opt-out は `--refuse-unrefined` のみ。一部だけ fold 済みのストアも、残りを同じ run で被覆する。JSON は既存カウンタを残し `covered_sessions`、`discarded_body_bytes`、`steps.mechanical_cover` を追加する（`bytes_reclaimed` は 0。cover は認可、解放は discard）。`unrefined_remaining` はゼロ前提ではなく cover 後の計測。`discarded_body_bytes` は破棄直前の認可済み本文サイズであり `bytes_before - bytes_after` ではない。スキーマ変更なし。親 #2263 は open のまま。
- **読み取り専用ツールの audit は出力本文ではなくアクセス metadata を保存する（#2267）。** 分類済みの成功した file-read / list / grep（Claude `Read`/`Grep`/`Glob`/`NotebookRead`/`WebFetch`、Grok `read_file`/`grep`/`list_dir`、Kimi `Read`/`Grep`/`Glob`/`ReadMediaFile`）は `{paths, bytes, sha256, truncated}` を `command_audits.output_metadata` に残し、`output_text` は空にする。mutating ツール、shell、MCP、失敗・denied の読み取り、手動の `traceary audit` は従来どおり全文を保存する。Codex の read ツールは未確認のため allowlist に入れない。Gemini の名前は前方互換のために分類するが、現行 AfterTool matcher では届かない。`audit.max_output_bytes` は成功した読み取り専用ツールには効かない。履歴行は書き換えない。archive v1 セグメントは新しい列を落とす。親 #2263 は open のまま。

### Fixed
- **Stop-hook の consolidation 依頼はセッションあたり 1 回で、`stop_hook_active` を尊重する（#2275）。** payload に `stop_hook_active: true` がある Stop — hook 自身が引き起こした継続 — は exit 2 にせず、open な `consolidation_requests` 行があるセッションは refinement が stamp するまで再依頼しない（#2272 は未 refine セッションあたり平均 4.8、最大 31 の追加 Stop を計測）。reason は `traceary-session-refine` skill 名と、実行可能な `traceary session refine <id> --covers-to <event-id> --summary "…" --produced-by agent` 1 行を載せ、ledger が記録する latest event id と同じ id を解決する。Kimi の payload 正規化は `stop_hook_active` を残すので native の `hook kimi stop` 経路も対象になる。ledger の失敗はすべて fail-open で依頼は届ける。ホスト向けコメントと `consolidation.threshold_bytes` の doc 行は実メカニズム（3 ホストとも exit 2 + stderr、`decision` envelope なし）と実除外（Gemini, Antigravity, Grok）を述べる。スキーマ変更なし。親 #2263 は open のまま。
- **reclaim trailer はファイルサイズではなく free page を見る（#2270）。** `TRACEARY: ストアに回収できる領域…` は `PRAGMA freelist_count × page_size`（`doctor` が `reclaimable=` として出すのと同じ O(1) signal）が `compact.reclaim_warn_bytes`（既定 1 GiB）以上かつストアの 10 % 以上のときだけ出て、その量を表示する。freelist が空の 14 GiB ストアが `doctor` の `reclaimable=0 B` PASS と矛盾しなくなった。回収可能なのが free page ではなく破棄可能な transcript 本文であるストアは trailer では促さない。その見積もりは `traceary store compact --dry-run` と `doctor` のまま。doctor の閾値・文言・dbstat 経路は変えていない。親 #2263 は open のまま。
- **`session_workspace_observations` を attribution key あたり 1 行へ畳む（`doctor --fix` が offline migration 76 を適用）（#2269）。** 実行時書き込みは UPSERT で `observation_count` を進め、同一 delivery+fingerprint の連続 exact redelivery は増やさない（A→B→A は増やす）。catch-up は event ごとの anti-join ではなく降順 frontier。`CoveredEvents` / `MissingEvents` は per-event join ではなく frontier の bookkeeping。upgrade 後は `traceary doctor --fix` まで書き込みが止まる（035 / 045 と同じ）。GC は session 行も event 行も無い observation を削除する。親 #2263 は open のまま。
- **`store compact` が compact 内部の `event_content_dedupe_archive` 行（`compact-copy-filter-*`）を committed candidate から外し `steps.dedupe_archive` を報告する。残 run は doctor の `dedupe-archive-runs` で一覧し、in-place fallback では rollback inode がないため内部 dedupe を行わない。operator quarantine の期限切れは RFC3339 文字列ではなく instant 比較（#2262）。** 親 #2263 は open のまま。
- **`store compact` が残っている `command_audits` テキスト列を payload codec で符号化し `steps.audit_encode` を報告する。到達不能だった `PayloadBackfillDatasource` を削除（migration 054 のテーブルは未使用のまま残す）（#2264）。** 親 #2263 は open のまま。
- **terminal な search-projection 世代が derived 行を reclaim する (#2261)** — `failed` / `abandoned` 世代は、後続 rebuild が complete するまで keyword / fingerprint 行を残し続けない。`traceary doctor --fix` と既定の `store compact` が lock / wall 予算でページ削除し、status / doctor は active のみのゼロとは別に terminal 件数を出し、compact JSON は `steps.projection_reclaim` を含む。親 #2263 は open のまま。
- **post-upgrade live-capture gate が Claude と Antigravity を probe する (#2259)** — `scripts/verify-post-upgrade-live-capture.sh` は使い捨て store に対して `claude --print --permission-mode plan` と `agy --mode plan --print …` を実行し、`session_started` / `prompt` を必須にする。缶詰の `--skip …='no headless probe in this gate'` は廃止。Gemini は従来どおり `IneligibleTierError` の理由付き skip。親 #2263 は open のまま。

### Docs
- **session-keyword / fingerprint プロジェクション表の `WITHOUT ROWID` 変換（#2266）は計測済み no-go として延期する。** #2265 の完了ゲートは 14 GiB のオペレータ store copy で `state=complete` に達しない。rebuild は cleanup 中に終了し（`query cleanup leftover page: context deadline exceeded`）、index family は目標 1,464 MiB に対しておよそ 9.4 GiB のまま残る。計測は `docs/release/v0.48.0-projection-completion-evidence.json`。変換は出荷せず、#2266 は open のまま。

## [v0.47.1] - 2026-08-21

### Fixed
- **Grok 1.0.5 は user-level command hook で記録する (#2252)** — Grok inspect に並ぶ plugin（`hookType=file`、event `(plugin)`）は dispatch ではない。installer と doctor が `~/.grok/hooks/traceary.json` を保持する（`traceary hooks install --client grok --global`）。隔離した使い捨て store での `grok -p` は `session_started` / `prompt`（tool 実行時は `command_executed` も）を記録する。`session_ended` は合成しない。親 #2251 は open のまま。

### Added
- **post-upgrade live-capture gate を追加 (#2253)** — plugin-version の PASS は capture ではない。`scripts/verify-post-upgrade-live-capture.sh` は identity を再実行したうえで、隔離した使い捨て `TRACEARY_DB_PATH` から `session_started` と `prompt` を必須にする。Gemini の `IneligibleTierError` は silent pass ではなく理由付きの skip。親 #2251 は open のまま。

## [v0.47.0] - 2026-08-21

### Fixed
- **大きいストアの `doctor --fix` が共有の 45 秒 wall を守る (#2231)** — requeue と drain がそれぞれ新しい 45 秒 deadline を取らなくなる。各レコード claim の前に wall を確認し（進行中の replay は最後まで実行: 1 レコード分の余裕）、action は常に `remaining=` を報告する。apply wall 消費後の auto-fix は `skip: doctor --fix wall exhausted` と出す。親 #2230 は open のまま。
- **`grok-transcript` の `doctor --fix` が残留 job を報告する (#2232)** — drain 後に queue を再走査し、Action に `remaining=` / `failed=`（attempts>0）を出す。failed job は operator の対応のため残す。成功した relaunch が完全 drain に見えなくなる。親 #2230 は open のまま。
- **`grok-hooks` が一覧表示だけの plugin を PASS にしない (#2233)** — Grok 1.0.5 の `inspect --json` で plugin manifest の `hooks[]` エントリ（`hookType=file`、event `(plugin)`）は dispatch された hook ではなく一覧表示。user-level hook だけが dispatch される場合、plugin hook は install 済みだが dispatch 一覧に無いと WARN する。親 #2230 は open のまま。
- **`kimi-hooks` が Kimi Code 0.38.0 `-p` で SessionEnd 未観測を WARN する (#2234)** — manifest は 10 event すべてを宣言するが、`-p` セッションは `session_started`/`prompt`/`transcript` のみ記録し `session_ended` は発火しない。doctor は検証済み 10 event カバレッジを主張せず、matrix は SessionEnd を available（未検証）のまま。親 #2230 は open のまま。
- **session が既に終了している Claude SessionEnd cancellation marker を resolved に分類する (#2235)** — 大きいストアの filesystem inspect が nil の session lookup を渡さなくなる。bounded な `EndedSessionInspector`（`mode=ro`、session-id で `sessions` 主キーを参照。event body や dbstat は読まない）がそうした marker を Resolved に分類し、既存の `--fix` cleanup の対象にする。ended session 行の無い marker は従来どおり actionable。親 #2230 は open のまま。
- **Gemini の ineligible-tier アカウントを verified prompt capture と誤読させない (#2237)** — `gemini-host-eligibility` は `IneligibleTierError` で WARN（FixCommand なし）。Gemini の `prompt` cell は `wired` のまま ineligible-tier の caveat を付ける。eligible なアカウントは引き続き capture する。Google アカウントの eligibility は Traceary では変更できない。親 #2230 は open のまま。
- **Claude `--scope local` の leftover install に operator 向け FixCommand を追加 (#2236)** — `claude-plugin-local-leftovers` WARN が `traceary doctor --fix --dry-run --client claude` を表示する。dry-run は leftover path をすべて一覧し、apply は print だけの no-op。Claude の inventory は引き続き書き換えず、user-scope / marketplace install には触れない。親 #2230 は open のまま。
- **Codex `codex exec` probe に trusted git directory 要件があることを文書化 (#2238)** — ドキュメントがホスト側エラーの正確な文言（"Not inside a trusted directory and --skip-git-repo-check was not specified."）と、動作する probe の形（`-C <git-root>` と使い捨て `TRACEARY_DB_PATH`。`--skip-git-repo-check` や `-a never` は使わない）を示す。smoke の runtime probe は git root への `-C` を維持し、hook 書き込みを使い捨て store に隔離するようにした。Codex 向けの `session_ended` 合成は引き続き行わない。親 #2230 は open のまま。

### Docs
- **Markdown と landing HTML を現行 CLI と 2026-08-21 probe に揃えた (#2239)** — 検証コマンドは `traceary list --kind …` / `--failures`（`list events` サブコマンドは存在しない）。host-coverage matrix の Verification 列は `matrix.json` から再生成。Grok/Kimi の probe note は plugin 0.46.0 を示す。landing の matrix は Grok 1.0.5 の cell を available（plugin hook 非 dispatch）とし、Kimi の未観測 SessionEnd の記載を落とす。integration ガイドは Grok/Kimi の hook 群を live 検証済みではなく「宣言」と呼ぶ。`doctor --fix` の spool drain は共有 45 秒 wall 配下の 200 件 round として記載。runtime や doctor の挙動は変更なし。親 #2230 は open のまま。

## [v0.46.0] - 2026-08-21

### Fixed
- **大きいストアの `doctor --fix` が dead letter 再キュー後に hook spool を drain する (#2207)** — 再キューしたレコードを pending のまま残さず同じ run で drain する。`doctor --inspect` は filesystem metadata のまま（dbstat なし）。親 #2208 は open のまま。
- **Grok の doctor がローカル plugin Source 欠落で FAIL し、coverage が Grok 1.0.5 plugin hooks を wired ではなく available と記録する (#2209)** — 削除済み source が PASS しなくなる。`session_ended` の合成はしない。親 #2208 は open のまま。
- **`memory inbox cleanup` / `list --quality low --limit N` が hygiene ヒットを最大 N 件選択する (#2210)** — hygiene が候補を列挙しているのに cleanup が 0 件を返さなくなる。親 #2208 は open のまま。
- **Kimi の `session_ended` を 0.38.0 の `-p` では available に降格 (#2206)** — plugin は SessionEnd を宣言したままだが、host が発火しない境界を合成しない。親 #2208 は open のまま。
- **stale-processes の WARN が stale バイナリに 15 分の age floor を設ける（`version=unknown` を含む） (#2211)** — hook 実行時間分の子プロセスは WARN しない。引退した `mcp-server` プロセスには floor なし。親 #2208 は open のまま。
- **Codex runtime smoke probe が `exec -s read-only` を使う (#2213)** — 拒否された `-a never` フラグを廃止。probe は opt-in のまま。親 #2208 は open のまま。
- **doctor の FixCommand / hint を upgrade 後の docs に揃える (#2214)** — Claude は `claude plugin update traceary@traceary-plugins` を提案。Gemini は `gemini extensions update` ではなく install script を指す。親 #2208 は open のまま。
- **Gemini install script が既存の hooks install を skip し `--project-dir` を repo ルートに pin する (#2215)** — 追跡中の `.gemini/settings.json` への key 順だけの書き換えをしない。親 #2208 は open のまま。
- **`report --limit` が `list --limit` ではなく page-size エイリアスだと警告する (#2216)** — 廃止予定のエイリアスが通知を出す。report の JSON は不変。親 #2208 は open のまま。

### Added
- **doctor が削除済み worktree の Claude `--scope local` leftover install を報告 (#2212)** — additive かつ store-independent な `claude-plugin-local-leftovers` check が `~/.claude/plugins/installed_plugins.json` だけを読み、project ディレクトリが消えた enabled な local Traceary 行の件数と上限付きサンプルを WARN します。auto-fix なし。Claude の inventory は書き換えず、user cache の `claude-plugin-cache` / `claude-plugin-version` は PASS のままです。親 #2208 は open のままにします。

## [v0.45.0] - 2026-08-20

### Fixed
- **`doctor --fix` がその run の accepted compact rollback copy だけを prune する (#2184)** — in-flight の `*.work-journal` は削除しない。放棄 leftover journal は掃除するか surface する。compact の stdout JSON は不変。`committed` での自動削除はしない。親 #2188 は open のまま。
- **idle 後の最初の CLI `search` が complete な post-v0.44.1 generation で 83s first-open を再現しない (#2185)** — 再計測。残る first-open は warm と同程度。検索 JSON 形は不変。親 #2188 は open のまま。
- **hook spool backlog が bounded な `doctor --fix` 内で drain する (#2151)** — 既存の wall-clock 内で drain round を追加。counter JSON 形は不変。親 #2188 は open のまま。
- **`doctor --fix` が後から `session_ended` に達した Claude SessionEnd cancellation marker を片付ける (#2153)** — 14d より古い marker は GC。session ごとに newest を残す。未終了 session は残す。親 #2188 は open のまま。
- **doctor の spool 件数が単位を明示し、store hint に `--db-path` を付ける (#2154)** — metadata-only は files。full doctor は decoded records と filesystem pending files。store-independent check はそう書く。親 #2188 は open のまま。
- **doctor が古い Traceary バイナリと引退した `mcp-server` プロセスを WARN する (#2155)** — pid、version、age、reap 案内。無いときは silent PASS。対象バイナリは exec しない。親 #2188 は open のまま。
- **hygiene scan が保存済みの pre-v0.43 echo candidate を retro-hide する (#2152)** — `low_quality_candidate` が #2112 echo 検出器と #2020 structural-non-prose を extracted / compact-summary / remember-intent payload echo に適用。cleanup の dry-run は列挙、`--apply` は reject。親 #2188 は open のまま。
- **Gemini extension install が uninstall の前に既存 package を退避する (#2156)** — 各 `gemini` 呼び出しは `TRACEARY_GEMINI_TIMEOUT` で打ち切る。失敗・timeout は copy を復元。`--ref` が checkout と一致するときは checkout から入れる。親 #2188 は open のまま。

### Docs
- Codex の headless refresh が local-path marketplace root を説明する（`codex plugin marketplace list` のあと sync と `codex plugin add traceary@traceary-marketplace`）（#2157）。親 #2188 は open のまま。
- Claude plugin update が headless の `claude plugin update traceary@traceary-plugins`（user / local scope）を説明する（#2158）。親 #2188 は open のまま。

## [v0.44.1] - 2026-08-20

### Fixed
- **既定の `store compact` が戻る前に search-projection を complete まで載せる (#2163)** — exclusive lease は rewrite と projection `complete` のあいだ保持する。同一プロセスの exclusive 保持者は 2 度目の LOCK_SH なしで SQLite を開く。compact の stdout JSON は不変。親 #2187 は open のまま。
- **オペレータ CLI が既に current な schema で 1 秒の SQLITE_BUSY に落ちない (#2186)** — catalog 適用済みなら migrate は DDL を飛ばす。`search` / `report` / `list` は SQLITE_BUSY を 15 秒までリトライする。hook の `sqliteBusyTimeout` は 1000 ms のまま。検索 JSON 形は不変。親 #2187 は open のまま。

## [v0.44.0] - 2026-08-19

### Fixed
- **`--client hook` が 8s の hook soft deadline を継承しない (#2174)** — hook 呼び出しは `hook` サブコマンドだけ。`report --client hook` は通常 CLI コンテキスト（signal のみ）。親 #2126 は open のまま。
- **必須 trigram が無く cutover 後 tail も空の filterable no-match が workspace イベントを歩かない (#2178)** — 候補は `sequence > high_water` だけ。空 tail は即 empty。非空 tail は sequence PK を MATERIALIZED してから events に JOIN。decode が match 権威のまま。親 #2126 は open のまま。
- **必須 trigram が無い filterable no-match は fingerprint の GROUP BY を省略する (#2176)** — 3-gram AND は posting が 1 つでも空なら一致しない。候補 SQL は cutover 後 tail だけ。decode が match 権威のまま。親 #2126 は open のまま。
- **complete な search-projection が store open で cutover 後 tail を inventory する (#2173)** — いまは `sequence > high_water` を fail-open decode している。complete 世代の CatchUp が bounded な tail に fingerprint を書き `high_water` を進める（rebuild しない）。decode が match 権威のまま。親 #2126 は open のまま。
- **フィルタ可能な session 検索が全 summary を LIKE 走査しない (#2170)** — 候補は `search_projection_session_keywords`（`idx_search_projection_session_keywords_by_kw`）。フィルタ/ソートは `sessions.started_at_norm`。短い unfilterable クエリは summary LIKE のまま。検索 JSON 形は不変。親 #2126 は open のまま。
- **ストア Initialize が workspace-observation catch-up でイベント履歴を歩かない (#2169)** — 0 行バッチ後は `workspace_observation_catchup_state.exhausted` で以降の open を飛ばす。残バッチは `created_at_norm DESC`（`ts_norm(created_at)` ではない）。親 #2126 は open のまま。
- **フィルタ可能な no-match 検索が inventory 済みイベント履歴を歩かない (#2167)** — fail-open は cutover 後の `sequence > high_water` tail だけ。fingerprint の無い inventory 行は飛ばす。decode が match 権威のまま。親 #2126 は open のまま。
- **compact 後の非 payload 増幅: 置き換え済み events index を落とし、session-keyword の evict 免除を名指しする (#2129)** — migration `000071` が `idx_events_created_at` など生 `created_at` 系 5 本を DROP（読者は `created_at_norm` 系のまま）。`search_projection_session_keywords` は index-family 予算に計上し evict しない。`doctor` の `search-projection-budget` WARN がそのファミリを名指しする。親 #2126 は open のまま。
- **フィルタ可能な `search` が fingerprint 適用のためにイベント全履歴を歩かない (#2127)** — 候補は `literal_search_fingerprints`（`idx_literal_search_fingerprints_by_fp`）と cutover 後 / 未 inventory の tail。decode が match 権威のまま。pre-filter は fail-open。短い unfilterable クエリは events walk のまま。検索 JSON 形は不変。親 #2126 は open のまま。
- **`report` の期間ロードがフィルタ列を `ts_norm` で包まず、OFFSET 再走査もしない (#2128)** — sessions / usage に `started_at_norm` / `observed_at_norm` を永続化（`events.created_at_norm` と同じ語彙形）。ページは `LIMIT/OFFSET` ではなく keyset `(norm, id)`。usage workspace tally は usage ページと同じ期間を数える（JSON 形は不変。窓外の行は値が減ることがある）。空の norm はストア open 時のバッチ catch-up で埋める。親 #2126 は open のまま。
- **exclusive-wait の timeout が compact の rewrite を打ち切らない (#2161)** — 5 分の wait context は exclusive acquire だけに使い、acquire が返った時点で cancel する。inspect / plan / copy / swap は呼び出し元 context のまま。親 #2126 は open のまま。
- **compact が exclusive 待ちのあいだ extract worker が退避する (#2150)** — exclusive wait の前に lease ファイル隣へ compact-pending marker を書く。worker は現在の job を終えて次を開始しない。exclusive timeout は可能なら `lsof` で holder（`pid=` / `command=`）を名指しする。default exclusive wait は 5 分で、進行中の extract 1 件が終わる余地を残す。親 #2126 は open のまま。
- **共有 store-lease の取得が有界になり、同一プロセスの exclusive self-deadlock は fail-fast する (#2149)** — shared acquire は exclusive と同じ 60s default（呼び出し元 deadline が優先）で wait 行を出す。同一プロセスが exclusive を持っている場合は lock path を出して即失敗する。pre-copy 窓（`inspect_gate` / `exclusive_lease` / `inspect_reclaim` / `plan`）と `planned` で、`copy_intent` 前の stall が見える。親 #2126 は open のまま。

## [v0.43.0] - 2026-08-18

### Fixed
- **中断した `store compact` が次の実行を壊さない (#2118)** — publication 前 journal（`planned` / `copy_intent` / `copy_retry_intent` / `candidate_prepared`）で source identity が動いていれば abandon（candidate 削除）し、同じ呼び出しで新規 plan。`doctor` は進行中 journal を WARN、`--fix` は同じ abandon。`swap_intent` 以降は変えない。構築中の SIGINT は best-effort で `abandoned` を journal する。
- **`doctor` が hook-spool の orphan `*.tmp` を `stale_inflight` に数え、14 日超を prune する (#2115)** — 1 時間超は既存カウンタへ。`doctor --fix` / `--dry-run` に `pruned_tmp=` を追加。直後の write-rename 一時ファイルは数えも消しもしない。
- **`store compact --projection-rebuild` の JSON に `result_kind` を付ける (#2111)** — start/置き換えは `generation`、hash 一致 resume は `run`。既存フィールドはそのまま。分岐は `result_kind`。`--projection-abort` は変えない。
- **既定の `doctor` が 2 GiB 以上のストアで O(1) の回収可能ページと projection generation を出す (#2110)** — `mode=ro` で `page_count` / `page_size` / `freelist_count` と `search_projection_state` singleton だけ読む。pragma が答えるとき `store-size` は growth unknown にしない。`store-capacity` は skip のまま。event body、dbstat、migration は読まない。不正な sparse fixture は fail-soft。
- **`store compact` の排他 lease 取得が無限待ちせずタイムアウトする (#2120)** — 既定 60 秒、lock パス付きエラー、stderr に待ち行。同一プロセスの idle 共有 flock はプールを閉じるまで排他を塞ぐが、ハングは fail-fast になる。
- **`store compact` が stderr に phase と replica 構築進捗を出す (#2119)** — journal の phase ごとに 1 行。構築中は約 10 秒ごとに replica バイト対 destination 見積もり。stdout JSON は変えない。
- **抽出が instruction-echo・文途中フラグメント・JSON payload echo を hidden にする (#2112)** — 番号/箇条書きの命令、小文字で始まる節の続き、JSON の object/array リテラルは `extracted-hidden`。payload echo は remember-intent でも hidden。それ以外の remember-intent は表示のまま。
- **空ストア初回実行の projection 保守を WARN にしない (#2113)** — 世代がなくサンプルもないとき、`no source events to project` と `amplification sample below minimum` は DEBUG。データがあるストアでは同じ条件でも WARN のまま。
- **ルートの unknown command と `--index-family-bytes` の help が `ui.language` に従う (#2114)** — `traceary nosuchcmd` はサブコマンドと同じカタログを使う（候補リストはそのまま）。`store compact --help` の `--index-family-bytes` を英語だけにしない。
- **`doctor --fix` が transient dead-letter 再キューを 45 秒の壁時計内で続けて drain する (#2109)** — 1 バッチ 200 件の上限は残し、スプールが空になるか壁時計が尽きるまでループする。`--dry-run` は計画件数を全件出す。Fixes 行のカウンタ形式は変えない。

### Removed
- **`traceary hooks guide` (#2125)** — unknown subcommand（非ゼロ、`DEPRECATED` なし。owner 例外は #2108）。`hooks install --dry-run` は stderr に `想定 config path: <resolved>` を出し、stdout は貼り付け可能な config のまま。client 注記は `docs/hooks/README.ja.md` に残す。
- **`traceary report workspace-identity` (#2124)** — unknown subcommand（非ゼロ、`DEPRECATED` なし）。`doctor --json` に `workspace_identity` ブロックを足す（coverage、conflict pair、sources、samples、aliases、導出 `exact_delivery`）。text doctor は `workspace-aliases` の hint 以外そのまま。2 GiB 以上の既定 doctor は SQLite identity 照会を skip する。`report` 本体は残る。任意の `--include-heuristic` 本文スキャンは leaf と一緒に消える。
- **`traceary memory decay` (#2123)** — unknown subcommand（非ゼロ、`DEPRECATED` なし。owner 例外は #2108）。session-end hook は `TRACEARY_MEMORY_DECAY` が on（既定）なら decay する。手動 trigger は `traceary doctor --fix`。復元は `memory inbox restore`。
- **`traceary session gc` と `traceary session repair-one-shot` (#2122)** — どちらも unknown subcommand（非ゼロ、`DEPRECATED` なし）。未終了の stale session は hook の opportunistic GC と `traceary doctor --fix`（24h 窓）が終了する。独自 `--stale-after` は廃止。過去の one-shot 行はそのまま残る。

### Docs
- Gemini / Antigravity / Codex の更新手順を v0.42 dogfood の実経路に揃える (#2116)。Gemini は `scripts/install-gemini-extension.sh`（tag pin、`--consent`、先に uninstall）。Antigravity は rsync / `agy plugin install`。Codex は headless の `codex plugin add` と local-path の `marketplace upgrade` 制限。
- README の quickstart サンプルから削除済みの `timeline` / `tail` を外した (#2117)。代わりに `list --blocks` / `list --follow`。

## [v0.42.0] - 2026-08-17

### Fixed
- **`memory inbox list` が候補プール件数を出す (#2064)** — テキストはページの後に `showing N of M candidates (source split)` を出す。`--source` 未指定なら `extracted-hidden` も含む。JSON は既存の item 配列のまま。
- **抽出がオーケストレーション進捗のナレーションを hidden にする (#2063)** — sprint/wave 状況、markdown の status 表、scratch パス、`ephemeralMessage` 包みを `extracted-hidden`（`transient_status`）へ。always/never/must の durable 事実は表示されたまま。
- **未レビューの extracted メモリ候補に 30 日 TTL を付ける (#2062)** — 提案時に `expires_at` を刻み、`memory decay --apply` で NULL を backfill する。decay の時計は `created_at`（`updated_at` ではない）。`remember-intent` / `manual` / `compact-summary` は対象外。dry-run 件数に `backfilled=` を出す。
- **`store search-projection status` が dbstat を歩かない (#2059)** — 物理バイトは `doctor` InspectCapacity の sidecar cache（`physical_evidence.status=cached`）か、即座の `unavailable`。lifecycle 欄は control snapshot のまま。大きい store でも数秒で答えるのが目標。
- **parked な search-projection が毎コマンド WARN しない (#2058)** — skip WARN は store あたり 24 時間に 1 回。`doctor` と `store search-projection status` は毎回 parked 理由を出す。復旧文言は `start` のあと `resume --until-complete`。

### Removed
- **`traceary store search-projection` を削除 (#2077)** — start/resume/status/abort/probe は unknown subcommand（非ゼロ、`DEPRECATED` なし）。parked した failed の復旧は `doctor --fix`（必要なら start、続けて bounded resume）。`doctor --fix` は健全な進行中 rebuild を駆動しない。新しい世代、hash が一致する進行中 resume（`rebuilding` または drifted/cleanup）、または hash 不一致の置き換えは `store compact --projection-rebuild`（同じ budget flag。`--index-family-bytes` を含む）。abort は `store compact --projection-abort`。start/置き換えは generation JSON（`generation_id`）、一致 resume は run-result JSON（`batches` / `progress` / `stop_reason`）を出す。status と予算判定は `doctor`（`search-projection-parked` / `search-projection-budget`）。大きい store の既定 doctor はこれまでどおり SQLite を開かず dbstat も歩かない。
- **`traceary replay` を削除 (#2078)** — unknown command（非ゼロ、`DEPRECATED` なし）。期間の読み取りは `report` / `context` / `list`。機械可搬 export は `bundle export`。以前の cli-stability 再保持と撤回済み #2060 を上書きします。
- **`traceary store init` を削除 (#2076)** — unknown subcommand（非ゼロ、`DEPRECATED` なし）。空ストアは first write または `doctor` で自動初期化。データ依存 offline migration は `doctor --fix` で適用（数分かかることがある）。2 GiB 以上の既定 doctor はこの check で SQLite を開かない。
- **`traceary store workspace-alias` を削除 (#2075)** — add/list/remove は unknown subcommand（非ゼロ、`DEPRECATED` なし）。`doctor --alias-add` / `--alias-remove` / `--alias-list` を使う（同じ review 済み alias 行）。既定の doctor inspect は小ストア経路の additive `workspace-aliases` PASS check（alias/conflict 件数。conflict は doctor の終了コードを変えない）以外は変わらない。`doctor --fix` は alias を自動作成しない。
- **`traceary store archive` と `traceary store retention` を削除 (#2074)** — create/verify/restore と `retention files plan|apply` は unknown subcommand（非ゼロ、`DEPRECATED` なし）。`store compact --archive` / `--archive-verify` / `--archive-restore`（同じ verify-before-delete）と `store compact --retention-plan` / `--retention-apply`（同じ plan / `--confirm-plan-id` 窓）を使う。既定の `store compact` rewrite は変わらない。hooks の archive-then-gc は内部のまま。
- **`traceary session handoff` を削除 (#2073)** — 呼び出しは unknown subcommand（非ゼロ、`DEPRECATED` なし）。`traceary context --handoff`（同じ TRACEARY HANDOFF ラベル）または `traceary context --compact-only`（同じ再開サマリー。`--recent` 未指定時は 3）を使う。既定の `context` は生イベント + `--json` のまま。hooks は内部で compact 行を組み立てる。
- **`traceary store capacity` を削除 (#2072)** — 呼び出しは unknown subcommand（非ゼロ、`DEPRECATED` なし）。`traceary doctor` の additive な `store-capacity` check を使う。大きい store の既定 doctor は filesystem-metadata-only のままで、SQLite を開かず dbstat も歩かない。
- **`traceary memory list` を削除 (#2071)** — 呼び出しは unknown subcommand（非ゼロ、`DEPRECATED` なし）。`traceary memory search --all` を使う（同じ List バックエンド、filter、既定 workspace scope、並び順、`--json`）。`--all` は query と同時に使えない。
- **`traceary hooks print` を削除 (#2070)** — 呼び出しは unknown subcommand（非ゼロ、`DEPRECATED` なし）。`traceary hooks install --dry-run` を使う（同じ生成 config バイト列。`--client` / `--traceary-bin` / `--matcher`）。
- **`traceary timeline` を削除 (#2069)** — 呼び出しは unknown command（非ゼロ、`DEPRECATED` なし）。`traceary list --blocks` を使う（同じギャップ検出ブロック・scan-cap 開示・`workspace_breakdown` JSON）。`--gap` は `list` に移した。
- **`traceary tail` を削除 (#2068)** — 呼び出しは unknown command（非ゼロ、`DEPRECATED` なし）。`traceary list --follow` を使う（同じストリーム・フィルタ・描画）。`--follow-session` は `list` に移した。
- **`traceary sessions` を削除 (#2061)** — `--snapshot` / `--snapshot --json` を含む。呼び出しは unknown command（非ゼロ、`DEPRECATED` なし）。`list` / `search` / `context` / `report` / `session handoff` を使います。hook の workspace 正規化向け List は残します。
- **`traceary session latest` と `traceary session list` を削除 (#2057)** — どちらも unknown subcommand（非ゼロ、`DEPRECATED` なし）。hook の `[Traceary] Session <id>`、`list` / `search` / `context`、`report` を使います。handoff / hooks / context 向けの内部 Active/Latest/List クエリは残します。

### Docs
- Grok plugin の Update checkout を実行中の CLI バージョン（`traceary -v`）に合わせる。install clone と同じピン (#2065)。

## [v0.41.0] - 2026-08-17

### Added
- **search-projection catch-up の cleanup を page し、進まないときは park する (#2010)** — 進まない cleanup ループで既定 1s wall budget を使い切らない。空の cleanup page が N 回続いた generation は recovery command 付きで park する。
- **session の latest-event 順位と `sessions --snapshot` が全 body を走査しない (#2011)** — lineage / snapshot は indexed metadata を使い、イベント本文を全部読まない。
- **同一ボリュームに replica が載らないときの compact 経路 (#2008)** — `store compact --work-dir` で外部ボリュームへ copy-filter、dest サイズの preflight、それでも足りなければ in-place `incremental_vacuum`。in-place の JSON は `rollback_retained=false`。数十 GiB の live store への破壊的 apply はリリースゲートにしない。
- **hook-state 残渣の GC (#2017)** — 死んだ PID の `<host>-<pid>[-repo]` と古い SessionEnd 診断を、予算付きの opportunistic path と `doctor --fix` で消す。
- **hook spool dead-letter の prune (#2007)** — `doctor --fix` が 14 日より古い spool を削除。堆積が大きいときは doctor が警告する。
- **Grok transcript の残り物を 30 日で expire (#2009)** — drain が unavailable / malformed を分類し、古い pending を無限 replay しない。
- **golangci の `gofmt` formatter を必須化 (#2021)** — 未整形の Go（`gofmt -s` 含む）で lint が落ちる。

### Fixed
- **親 session の End で未終了の子も閉じる (#2012)** — 子は `TerminalReasonSuccess` で終わり、親境界が途中で残らない。
- **`stop_hook` usage 観測に wall time を刻む (#2013)** — usage timestamp が epoch 空値のまま残らない。
- **timeline / replay を `created_at_norm` で bounded にする (#2014)** — scan cap と `coverage=partial`（block limit / scan cap / both）で newest-first の無制限走査をやめる。
- **`dbstat` 検査を cache し時間制限する (#2015)** — sidecar cache と 3s budget。大きいストアの capacity / doctor が dbstat を無制限に歩かない。
- **store-compact リマインダを rate-limit (#2016)** — reclaimable-bytes の再掲は 24h に 1 回まで。
- **大きいストアでも `doctor` が host hook / config を出す (#2006)** — 2 GiB の `metadata_only_large_store` 以上では、その SQLite を開かずに host-file probe だけを走らせる。
- **`report` の除外 usage を JSON に載せない (#2018)** — 帰属できない workspace tally は text のみ（`json:"-"`）で scan note を出す。
- **Claude usage の camelCase カウンタを受け付ける (#2019)** — `inputTokens` / `outputTokens` / `cache*` をパース。host coverage は Grok `Stop` が availability-only だと書く。
- **remember-intent でも code / heading 断片を残さない (#2020)** — diff hunk、struct tag、markdown heading、`--flag` などの非散文は candidate にしない。
- **診断 CLI 終了を `failed to execute` で包まない (#2024)** — `ExitCoder`（doctor warn/fail、hook consolidation）はオペレータ向けメッセージを保つ。`store search-projection` の help を対訳する。

### Docs
- install の clone 例を実行中 CLI バージョンにピンする (#2023)。
- 公開コマンド `store archive` / `capacity` / `retention files` / `search-projection`、`session gc` / `repair-one-shot`、`bundle`、`memory decay` を CLI リファレンス（日英）に追加 (#2004)。
- landing と integrations README に Grok Build / Kimi Code を追加し、compact / prompt セルを hook-coverage 行列に揃える (#2005)。
- v0.40 の Gemini dogfood で生成した `.gemini/settings.json`（10s + usage）をコミット (#2022)。


## [v0.40.0] - 2026-08-16

### Added
- **retention plan の除外理由を allowlist の最初に落ちた条件で分類する (#1762)** — 各除外 raw-body 行は `not_transcript` / `already_discarded` / `session_missing` / `session_active` / `within_retention` / `uncovered` の順で 1 つだけ報告する。除外集合は available+active-session または available transcript に限る。plan JSON の並びは lexical ではなく `x-traceary-order`。
- **終わらない active session の cutoff 前 tail を orphan discovery が見る (#1724)** — `RetentionCutoff` で opt-in する第三 source。24h 以内に活動が続く session は ended/stale にならず、cutoff より古い未 fold イベントが残っても候補にならなかった。fold は cutoff 直前の最後の event で止まり、その後の活動は新しい range になる。

### Fixed
- **`content-event-reliability` の duplicate identity を `store dedupe content-events` と揃えた (#1701)** — 診断は retention pruner が空にした行を grouping から除外するようになり、repair 側の `dedupeEligibilityFilter` と一致します。これまでは、retention で空にされた prompt/transcript 行がすべて同じ marker 本文を持つため、repair が一切触らない phantom な duplicate group を診断が 1 つに集約してしまうことがありました。ledger 保持行は引き続き診断の集計対象です（grouping には参加し続けるだけで、repair 側は archive しません）。eligibility と archivability の違いは `docs/storage/README.md` を参照してください。Scratch: 実 SQLite store に真の duplicate pair 1 組と retention で空にされた行数件を用意し、出荷済みの `doctor` と dry-run の両方を掛けて duplicate 件数が一致することを確認しました。
- **大容量 store の `doctor` が host package identity を引き続き報告する (#1970)** — bounded `metadata_only_large_store` の早期 return に `*-plugin-version` ファミリーと native な Grok/Kimi plugin 有効化チェックが加わりました。host manifest・host plugin cache・host CLI probe だけを読みます。これにより `scripts/verify-post-upgrade-plugin-refresh.sh` は、bounded doctor の閾値（2 GiB）以上の live store に対しても `--skip` なしで post-upgrade gate を実行できます。store は引き続き open しません。
- **attestation verify が `SQLITE_BUSY` で false-fail しない (#1969)** — busy を undetermined attestation chain に分類しない。
- **content-event dedupe の識別は読めない body が 1 件あっても続く (#1699)** — 復号できない / unavailable な body は飛ばし、走査全体を止めない。
- **Grok plugin の版は `~/.grok/installed-plugins/*/integrations/grok-plugin/plugin.json` から読む (#1974)** — 公式の install root を doctor が見落とさない。
- **dedupe apply 失敗は compact run id を運ぶ (#1702)** — `ContentEventDedupeApplyError` が `RunID` を持つ。compact は一意な `compact-copy-filter-<hex>` を発行する。廃止済みの `store dedupe content-events` apply CLI は復元しない。
- **transcript-only discard の文書を SQL と揃える (#1797)** — discard 対象は広げない。record 単位の accrual を文書化する。
- **payload backfill は `ts_norm(started_at) DESC, run_id DESC` で並べる (#1815)** — lexical な `started_at` を使わない。
- **未知の `events.body_codec` を doctor が見つける (#1760)** — Option 1（報告のみ）。NULL `body_codec` は codec 導入前の identity であり unknown ではない。対応 codec は `decodePayload` と同じ switch。
- **`HydrateCommandAudits` は O(1) schema + `json_each` (#1730)** — codec / integrity / size の検査は残す。
- **Gemini managed hook generation を `doctor --fix --client gemini` が更新する (#1971)** — package と managed の generation（5s 対 10s）が upgrade 後に古いまま残らない。
- **rehearsal の WAL autocheckpoint 無効化を型付きで 1 回だけ再試行する (#1780)** — `{stage:exec|read|value}` と 1 retry。黙って飛ばさない。
- **payload-rehearsal の rollback 検証は `--wall-time-limit` を残り予算として使う (#1858)** — context cancel を tamper にしない。mutation 後の verify は `context.WithoutCancel`。
- **retention apply は plan に保存した `cutoff_at` で再検査する (#1763)** — apply が plan より遅い wall-clock cutoff にずれない。
- **compact `--force` cover は最も古い orphan range から fold する (#1721)** — `ForceCoverSafeToDelete` が all-or-nothing の `Complete()` ゲートを置き換える。残りがすべて cutoff より新しければ `HasMore` でも削除してよい。recorded compact marker が古い ended/stale range を隠さない。
- **orphan consolidation は 1 pass で read-only handle を 1 本だけ使う (#1722)** — `Database.WithReadScope` と未公開の context `readScope`。Discover + LoadMaterial が候補ごとに接続しない。
- **dedupe archive は payload codec 列を保持する (#1744)** — migration 67。compact は `event_content_dedupe_archive` を DROP しない。90 日の `archived_at` trim は残す (#1982)。
- **doctor が期待する Codex hook 数は `usage` Stop を含む 10 (#1975)** — package が本当に 10 本ある。trust rewrite ではなく契約の訂正。
- **hook memory-extract sidecar を掃除する (#1981)** — doctor は orphan lock / 古い temp を警告し、`FixFunc` は `TryLock` 後にだけ消す。
- **Claude SessionEnd 診断は `db_path` を記録し、古い marker を GC する (#1972)** — 残り状態の 3 分類。
- **Grok transcript job は terminal unavailable にせずプロセスを跨いで再試行する (#1973)** — queue の bounded cross-process retry。

### Docs
- transcript-only discard の範囲と record 単位 accrual (#1797)。

## [v0.39.0] - 2026-08-16

### Added
- **リリースゲートを fixture store で評価する (#1873)** — 比率 4 行、refinement coverage、wake boolean を自動評価する（`go test` と `go run ./cmd/repo-tooling release evaluate-gates --db COPY`）。#1620 の絶対バイト 5 行は corpus「maintainer store 2026-08-11 uncompressed #1620」付きの計測であり、リリースを落とさない。peak rebuild / recent-index の構造行は #1751 / #1753 のまま。既定 live store は拒否する。オペレータ向けの rebuild は search-index family。`docs/release/gates.ja.md` を参照。

### Fixed
- **残っている本番の age-delete SQL は timestamp を `ts_norm` で比較する (#1720)** — 空 session 削除、expired memory 削除、memory-edge の `valid_to`、stale extracted の decay と preview count は両辺を wrap する。`T00:00:00.5Z` 対 cutoff `T00:00:00Z` は残し、`T00:00:00Z` 対 cutoff `T00:00:00.5Z` は消す。`CollectGarbage`（compact の work-copy 経路）から駆動し、手書きの `DELETE` は使わない。
- **memory hygiene scan テストが 1ms の wall-clock 予算に依存しない (#1771)** — partial（revision churn）と cannot-progress は fake clock を進め、`MaxDuration` は 1 時間なので `context.WithTimeout` が先に切れない。scratch: 両ケースと `go test ./application/usecase/ -count=50`。
- **`go test ./presentation/cli/ -race` が export-test seam で data race を出さない (#1698)** — `Set*Func` seam は `atomic.Pointer` スロットなので、serial なテストが差し替えているあいだに parallel なテストが `resolveDBPath` / `userHomeDirFunc` を読んでも定義済みです。production はスロットを書きません。scratch: 並行差し替え対 `resolveDBPath` のテストと、`-race -count=1` を 2 回走らせて `DATA RACE` なし。

## [v0.38.0] - 2026-08-16

### Fixed
- **content-event dedupe は command audit を CASCADE 削除しない (#1862)** — `command_audits` が付いた prompt/transcript はクラスタには残る（proximity が割れない）が archive / delete されない。stale plan でも apply の last-line guard が同じ行を飛ばす。scratch: pair の後の transcript に audit を付けて apply しても audit とその event は残り、通常の prompt 重複は動く。
- **content-event dedupe は session refinement の coverage endpoint を kept twin に付け替える (#1777)** — apply は event delete と同じ transaction で `covers_from` / `covers_to` を書き換え、欠けた join で `SaveIfAdvances` が凍結しない。live store（`sqlite3` `mode=ro`、2026-08-16）: refinement 9 件、dangling endpoint 0。scratch: `DedupeContentEvents` apply のあと、後続の unique turn への `SaveIfAdvances` が成功する。
- **hook の session 単位 marker は `a/b` と `a:b` を同一視しない (#1716)** — `ended` / `wake-injected` / `active-subagents` のファイル名は `client-` + `sha256(client + NUL + 生 session id)`。旧 sanitiser の `client-a_b` は hit にならない。scratch: `a/b` を ended にしても `a:b` は already recorded ではない。
- **Grok Stop / queue は readiness で読んだ turn を永続化し、書き込みなしで `recorded` 終端しない (#1713)** — Stop と transcript worker は `inspectGrokTranscript` が読んだ blocks を `runHookTranscriptWithBlocks` に渡し、wire log を再抽出しない。worker は persist が `recorded=true` のときだけ `recorded` 終端し、fail-soft skip は job を pending のまま残す。immediate Stop は書き込みが無いとき durable worker を schedule する。scratch: `hook grok stop` のあと `updates.jsonl` を消しても、初回読みの本文を持つ `kind=transcript` が 1 行残る。
- **Log は insert と exact redelivery を報告し、既存の正規 id を返す (#1710)** — `EventUsecase.Log` / `Audit` は `EventWriteResult` を返す。共有の `saveEventTransaction` が persist 結果を in-memory の event に載せるので、redelivery は捨てた構築 id ではなく既存行の id を返す。scratch: 同じ `event_id:` delivery の `Log` 2 回で `events` は 1 行、2 回目の id は 1 回目と一致する。
- **成長する Kimi turn は最終 transcript 1 行を残す (#1697)** — 同じ wire turn ID で fingerprint が変わったあとの Stop は長い本文を先に書き、marker の前の event id を消す。delete 失敗と 2 フィールドの `#1681` marker は fail-open（新しい行は残し、古い行は残す）。scratch: `hook kimi stop` のあと、同じ turn の長い payload では `kind=transcript` が 1 行になり、追記テキストを含む。
- **spool と generic な Kimi transcript 記録が turn guard を継承する (#1696)** — `hook transcript kimi` と `command=transcript` の spool replay は、`hook kimi stop` と同じ (session, wire turn, fingerprint) ガードを通る。live store（`mode=ro`、2026-08-15）: `source_hook=stop` / `kind=transcript` / `agent=kimi` は 249,042 件（`client` は `hook`）。`hook_deliveries` に Kimi の `stop` 行はないので spool と live はそこでは分けられない。fail-open と成長 turn の記録は変えない。

## [v0.37.0] - 2026-08-15

### Changed
- **compact plan のあとの WAL pair は status の sidecar であり plan の不具合ではない (#1848)** — scratch: `compact plan` は `-wal` / `-shm` を残さない。`search-projection status` はどちらの順序でも 0 バイト WAL + 32 KiB SHM を残す。`sqliteDSN` が `journal_mode=WAL` を付ける。#1845 がこの pair を回収する。新しい checkpoint は足さない。`docs/research/compact-plan-status-wal.ja.md` を参照。
- **読まれていない recent FTS を退役する (#1842)** — `search_projection_recent_fts` は `8cae0ab0` 以降 write-only です。scratch（note 120 件）: decode-walk p50 は約 3.7–4.4 ms、比較 trigram FTS は約 26–33 µs。9 GB の未読 posting の元は取れません（#1620）。migration 066 は writer trigger だけ落とします（open 時の multi-GiB DROP はしません）。`store compact` が work copy で virtual table を落とします。`--index-family-bytes` の既定は 1464 MiB のまま、対象は残りです。fingerprint と session ティアはそのままです。`docs/research/search-projection-recent-fts.ja.md` を参照。
- **session ティア検索は exact-keyword + LIKE のまま (#1756)** — unicode61+porter の FTS は測定したうえで足しません。`LIKE '%deploy%'` はすでに `deployed` に当たります。scratch（要約 2,009 件）: ラベル付き集合の LIKE recall は 1.00。比較 FTS は 290,816 バイトで family は 352,256 バイトです。予算外の第 2 index は足しません。`docs/research/search-projection-session-tier-index.ja.md` を参照。
- **`--recent-age` は残す。bind する条件を測定して書いた (#1755)** — retention は `max(age, byte)`。密な scratch では byte（2026-06-20）が 30 日に勝つ。静かな scratch では byte cutoff が空で age が勝つ。容量圧のあるストアではこのフラグは不要。静かなストアではまだ使える。削除には admin の deprecation window が要る。`docs/research/search-projection-recent-age.ja.md` を参照。

### Fixed
- **index-family 予算判定はファミリ合計に fallback する (#1835)** — `-1` は不明のままです。3 秒 split が切れても `physical_bytes` が取れるとき、`store search-projection status` はその合計に対する粗い 0/1 を出します。cutover も同じ fallback を persist するので、doctor は complete 世代の判定を見られます。理由のない `-1` はテスト失敗です。`docs/research/search-projection-budget-verdict.ja.md` を参照。
- **recent-cutoff 導出は 2 秒タイムアウトではなく行数上限 (#1807)** — newest-first prefilter は最大 20,000 行なので、大きいストアでも cutoff が残ります。walk ceiling に届かない sample は age-only に戻さず、sample 内の最古 timestamp を残します。cancel と query error はこれまでどおり degrade です。新しいフラグはありません。`docs/research/search-projection-recent-cutoff.ja.md` を参照。
- **`fts_logical_bytes` は整数列を桁数ではなく 8 バイトで数える (#1787)** — FTS5 shadow の整数（`segid` / `pgno` / `docsize.id` / 整数の `config.v`）が `length(CAST(<int> AS BLOB))` になっており、それは桁数です。BLOB / TEXT 列は変更なし。`docsize.sz` は BLOB です。`dbstat` にはしません（`physical_bytes` がそれです）。`docs/research/search-projection-fts-logical-bytes.ja.md` を参照。
- **2 世代再構築ピークは上限せず受け入れる (#1753)** — `--index-family-bytes` は cleanup 後の定常目標です。scratch 測定: family 258,048 → ピーク **405,504**（gen2 予算 225,280）。再構築前回収、予算内予約、第 2 天井フラグは採用しません。停止はこれまでどおり `store search-projection abort` です。`docs/research/search-projection-rebuild-peak.ja.md` を参照。
- **search-projection の容量導出を再試行可能かつ snapshot 一貫にする (#1751)** — 再導出は `capacity_rederived` として残り、source→eviction の一発フックではなく eviction で再試行します。`dbstat` と `SUM(decoded_bytes)` は 1 つの読み取り snapshot です。再測定の前に FTS reclaim を走らせます。予算超過の complete はこれまでどおり complete のまま（`already_complete`）で、`traceary doctor` が `search-projection-budget` を警告します。prefilter の 4 倍 slack はそのまま、再投影パスは作りません。ファミリ予算は今も測定と報告であり保証ではありません。`docs/research/search-projection-capacity-derivation.ja.md` を参照。
- **projection cleanup は各テーブルの primary key で行を指す (#1825)** — `SELECT` / `DELETE` はもう共通の `rowid` を使いません。複合キーのテーブルは candidate の `Address*` を使い、`RowsAffected() != 1` はこれまでどおり drift です。2 つの `WITHOUT ROWID` 変換は入れていません（store-sized copy か generation reset になるため）。`docs/research/search-projection-cleanup-address.ja.md` を参照。
- **search-projection catch-up のディスクフルを routine retry としてログしない (#1836)** — `SQLITE_FULL` は disk と `store search-projection abort` を名指しする別行になります。generation は rebuilding のままなので、空きが出れば次の open で再開できます。retry を止めるのはこれまでどおり abort です。新コマンドはありません。
- **default budget 変更後に自動開始した search-projection を永久 park しない (#1861)** — generation は `origin`（`automatic` / `operator`）を残します。CatchUp は古い automatic hash を 1 つの fence 付き遷移で置き換え、operator の budget はこれまでどおり触りません。`store search-projection status` は `parked_reason` と `recovery_command` を出します。default 変更だけで `capacity_semantics_version` は上げません（operator generation まで置換してしまうため）。
- **search-projection の ConfigHash は容量の identity でありバッチ速度ではない (#1754)** — `Rows` / `WallTime` / `LockTime` は hash に入らないので、rebuild 途中で batch-size flag を変えても同じ generation の checkpoint から resume します。`StoredBytes` / `DecodedBytes` / `WriteBytes` は残します。oversize 行を除外するので世代の中身が変わるためです。`--index-family-bytes` と `--recent-age` はこれまでどおり無効化します。automatic catch-up は operator の別の容量 budget を hijack しません。
- **obsolete な search-projection の置換を 1 つの fence 付き遷移にする (#1752)** — CatchUp はもう `Abandon` のあと `Start` しません。`ReplaceObsoleteCapacityGeneration` は CatchUp が見た `generation_id` で、`capacity_semantics_version` がまだ古いときだけ singleton を更新します。負けた concurrent 呼び出しは勝者の generation を観察し、破棄しません。旧 2 呼び出しの間の crash は古い version の `failed`/`abandoned` を残し、次の open がその corpse を置き換えます。現行 semantics の failure は park のままです。
- **rebuild 中の literal search は前の complete generation を使う (#1739)** — `search_projection_state` が `rebuilding` で phase が `source` / `eviction` のとき、lifecycle が `complete` で `search_projection_source_revision` が Start 時から進んでいなければ `usableLiteralFingerprintGeneration` は `active_generation_id` を返します。cleanup 開始、または canonical mutation があると decode-bound walk に戻り、残り物や古い fingerprint が live match を隠しません。
- **timeline の summary candidate walk を exact かつ cheap にする (#1746)** — kind ごとの ranked id は上限なし（`json_group_array`）。Go は decode 後の最初の非 blank を残すので、圧縮された blank が 4 件あっても同じ kind の後続 prompt を隠しません。`body_codec` の schema check は candidate ごとではなく `ListTimelineBlocks` あたり 1 回です。
- **search projection status の generation 付き field を 1 snapshot にする (#1839)** — `recent_documents` / `summary_sessions` / `keyword_rows` / `fingerprint_rows`、rebuild 側の `recent_source_bytes` と exclusions は、1 つの read-only transaction の中で `active_generation_id` / `generation_id` を 1 度だけ解決します。dbstat の `physical_bytes` はその transaction の外です。
- **`traceary search --kind` の session-tier 読みは 1 snapshot (#1859)** — #1822 のあと残っていた 2 回呼び出しは、`--kind` が `SearchSessionPage` を 2 回叩いていたことです。kind 付きの呼び出しは常に `not_applicable` で store を開かないので、CLI は kind なし probe だけにします。cutover 後に kind-suppression と not-ready が食い違うことはありません。
- **session-tier の hits と readiness を同じ snapshot から返す (#1822)** — `SearchSessionPage` が 1 つの read transaction で hits と `ready` / `not_ready` / `not_applicable` を返します。空クエリ、`--kind`、2 ページ目以降は store を開かず `not_applicable` です。`SearchSessionProjectionReady` は廃止し、空ページと後から読んだ generation の readiness を組み合わせられないようにします。`traceary search` の session notice もこの page を使います。
- **search-projection の invalidator が decoder の全列を見る (#1737)** — 投影済み event の codec metadata だけの UPDATE は complete generation を drift させ、rebuild 中は `search_projection_source_revision` を進めます。`events.id` は watch せず DB で不変です。`body` を既に含む body / retention / redaction 経路は変わりません。
- **空クエリの structural search を literal projection の状態で拒否しない (#1736)** — workspace / session / kind / time のフィルタは、literal generation が rebuilding / failed / drifted でも正本テーブルに対して動きます。無効な offset / limit / from-to はこれまでどおり fail-closed です。非空クエリは generation が使えないとき decode walk に fail-open します。

## [v0.36.0] - 2026-08-15

### Added
- **doctor がこのストアの実測コストを出す (#1809)** — `traceary doctor --json` に `operator_cost`（`traceary.operator_cost/v1`）と check `store-operator-cost` を追加。resident の event/session あたり、undiscardable / foldable の source-text、amplification、直近 30 日のレートからの月次予測。2 GiB 以上は metadata-only（resident サイズのみ）。グローバルな月次主張ではない。

### Changed
- **セッション要約の正本は refinement であり `sessions.summary` ではない (#1706)** — list / tree / lineage / handoff は `session_refinements.summary` を読む。`session end --summary` は refinement を書く。`SetSummaryIfEmpty` は削除。`sessions.summary` 列は残す（DROP は data-dependent offline で、populated store の暗黙 migrate は拒否される）。
- **`store compact` が重複した `command_executed` body を回収する (#1853)** — `command_audits` 行がある履歴 `events.body` を work copy 上で空にする（`EXISTS` ガード、空 identity SHA-256）。audit が無い `traceary log --kind command_executed` の body は残す。JSON の `released_command_body_rows` / `released_command_body_bytes` は stored blob の合計であり plaintext ではない。新しいコマンドは追加しない。`docs/research/command-executed-body-reclaim.ja.md` を参照。
- **暗黙の store open は data-dependent migration を拒否する (#1852)** — `migrate()` が `MigrationExecutionClass` を読む。offline（035, 045）は events があるストアでは適用せず、エラーが version と `traceary store init` を出す。空ストアは暗黙のまま現行 schema に届く。041 / 042 は `constant_in_place`。`docs/research/offline-migration-gate.ja.md` を参照。
- **search projection は lock 待ちと行作業を分ける (#1833)** — `BEGIN IMMEDIATE` に独自の取得予算がある。hold 中に超過した source 書き込み 1 件だけが `row_work` 除外になる（#1794 と同じ形）。競合では除外しない。`LockTime` は `ConfigHash` に入らない。`docs/research/search-projection-lock-vs-row-work.ja.md` を参照。
- **`recent_source_bytes` は報告する cache (#1819)** — `store search-projection status` が `recent_source_bytes`、`recent_source_bytes_measured`、`recent_source_bytes_delta` と evidence を出す。SUM は rebuild 中の `generation_id` であり `recent_bytes`（active generation）ではない。status は cache を書き換えず、trigger も足さない。`docs/research/recent-source-bytes-verifier.ja.md` を参照。
- **`event_metadata_projection` は残す (#1686)** — メタデータ読みは projection のまま。#1743 が `events.body` を inline のままにしたので `events` は広く、2026-08-10 の 2.7× / 15× は今も有効。`docs/research/event-metadata-projection-retention.ja.md` を参照。
- **body の側表抽出は見合わない (#1743)** — `go run ./cmd/store-benchmark --measure-body-locality DIR` が projection / inline `events` / scratch の `event_bodies` を比較する。overflow 行では移動後に projection 並みのメタデータ時間になるが、ファイルは小さくならず、現行の読みはすでに `event_metadata_projection` を使い、live store は拒否する。`events.body` は `events` に残す。`docs/research/body-side-table-locality.ja.md` を参照。
- **v0.34 で測れなかった fold / wake 行に計算可能な計測を足す (#1879)** — `go run ./cmd/store-benchmark --fold-gates --db COPY` が refinement 比（worth folding = refinement 行または stored body が 64 KiB 以上）と client ごとの wake 適格を出す。live store path は拒否する。`docs/research/fold-gate-measurement.ja.md` を参照。
- **ストレージゲートの数値は 1 ストアではなくコーパス範囲 (#1811)** — `go run ./cmd/store-benchmark --calibrate-gates DIR` が決定的な 5 コーパスを作り、live store と同じ capacity / operator-cost inspector で whole-store amplification を出す。search-index amplification は completed な search-projection generation があるまで unmeasured。`go test ./...` には入らない。`docs/research/storage-gate-calibration.ja.md` を参照。
- **import / restore の writer は canonical payload codec を使う (#1779)** — bundle import、archive restore、dedupe restore、raw-body recovery は `encodeCanonicalPayload`（縮むとき zstd）。bundle / archive の交換形式は plaintext のまま。retention marker は identity のまま（apply/verify が stored TEXT を sentinel と比較するため）。`docs/research/payload-codec-call-sites.ja.md` を参照。
- **workspace conflict は review する pair であり `store workspace-alias` は残す (#1768)** — `report workspace-identity` は observation 行数を残し、`conflict_pair_count` を足す。sample は `(session_id, workspace)` あたり最新 1 行で `workspace` を含む。自動 alias はしない。`docs/research/workspace-conflict-meaning.ja.md` を参照。
- **`failed=1` は構造化失敗であり `list --failures` は残す (#1767)** — 現行書き込みはフラグを `failure_reason.IsFailure()` から立て、hook の構造化失敗を `host_error` として保存する。分類器以前の `unknown`+`failed=1` は読める。新しい CHECK は足さない。`docs/research/failed-flag-meaning.ja.md` を参照。
- **compact の rollback copy は operator が消すまで残る (#1827)** — apply 時の `VerifyPair` は実使用の証明ではない。成功 JSON は `rollback_retained: true` と `rollback_path` を出す。`doctor` は隣の `<db>.rollback-*` を報告する。release サブコマンドは追加しない。
- **hook 以外の Ctrl-C が command context を cancel する (#1747)** — `store compact` など長い非 hook コマンドは signal 由来の context を使う（hook の soft deadline は付けない）。2 回目の Ctrl-C は即終了。`memory inbox review` の SIGINT はこれまでどおり Bubble Tea が持つ。

### Fixed
- **Antigravity headless probe が exit 0 の permission 拒否を報告する (#1864)** — `scripts/verify-antigravity-headless-markers.sh` は `agy` が空 stdout で exit 0 しても stderr の permission 文言を見る。`traceary doctor --client antigravity` の `antigravity-headless-hooks` は既存。

### Removed
- **`traceary memory store remember` を削除 (#1870)** — v0.35 の非推奨（#1692）のあと。呼び出しは unknown subcommand として非ゼロ終了し、`DEPRECATED` 通知は出しません。代わりに `traceary memory store propose`（`status=candidate`）。v0.34/v0.35 の非推奨 registry に無い #1870 の残グループは残します。
- **`traceary session active` を `session latest --active` に畳んだ (#1704)** — `session active` は unknown subcommand（非ゼロ、`DEPRECATED` なし）。`session latest --active` が以前の stale 既定（24h、`--stale-after`、`--allow-stale`）を引き継ぐ。`--active` なしの 2 flag は拒否する。

## [v0.35.0] - 2026-08-14

### Added
- **新しい prompt とコマンド同一性の attestation 鎖 (#1677)** — 新しい `prompt` 保存と `SaveWithAudit` は同じ transaction でハッシュ鎖を 1 本足します。digest は prompt 本文、または `command_text` + `input_text` と保存時刻です。`output_text` は符号化に入りません。歴史行は backfill しません。compact と content-event dedupe は attested な event id を残し、`ON DELETE RESTRICT` で失敗させません。`traceary attest` コマンドは無く、検証はテストと後続の doctor/anchor 用の store 関数です。
- **store 横の attestation anchor (#1678)** — attested な書き込みが commit したあと、`{store}.attest` に JSONL を 1 行足します（`v`, `seq`, `head`, `at`、mode `0600`）。2 GiB 未満の `traceary doctor` は store 内の鎖を Verify し、ファイル末尾と head を照合します。ファイルが無い・遅れているだけなら追記して pass、不一致やファイル先行は fail です。2 GiB 以上は metadata-only のまま、sidecar だけを読み、SQLite を開かず追記もしません。compact の `VerifyPair` は source と candidate の鎖を歩きます。`traceary attest` コマンドは作りません。commit 後の sidecar I/O 失敗で Save は失敗せず、doctor が無い・遅れているファイルを直します。

### Removed
- **ストアサイズ削減コマンドを `store compact` に畳み込み (#1872)** — `traceary store gc`、`store dedupe` / `content-events`、`store retention plan|apply|restore`（本文。`store retention files` は残す）、`store payload-rehearsal`、`store payload-backfill`、`store search-retire`、`store compact plan|apply|resume|status` を削除しました。呼び出しは unknown command として非ゼロ終了し、`DEPRECATED` 通知は出しません。`traceary store compact [--force] [--keep-days]` がファイルを書き換えます。退役済み検索インデックスと非 canonical な重複を落とし、被覆済みの破棄対象 transcript 本文を捨て、残本文を符号化してから新しい inode へ vacuum します。未 refine の破棄対象だけがあるときは失敗します。部分 fold 済みならその分は回収され、`--force` は機械要約を書いて判断理由が失われることを明示します。`store compact rollback RUN_ID` と `store search-projection` は残します。
- **MCP server を退役 (#1871)** — `traceary mcp-server`、`presentation/mcpserver/`、9 個の MCP tool、および出荷しているすべての host package の MCP server 宣言を削除しました。呼び出しは unknown command（`unknown command "mcp-server"`）として非ゼロ終了し、`DEPRECATED` 通知は出しません。これは cli-stability の明示的な例外です（#1693 の owner 決定 + 「何も失われない」証拠: 歴史的 MCP write は 659,304 イベント中 16 件、hook は shell のまま、出荷ホストはすべて shell を持つ）。同じ作業には CLI を使ってください。Claude の `hooks.json` は他サーバ audit 用に `matcher: mcp__.*` を残します。doctor は Traceary MCP server の検査・自動登録を行いません。
- **`traceary session tree` と `traceary session lineage` を削除 (#1869)** — スタンドアロンの session-graph browsing コマンドを削除しました。呼び出しは unknown subcommand（`unknown subcommand "tree"` / `"lineage"`）として非ゼロ終了し、`DEPRECATED` 通知は出しません。`traceary sessions --snapshot` / `--snapshot --json`（および bare の `sessions`）は script 向けの active-session view として残しています。
- **`traceary top` を削除 (#1690)** — v0.34 の非推奨期間 (#1688) を経て、互換 alias の `top` を削除しました。呼び出しは unknown command として非ゼロ終了し、`DEPRECATED` 通知は出しません。`traceary sessions`（または `sessions --snapshot` / `--snapshot --json`）を使ってください。snapshot 契約、`--snapshot` なしの `--json` エラー、`--profile ai` が `--snapshot --json` を要求する制約は変更していません。
- **Sessions live dashboard を削除 (#1766)** — v0.34 の非推奨期間 (#1765) を経て、対話 multi-pane の `traceary sessions` dashboard を削除しました。bare の `traceary sessions` は plain text command になり、どの caller でも `traceary sessions --snapshot` とバイト単位で同一です。`sessions --snapshot` / `--snapshot --json`、`--snapshot` なしの `--json` エラー、`--profile ai` が `--snapshot --json` を要求する制約は変更していません。共有の `presentation/cli/tui/` は `memory inbox review` 用に残しています。
- **operator cockpit を削除 (#1764)** — v0.34 の非推奨期間 (#1687) を経て、`traceary tui` / `traceary dashboard` と Tail-first cockpit を開いていた bare 対話 TTY 既定動作を削除しました。bare `traceary` は TTY / 非 TTY とも常に help を表示します。root の `--reset-state` は cockpit と共に消え、root の `--db-path` は `traceary --db-path … <subcommand>` が引き続き有効になるよう残しています。孤立した local state ファイル `~/.local/state/traceary/cockpit.json`（または `$XDG_STATE_HOME/traceary/cockpit.json`）は手動で削除して安全です。共有の `presentation/cli/tui/` と `sessions` surface はこの削除では変更していません。

### Changed
- **Grok と Kimi の packaged hook timeout は 10s です (#1882)** — packaged の予算は 5s で、Gemini / Antigravity と `hook_spool.go` は既に 10s 前提でした。`5` を直書きしていた doctor と repo-tooling の pin も 10 を期待します。
- **hook spool の retry に上限を付け、poison record は dead-letter にします (#1876)** — replay 可能な spool record は `attempt_count` を持ちます（無いときは 0）。最初の配達と 2 回の retry（`hookSpoolRetryLimit = 3`）のあと、永続的に失敗する record は drain batch を食い続けず dead-letter へ移します。
- **opportunistic な spool drain は host hook 予算の内側に留まります (#1881)** — 残り 2s 以下なら allowance 0、4s 未満なら 1、それ以外は通常の batch 上限です。0 のときは drain しません。
- **`doctor --client grok` は native plugin の横の user-level hook を報告します (#1884)** — `~/.grok/hooks/traceary.json` を `grok-hooks-user` として見ます。native plugin や project hook と共存するときは `grok-hooks-routes` が 1 経路だけ残すよう警告します。診断のみで、ファイルの書き換えや削除はしません。
- **残る仕事に skill を 1 つずつ当てます (#1875)** — 6 つの host package に 4 つの skill 名。memory と session-history の skill は MCP ではなく CLI 経由です。Claude 専用の `traceary-help` は削除し、`traceary-session-refine` を足します。Gemini の `/traceary-help` と Codex の `/traceary:help` は CLI / hooks / doctor を指します。
- **wake 適格性はもう `degraded=0` ではありません (#1877)** — `degraded` は引き続き「合成テキストを含む」意味です。wake injection は `session_refinements.has_agent_reasoning` を読みます。orphan consolidation がエージェント fold に機械的な tail を合成してもこのフラグは残し、lifecycle だけの tail（`session_started` / `session_ended` のみ）は `covers_to` だけ進めて「なぜが失われた」脚注は付けません。機械要約だけの行は不適格のままです。既存行は `has_agent_reasoning = NOT degraded` で backfill します。
- **`traceary search --json` は events/sessions オブジェクトになりました (#1775)** — v0.34.0 の #1717 予告を完了します。stdout は常に `{"events": [...], "sessions": [...]}` で、どちらのキーも存在します（ヒットがない tier は空配列）。明示的な `--fields` はこれまでどおり `.events` 内の event フィールドを選び、session オブジェクトは `session_id` / `summary` / `event_count` / `started_at` のままです。v0.34 の「sessions が `--json` から省略された」stderr 通知は削除しました。テキスト検索出力は変更していません。
- **v0.34 の置き換え先なし非推奨を削除 (#1691)** — `traceary memory admin graph add` / `graph list`、`traceary session label`、`traceary session list --label`、`session list` テキストの `LABEL` 列、`session list` JSON の `label` フィールドを削除しました。呼び出しは unknown command/flag として非ゼロ終了し、`DEPRECATED` 通知は出しません。`memory_edges` テーブルと `sessions.label` 列は gc / bundle / schema 互換のためストアに残しています。

### Deprecated
- **`traceary memory store remember` は v0.35.0 で非推奨、v0.36.0 で削除 (#1692)** — `traceary memory store propose` を使ってください。`remember` は即座に `status=accepted` で書き inbox review を迂回します。skill が使う書き込みは `propose`（`status=candidate`）です。stdout / `--json` / `--id-only` はこの期間中変わりません。残りの可視 public / admin 面は `presentation/cli/pillar_inventory.go` で分類して残します。#1870 の残グループは v0.34 registry に無いので削除しません。

## [v0.34.0] - 2026-08-12

### Added
- **メタデータ限定の容量診断 (#1607, #1624)** — `traceary store capacity` は集計したページ、オブジェクト、payload サイズ区分、空きページ、WAL の測定値を versioned な `traceary.capacity/v1` JSON で出力します。payload の内容や row identifier は読み出しも出力もせず、SQLite の `dbstat` が使えない場合はオブジェクト内訳を省略します。growth guidance と warning も同じメタデータ限定経路を使い、retention や index の設定予算を filesystem の上限だとは主張しません。（production の query 経路を immutable copy 上で計測する `store-benchmark` harness は repository 内のツールであり、リリースバイナリには含まれません。）
- **copy 上で再開可能な payload-compression rehearsal (#1609, #1610, #1635, #1641, #1643, #1645, #1749)** — `traceary store payload-rehearsal preview|run|resume|scrub|rollback` は live/copy の identity、migration readiness、WAL と lock の上限を検査し、copied target 上の versioned zstd shadow row に encoded payload bytes だけを書き込み、集計 metrics と opaque hash を返します。run は commit 済み batch の境界でだけ停止し、同一 configuration で再開します。migration、scrub、WAL reservation は上限付きです。publish lock limit は prepared target の exchange の前に deadline を設定しますが、開始後の exchange と `fsync` はそれを参照しません。`rollback` 全体としては上限がありません。verification、ファイル全体の restore、restore 後の検査はいずれも artifact 全体を走査し、設定可能な cap の対象外です（#1858）。text の budget は文字数ではなく UTF-8 bytes で測定します。live の canonical event と audit row はこの workflow で activate も変更もされず、alias は拒否され、copy target には検証済みの物理 rollback artifact が必要です。
- **安全で再開可能な物理 store compaction (#1613, #1633, #1645)** — `traceary store compact plan|apply|resume|status|rollback` は in-place vacuuming を、preview-first の run journal、設定された wall-time または resource の上限を持たない全件走査の candidate 検証、同一 filesystem 内の atomic exchange、保持される source-size rollback copy に置き換えます。unsafe な identity、sidecar、legacy index、compatibility、空き容量の状態は推測せず拒否し、中断時は `resume` で復旧し、検証済み run は `rollback` で戻せます。これは自動 GC ではなく物理 reclamation であり、operator が受け入れて削除するまで rollback artifact は成功後も残ります。
- **session refinement と compact digest の handoff (#1672, #1673, #1758)** — `traceary session refine <session-id>` は `--summary` と `--covers-to`、任意の keywords/author、text または JSON output で agent-authored L2 summary を保存します。`covers-from` は session の最古の event から導出され、同じ coverage は `unchanged`、coverage の進展は earlier lower bound を保持した新しい generation で supersede します。Traceary は summary text を合成しません。compact hook は summary を捏造せず、実際に提供された host digest を使います。
- **起床時の finished session summary 注入 (#1684, #1714, #1785)** — 同じ workspace の eligible な summary を recalled plain text として client/session あたり最大 1 回、byte budget の範囲で新しい順に全文単位で注入します。入るものがなければ hook は何も書きません。Claude、Codex、Gemini、Grok は `SessionStart`、Kimi は初回 `UserPromptSubmit`、Antigravity は検証済みの `PreInvocation` output contract を使います。marker は spool replay と compact/resume の再発火をまたいで保持され、注入の失敗で hook 自体が失敗することはありません。
- **`traceary store payload-backfill` が既存履歴に codec を適用します (#1685, #1742)** — 後述の圧縮された canonical write が対象とするのは新規行だけです。このコマンドは既存の `events.body` と `command_audits` の `command_text` / `input_text` / `output_text` を、同じ versioned zstd codec で書き換えます。処理は上限付きの resumable なバッチで、live store に対して writer を凍結せずに実行します。identity と zstd が混在したコーパスはどのバッチ境界でも valid な store なので、中断しても修復作業は発生しません。これは copy 上でコストを見積もるだけの `store payload-rehearsal` とは別物です。実行前にバックアップを取得してください。body を一度圧縮すると v0.33.1 以前はそれを壊れたデータとして読みます。手順は `docs/storage/payload-backfill.ja.md` にあります。

### Changed
- **session resume の read を上限付きにし、normalized timestamp で順序付け (#1608)** — resume 用の session query は要求された window だけを stream し、全履歴を hydrate せず supporting index を使います。session の順序は raw timestamp text ではなく `ts_norm(started_at)` を使うため、同じ時刻を表す異なる timestamp 表現にも一つの public order が適用されます (#1729)。
- **search projection の lifecycle と tiered search を明示的な上限付き workflow に (#1611, #1612, #1622, #1634, #1639, #1679, #1680, #1733, #1735, #1740, #1793, #1794, #1798, #1801, #1810)** — store open は一度に上限付きの generation 作業を進め、`traceary store search-projection start|resume|status|abort` は durable checkpoint、過去 source inventory、session-tier readiness、exclusion、failure class、capacity evidence を公開します。`traceary search` は literal decode を authority とし、cutover 後の tail を統合し、event match と session summary/keyword match を別々に公開します。complete な generation では fingerprint pre-filter と session tier が使えます。incomplete、failed、drifted な generation は検証されていない session result を返す代わりに session result を返さず、そのことを MCP tool の `session_projection_not_ready` で伝えます。該当時は `traceary search` も stderr 通知で伝えます。candidate budget を使い切った場合は partial page ではなく `index_incomplete` を報告します。`--index-family-bytes` は recent tier の eviction に使う物理 index-family の target であり、index bytes や rebuild peak の上限ではありません。generation 単位の budget を超える行は無限に再試行せず除外して報告します。退役した migration-032 index は fallback になりません。
- **`store gc` が破棄前に未被覆の履歴を consolidation (#1674, #1676, #1683, #1719)** — refinement が被覆していない event range を上限付きの degraded mechanical summary に折り畳みます。1 回の pass の中では discard が**先**に、実行開始時点で既に存在した coverage に対して走り、consolidation はそのあとに続きます。つまりある run が折り畳んだものは次の run が破棄する対象になり、`--dry-run` は apply が実際に対象とする store をそのまま見ます。対応する stop hook を持つ host では、未精製の素材が設定した pressure threshold を超えたときに、作業の動機と変更内容を残し、経緯は任意とする consolidation を依頼します。gc 経路は fallback として残ります。discovery は range の件数で上限が設けられ、candidate 間の processing loop は wall-time budget で上限が設けられますが、いずれも処理中の candidate 一件を中断はしません。進捗は複数回の実行で引き継ぎます。読めない range 一つは件数に含めて skip し、全体を abort しません。残りの range を表示し、未要約の body を無言で破棄しません。
- **hook transcript の記録と重複修復を再開可能に (#1681, #1682)** — transcript recording は turn/content identity ごとに冪等になり、`traceary store dedupe content-events` は過去の hook prompt/transcript duplicate を中断可能な batch で監査または quarantine します。既定は dry run です。`--apply` は event を restore 可能な archive へ移し、`--restore` はそこから event を再作成します。archive が保持するのは event の論理的なフィールドであって全カラムではないため、codec や availability の metadata は復元ではなく再構成されます。`--purge` は rollback window を終了してから body を回収可能にします。candidate は hook の `prompt`/`transcript` event に限定され、command 実行はこれらの event を生成しません。ただしこれは candidate query の性質であって、audit テーブル側の不変条件ではありません。`--apply` は event 行を削除するため、その event を参照する `command_audits` 行があれば archive されないまま cascade delete され、`--restore` でも復元できません（#1862）。
- **retention accounting が encoded extent を報告 (#1759)** — codec metadata がある payload の retention plan は encoded payload extent から stored-byte total を計算し、legacy identity length は fallback としてだけ使います。表示される reclaimable amount は decoded plaintext bytes ではなく物理 stored bytes です。selection と restore の保証は変わりません。
- **payload backfill が長時間実行でも durable な terminal state に到達 (#1789)** — `traceary store payload-backfill` は bounded window 内の各 checkpoint transition を、完了を含めて記録します。そのため一回の invocation が transition window を超えても、実行中のままに見える状態を残しません。引き続き再開可能で、上記の compatibility warning の意味は変わりません。
- **停止した search projection を通常の遅延と区別 (#1804)** — 適応的な縮小ループが 1 行まで縮んでもその行が lock duration cap 内に commit できない場合、store の起動時には汎用の `search projection catch-up incomplete; retrying on next initialization` だけを記録していました。これは通常の bounded batch と同じ行のため、広い検索が `index_incomplete` を返し続ける状態を通常の進行と区別できませんでした。今後は専用のメッセージとして、phase、source walk が停止した checkpoint、および復旧手順 `store search-projection resume --until-complete --lock-time <より大きな値>` を記録します。lock cap は generation の識別子に意図的に含まれないため、この resume は既存 generation がそのまま受け付け、rebuild も durable な進捗の破棄も発生しません。この状態が恒久的だとは断定しません。別の writer が cap を超えて lock を保持した場合も同じ形で現れるため、自然に解消する停止と解消しない停止は区別できないからです。行のスキップも新たな状態の永続化も行いません。lock 待ちと行の処理時間の分離は #1833 です。
- **orphan GC の失敗を対処可能に (#1795)** — `traceary store gc` が、候補をスキップしただけで毎回「再実行してください」と表示することがなくなりました。スキップした session ごとに失敗理由を表示し、「orphan range が残っています」の案内は未発見の range が実際に残る場合だけ表示します。スキップが再発するかどうかは断定しません。読めないデータは毎回同じ理由で失敗しますが、lock 競合や書き込み競合は次回成功し得るうえ、どちらも同じ error として届くためです。両者を見分けられるのは理由そのものなので、それを表示します。失敗詳細は上限で切り詰め、切り詰めた場合は明示します。session id と理由は端末へ出力する前に制御文字を除去します。
- **`store compact` のディスク容量案内 (#1790)** — 空き容量不足の拒否メッセージが shortfall、worst-case の source-size reservation、成功後も source-size の rollback copy が残ることを伝えるようになりました。運用者向けドキュメントに 1.1 倍の headroom と保持される rollback のコストを記載しました。必要容量自体は変更していません。
- **retention plan の破棄件数を公開 (#1786)** — `store retention plan` が破棄する本文の件数を表示し、置き換える marker より大きくないために何も reclaim しない候補が存在する場合だけ、その件数も表示するようになりました。選択処理は意図的に変更していません。`--keep-days` は容量最適化ではなく保持ポリシーであり、全候補に recovery が必須で、v2 の `reasons` field は `['age']` 固定の契約のため、別の reason を追加すると plan の適用を壊すためです。
- **レガシーの全文検索インデックスを退役 (#1718)** — migration-032 系列（`event_search_documents`、`event_search_fts`、`event_search_backfill_state`）は、bounded tiered projection が置き換えて以降どこからも読まれていませんが、書き込みのたびに維持され、ストア内に残り続けていました。長く使ったストアではファイル内で最大のオブジェクトになります（メンテナの環境では 24.7 GiB のうち 16.15 GiB、約 65%）。migration `000052` が初回起動時に維持を止めます。削除するのは writer trigger 8 個、`event_search_projection` view、`search_maintenance_control` だけで、いずれも定数コストです。migration は store を開くたびに無条件で適用されるため、数 GiB の `DROP TABLE` をそこに置くと、アップグレード後の最初の 1 回を拒否できないまま待たされるからです。テーブル本体の削除は明示的な別ステップにしました。`traceary store search-retire` が 3 テーブルを 1 トランザクションで削除します。冪等で（`already_removed`、exit 0）、数 GiB のストアでは数分かかることがありますが、中断してもロールバックされ何も変わりません。`DROP` はページを SQLite の free list に戻すだけなので、ファイルサイズを回収するには続けて `traceary store compact plan` / `apply` を実行してください。順序は固定です。`store compact plan` は当該系列が残っている間は失敗します（先に compact すると死んだ index を新しいファイルに焼き込むため）。残っている間は `traceary doctor` が保持バイト数と削除コマンドを示して警告します。**ロールフォワードのみです。** `store search-restore` はなく、バージョンを戻しても index は再構築されません。削除したデータが必要な場合は退役前に取得したバックアップから復元してください。必要なら事前に取得しておいてください。なお、family を残すことは downgrade の保険になりません。むしろ残したほうが危険です。v0.33.1 は 3 テーブルがすべて存在するかどうかで index を使うかを判断するため、残っている間はアップグレード時点で更新の止まった index を信頼し、不完全な結果を無言で返します。削除後は不在を検知して literal scan にフォールバックし、結果は正しくなります（走査するには広すぎるクエリを拒否するだけです）。（どちらにせよ downgrade には別のリスクがあります。#1618 の項目を参照してください。）検索自体は変わりません（本文一致は正本の復号走査がすでに判定していました）。詳細は `docs/operations/search-retirement.ja.md` を参照してください。
- **未使用の literal fingerprint candidate index を削除 (#1808)** — migration `000059` が、どの reader も依存していない 118,489,088 バイトの index を `literal_search_fingerprints` テーブルから削除します。2 つの fingerprint subquery は index の有無にかかわらず primary key で解決するため、query plan も generation も変わりません。migration は 7.1 GB の store で 0.096 秒でした（index の削除はページを書き換えずに解放するため）。これは実測値であって上限ではありません。他の migration と同じく store open 時に走り、wall-time の上限は設定されていません。SQLite は解放されたページを store 内で再利用しますが、`traceary store compact` / `VACUUM` を実行するまで filesystem には返却されません。
- **MCP から session-tier search 結果を公開 (#1727)** — MCP の `search` tool が、要約またはキーワードが query に一致する session trail を専用の `sessions` field で返し、`session_matches` または `session_projection_not_ready` reason を報告するようになりました。この schema 変更は意図的に `search` だけに限定しており、`list_events` と `get_context` は変更しません。
- **bounded search projection の既定予算を統一 (#1806)** — CLI と自動 catch-up path が共有する既定値を 1 つにし、generation configuration hash のずれを構造的に防ぎます。内部実装の変更であり、operator-visible な動作の変更はありません。
- **未リリースのtiered literal previewを削除 (#1725)** — undocumentedなCLIの`--tiered-preview` / `--deep` / `--continuation` entry pointと、MCPの`tiered_preview` / `deep` fieldを削除しました。これらは2026-08-02に追加されましたが、release tag（最新はv0.33.1）には一度も含まれていないため、deprecation windowは適用せず、bounded tiered path が唯一の検索経路として残ります。
- **canonical payload の圧縮書込み (#1618)** — v0.34 の canonical event と command-audit 書込みは、payload が小さくなる場合に versioned zstd codec を使い、それ以外は identity の TEXT を保持します。この変更は既存行を書き換えません。downgrade 用 fallback が必要なら、v0.34 を初めて実行する前に `traceary store backup create ~/traceary-pre-v0.34.db` を実行してください。v0.34 が圧縮行を書いた後は v0.33.1 以前の binary が body を garbage として読み、v0.34 の機能でそれを防ぐことはできません。`traceary doctor` は healthy な圧縮 store を warning にせず、representation と reader boundary を報告します。
- **command output の二重保存を停止 (#1675)** — 新規の `command_executed` は合成した `events.body`（`command` + `INPUT` + `OUTPUT`）を保存しません。アップグレード前に書かれた履歴の body は引き続き保持されます。新規書き込みで保持される実行記録は `command_audits` です。検索は body と独立に `command_text` / `input_text` / `output_text` を索引し続けます。list・doctor sensitive-path・replay failure hotspot は同一クエリで join した audit 列を読みます（行ごとの audit 再取得はしません）。body が空のとき、表示面は audit の command line を示します。履歴の reclaim は #1853 で別途扱います。
- **bounded search projection が pre-filter と session tier を提供します (#1717)** — projection 世代が complete かつ有効なとき、`traceary search` は fingerprint pre-filter で候補の復号を省略でき、session tier を別グループ `SESSIONS` として表示します。本文一致は正本テーブルを新しい順に走査して判定します。complete な世代がないストアでも検索はでき、本文一致の結果は正しいままです。tiered 経路は索引を参照するのではなく、候補を復号して 1 件ずつ判定するためです。ただし `SESSIONS` グループは世代が complete になるまで空であり、`traceary search` は stderr で session tier を参照しなかったことを伝え、`traceary store search-projection status` を案内します。state ごとに必要な操作は `docs/search-projection-rebuild.ja.md` にまとめています。MCP tool の `session_projection_not_ready` も従来どおり報告します（#1844）。失われるのは復号を省く能力で、大きなストアに対する広いクエリは candidate budget を使い切り、不完全なページを返す代わりに `index_incomplete` を報告します。したがって大きなストアで広い検索を使い続けるには再構築が必要です。v0.34 が退役させる migration-032 索引へのフォールバックはありません（#1718 の項目を参照）。3 文字未満のクエリはどの trigram 索引にも一致しないため、従来どおり bounded decoded scan で解決します。complete な世代はスナップショットなので、その後に記録された event は正本テーブルから読んで同じ結果に統合し、再構築の合間に検索結果が古くなることはありません。候補は source sequence 全体を公開順に走査し、保持するのは `offset+limit` 件だけなので、bounded window より多く一致しただけでクエリが利用不能になることはありません。
- **`traceary search --kind` が SESSIONS グループを空にしたことを伝えるようになりました (#1728)** — セッション要約とキーワードは kind 別の内訳を持たないため、`--kind` 指定時のセッションティアは絞り込まない結果を返すのではなく fail closed します。それを無言で行わなくなりました。`--kind` が指定されているときだけ、kind filter を外して同じセッション検索をもう一度実行し、一致があれば理由を stderr に報告します。報告するのは件数ではなく有無です。正確な件数を出すには、セッションティアから除外される event ページも含めて kind なしの検索全体を再現する必要があり、しかもその数字は利用者の次の操作を変えないためです。追加のクエリが走るのは `--kind` 指定時のみです。セッション行に対する filter の意味（`--from` / `--to` はセッションの開始時刻、`--failures` はセッション内のいずれかの失敗コマンド）は `docs/cli/README.ja.md` に明記しました。挙動自体は変更していません。

### Deprecated
- **`traceary sessions` の対話 dashboard は v0.34.0 で非推奨、v0.35.0 で削除 (#1765)** — 代わりに `traceary sessions --snapshot` を使ってください。互換期間中、snapshot と非 TTY の出力は変更しません。
- **`traceary top` は v0.34.0 で非推奨、v0.35.0 で削除 (#1688)** — 代わりに `traceary sessions`（`--snapshot` / `--snapshot --json` を含む）を使ってください。互換期間中、stdout はバイト単位で同一です。
- **`traceary tui` / `traceary dashboard` と bare `traceary` の TTY 既定動作は v0.34.0 で非推奨、v0.35.0 で削除 (#1687)** — cockpit command の代わりに `traceary sessions --snapshot`、bare default の代わりに `traceary --help` を使ってください。非 TTY の bare `traceary` は変更しません。
- **`traceary search --json` は v0.35.0 でオブジェクトになります (#1717)** — v0.34.x では従来どおり event オブジェクトのトップレベル配列を維持します。セッション階層ヒットはこの形状で表現できないため、セッションに一致した場合は件数と次の形状を stderr に通知し、stdout はバイト単位で変わりません。セッションを見るには `--json` を外してください。v0.35.0 で配列を `{"events": [...], "sessions": [...]}` に置き換えます。`docs/cli-stability.md` の「窓を延ばす」規定に基づく記録です。
- **`traceary memory admin graph add` / `graph list` と session label サーフェス全体を v0.34.0 で非推奨、v0.35.0 で削除 (#1689)** — 置き換え先はありません。reference store の `memory_edges` は 0 行、label 付き session は 0 件です。対象は `session label`、`session list --label`、`LABEL` 表列、`label` JSON フィールドで、互換期間中はすべて変更しません。

### Fixed
- **`store compact` が自身の手順書どおりの操作で deadlock しなくなりました (#1845)** — `plan` のあとに `store search-projection status` を実行すると 0 バイトの `-wal` と 32 KB の `-shm` が残り、以降の compaction コマンドはその存在だけを理由に、何度やっても同じ失敗を返し続けていました。抜け出す手段は無関係な書き込みコマンドを一度実行することだけで、それはどのメッセージにもドキュメントにも書かれていませんでした。`plan` は `apply` / `resume` と同様に preflight 全体で store の exclusive lease を保持するようになり、保持している間に限って stale な WAL 一式を拒否ではなく削除します。拒否する対象は変わりません。`-journal`、regular file でない sidecar、そして長さが非ゼロの `-wal`（commit 済み frame を保持しうるのはこれです）。`-shm` のサイズは判定に使いません。[SQLite WAL format](https://www.sqlite.org/walformat.html) のとおり database content を持たず fsync もされないためです。この recovery は「呼び出し側が lease を保持している」ことを明示的に宣言した場合にだけ有効なので、preflight 全体では lease を保持しない prepared-upgrade path は従来どおり拒否します。拒否メッセージは sidecar の種別とサイズ、および対処方法を示すようになりました。
- **projection 再構築が構築中もソーステキスト上限を維持するようになりました (#1796)** — eviction が source 走査の完了を待たず、走査と交互に実行されるようになりました。これにより導出された上限が、事後合計ではなく構築中の各時点で効きます。各バッチは永続化された `recent_source_bytes` カウンタを上限と比較し、追加投入の前にその世代の最古のドキュメントから evict するため、プロセス再起動をまたいでも上限が維持されます。従来は最後のソース行を走査し終えるまで投入分をすべて保持していました。408,893 イベントの store での実測では、`recent_source_bytes` は走査中ずっと 690,432,000 の上限に対し 690,430,718 に張り付いていました。マイグレーション `000058` はこのカウンタを追加し、旧バイナリが再構築途中で残した世代を再開始します。**上限されるのは保持ソーステキストであり、インデックスバイトではありません** — 後述の再構築ピークの制限を参照してください。予算が何を上限し何を上限しないかは `docs/search-projection-rebuild.ja.md` に明記しています。

### 既知の制限

v0.34 が約束するはずだったもののうち 2 つは約束できておらず、さらに構築しているものの 1 つはどこからも読まれていません。前者 2 つはリリースゲート（[#1620](https://github.com/duck8823/traceary/issues/1620)）で実測し、測定値のほうを調整するのではなく主張を取り下げました。3 つ目はリリースを切る作業中に判明したものです。黙って落とした主張は、まだ主張しているのと同じに読まれます。したがって 3 件ともここに明記します。この v0.34.0 エントリのゲート実測値は、以下のものも、上の Fixed 節に引用したものも、すべて `modernc.org/sqlite v1.55.0` で計測したものです。v0.34.0 が同梱するのは上流の journal rollback における corruption 修正を取り込んだ v1.56.0 なので、これらは出荷バイナリの正確な性質ではなく「その engine で計測した値」として報告します。

- **store は bounded ではありません。増加が遅くなっただけです (#1797)** — Wave 3 の施策でリファレンスコーパスは 24.71 GiB から 2.96 GiB になりましたが、レコードごとに増える分の大半は破棄できません。`select_discardable_event_bodies.sql` は `WHERE e.kind = 'transcript'` で始まり、`command_audits` は retention path から到達できません。30 日ウィンドウでの実測（300,282 イベント、非圧縮）では、破棄不能分がイベントあたり 2.67 KiB（うち `command_audits` テキスト 2.12 KiB、`prompt` body 0.55 KiB）、gc がいずれ破棄できる transcript body はイベントあたり 0.35 KiB です。つまりレコードが積む量のおよそ 80% は決して破棄できません。これは利用のしかたではなく設計の性質です。月あたりの数値ではなくレコードあたりで書いているのは、月あたりが「レコードあたり x 月あたりレコード数」であり、このソフトウェアに属するのは前者だけだからです。コマンド出力や入力プロンプトまで破棄対象を広げる案は検討のうえ却下しました。オペレータが生成した内容を不可逆に削除して数値を買う手段だからです。
- **`--index-family-bytes` は定常状態の目標値であり上限ではありません。再構築ピークを上限するものはありません (#1796, #1753)** — #1796 が上限するのは recent ティアが保持する**ソーステキスト**で、これは構築中のどの時点でも維持されます。インデックスバイトは上限しません。408,893 イベントの store、上限 1.43 GiB での実測では、`recent_source_bytes` が 690,432,000 の上限に張り付いたまま、インデックスファミリは 3.99 GB から 10.32 GB に増え、その後 cleanup バッチ 5 回で 14.31 GB 以上に達し、そこでボリュームの空き容量が尽きて `database or disk is full` で停止しました。したがって 14.31 GB はピークではなくピークの下限です。**空き容量を設定予算から見積もらないでください。** 再構築が容量不足で失敗しうることを前提にしてください。projection は store を開くたびに自動で catch-up します。容量が厳しい場合は `traceary store search-projection abort` で世代を永続的に park できます。自動 catch-up は再開せず、`resume` も failed 状態の世代を受け付けないため再開できません。先へ進む手段は `traceary store search-projection start` だけで、これは世代を**置き換えて**最初から再構築します。abort した実行の途中までの進捗は引き継がれません。`index_family_within_budget = -1` は**不明**を意味し、「予算以下」を意味しません。数 GB の store では判定に必要な測定が期限内に終わらないため、構築中ずっとこの値になります。詳細は `docs/search-projection-rebuild.ja.md` を参照してください。
- **recent 全文ティアは現在 write-only です (#1842)** — 構築・上限管理・evict・回収・測定は行われますが、どこからも読まれていません。`8cae0ab0` が FTS による候補選択を decode walk へ置き換えた際に最後の reader が失われ、v0.34 を切る段階までどの surface もそれを検知していませんでした。したがって `--index-family-bytes` が買うのは検索到達範囲ではなく保持量であり、大きな store では通常このティアがファイル内で最大のオブジェクトです（#1620 の実測では 17.4 GB のファイル中 9.0 GB）。検索結果には影響しません。このティアを空にしても結果は変わりません。削除するか検索から読ませるかは #1842 で決めます。

## [v0.33.1] - 2026-07-31

### Fixed
- **フック配信 ID と one-shot ライフサイクル契約 (#1576, #1582)** — フック配信 ID が長さプレフィックス付きの ID フィールドを使用するようになり、区切り文字を含む構成要素同士の衝突を防止します。`traceary session run` はキャンセルまたはタイムアウトとの競合時にも識別可能な子プロセス所有の終了結果を保持し、ラッパーが終了処理を所有している間はネストした session-end フックを無視します。終了理由、終了コード、ライフサイクル所有権、修復手順、レポートのリネージも文書化しました。
- **使用量エビデンスの排他性 (#1580, #1581)** — Codex rollout の探索がファイル名境界を必須とし、競合するセッションメタデータを拒否し、複数候補が一致した場合は fail closed するようになりました。bundle import は加算型の排他性 claim を保持し、競合をスキップするのは `skip` ポリシーの場合だけに限定します。不正な排他性メタデータを拒否し、それ以外の競合を `ErrConflictingUsageObservation` として報告します。
- **境界付きでプラットフォーム安全な Kimi capture (#1577, #1579)** — Kimi 使用量の読み込みに、内容を露出せずにサイズ超過の source と行を拒否する回帰テストを追加しました。ファイルシステムベースの source は Unix プラットフォームを明示的なサポート対象とし、未対応プラットフォームでは使用量 sample を捏造せず fail closed します。
- **利用不能な使用量の明示的なレポート (#1578)** — 使用量レポートが JSON、MCP schema、text output に `unavailable_observations` を公開し、counter がすべて利用不能な observation と、accounting rule によって除外された既知の代替 evidence を区別するようになりました。

### Notes
- このパッチは、フック配信 ID、one-shot の終了動作、使用量 source の排他性と境界、プラットフォーム処理、レポートのリネージ、利用不能 observation の分類を強化します。ネットワーク傍受、billing dashboard のスクレイピング、prompt/response body の保存は有効化せず、privacy boundary は変更しません。
- リリース成果物と Homebrew Formula の checksum は、tagged release workflow だけが生成して commit します。この準備変更では、それらを予測または手書きしません。candidate verification boundary については `docs/release/v0.33.1-qa.ja.md` を参照してください。

## [v0.33.0] - 2026-07-31

### Added
- **スケーラブルな metadata retrieval (#1553, #1569)** — list/context query は、正規化timestampとcovering access pathを持つtrigger-maintainedな永続event metadata projectionを使います。additive migrationは既存rowをbackfillし、pre-projection writer互換を保ち、大きなevent bodyのoverflow pageをmetadata readから隔離します。
- **上限付きhistory searchとMCP retrieval (#1551, #1552, #1554)** — full-text search、list、context、MCP event pageは、上限付きprojection、keyset continuation、明示的なresponse budget、truncation metadataを使い、上限なしのevent bodyをmaterializeしません。
- **token効率のよいhost guidance (#1555, #1557)** — package済みskillはDiscovery → Inspection → Detailの段階的retrievalを強制し、MCP schema sizeを対応host全体でbudget化してregression testします。

### Fixed
- **read-onlyなgarbage-collection preview (#1571)** — `traceary store gc --dry-run`はstoreをinitialize、migrate、delete、update、vacuumしません。read-only SQLite connection上のcount-only queryを使い、event、session、memory、memory edgeに対するapply順序のsemanticsを保持します。未作成または未migrationのstoreに対するpreviewはstoreを作成・migrationせず失敗するため、先に`traceary store init`を明示実行してください。
- **memory hygieneの安全性とcost上限 (#1556)** — scanとsimilarity workはresume可能かつboundedです。applyはexpire/reject/supersedeの前に要求IDと関連candidateだけを再検証し、stale evidenceではfail closedします。
- **hookとhost packageの正確性 (#1526, #1574, #1575)** — command-auditのpolicy denialを明示分類し、post-upgrade verifierがcanonical Grok inventoryを受理し、Codex rollout session IDをglobではなくliteralとして扱います。
- **multi-GiB release evidence (#1558)** — privateなsynthetic 2 GiB fixtureでprojection-only metadata path、copy上のmigration 31–34、FTS progress、MCP aggregation、bounded huge-body retrievalを検証します。公開artifactはmetricsだけを含み、固定250 ms gateに対するPhase-A p95 0.079708 msを記録します。

### Notes
- migration 31から34はadditiveかつmigration-safeです。既存event/session dataを削除せず、metadata access pathをbackfill・維持し、telemetryも有効化しません。
- bounded retrievalはcanonical body availabilityとtruncation semanticsを保持します。release evidenceにprompt、response、cursor、workspace、raw spool payloadを含めません。
- PR #1587（`129fa58b`）とPR #1589（`bcda8f4a`）で完了したlocal test隔離を含むrelease QAは、[v0.33.0 release QA](docs/release/v0.33.0-qa.ja.md)に記録しています。
- install済みhost packageは現在のTraceary versionでrefreshしてください。`traceary doctor`はstale packageとrefresh済みpackageを区別します。

## [v0.32.1] - 2026-07-25

### Fixed
- **大容量 store の診断と確認 (#1539, #1542)** — `traceary doctor --json --warnings-ok` は、regular store file が 2 GiB 以上の場合、SQLite を開かず event / payload data も読まない、完了済みの metadata-only diagnostic を返します。最新 event を body なしで確認する正確なコマンド `traceary list --limit 1 --fields ts,kind --color never` は、live store 全体の初期化や sort ではなく、index を使う read-only の bounded metadata query を使います。[large-store doctor ガイド](docs/operations/large-store-doctor.ja.md) と [large-store list ガイド](docs/operations/large-store-list.ja.md) を参照してください。
- **Grok の local-repository plugin refresh (#1540)** — Grok installer は canonical な `traceary-grok` package に収束します。legacy の local-repository identity は別に報告し、明示的かつ source-bounded な `--migrate-local-repo-identity` 指定時だけ migrate します。通常の refresh では削除しません。[Grok plugin 更新ガイド](docs/integrations/grok-plugin.ja.md#local-repository-identity-migration) を参照してください。
- **upgrade 後の plugin readiness (#1523)** — `traceary doctor` が対応する全 host package の installed version を検証し、pass、明示的な skip、stale package を区別します。日英の refresh guide には安全な activation と remediation 手順を追加しました。
- **native Grok plugin の解決 (#1522)** — Grok package の名前を `traceary-grok` に変更し、同名の Claude package を native integration と誤認しないようにしました。doctor は installed route と resolved route を別々に報告し、legacy shadowing は fail closed します。
- **Codex headless final-turn 診断 (#1519)** — manifest だけから final-turn coverage を推測せず、本文なしの prompt 数と final turn 未観測数を doctor が報告します。
- **Antigravity headless permission (#1521)** — doctor が安全な scoped hook permission と plugin install を分け、duplicate/broad/interactive/unsandboxed grant を警告します。最小 permission set も文書化しました。
- **partial usage 診断 (#1532)** — Grok の decode failure では child exit status を変えずに冪等な unavailable evidence を残し、Codex は有効な partial counter を保持して `--` を尊重し、Claude は保存済み usage に reportable timestamp を要求して黙って補完しません。

### Notes
- この patch は diagnostic、host-plugin readiness、usage observation の分類を変更します。network interception、billing dashboard scraping、prompt/response body の保存は有効化しません。
- release artifact と Homebrew Formula の checksum は tagged release workflow が生成・commit するものです。この準備変更では推測や手書きをしません。candidate の検証境界は `docs/release/v0.32.1-qa.ja.md` を参照してください。
- 関連 PR の review では独立 external reviewer topology を利用できませんでした。各 merge 判断では maintainer が残リスクを明示的に了承しており、本 release note は topology が充足されたとは扱いません。

## [v0.32.0] - 2026-07-24

### Added
- **Provider 非依存の usage accounting (#1456)** — additive migration により、finalized/pending availability、call/run/session-snapshot scope、additive/latest-snapshot/excluded accounting、型付き token/cost dimension、不変の provider identity、snapshot supersede、source 間の排他 claim を追加しました。prompt/response は保存しません。
- **構造化 run lineage (#1453)** — 不変の host/run identity に parent run、Traceary session、batch、ticket、repository、pull request、head SHA、packet hash/bytes、tool-output bytes を保持できます。cycle、競合 replay、存在しない parent は fail closed します。
- **検証済み multi-host usage adapter (#1451, #1447, #1455, #1450, #1452)** — 本文なし terminal/local source から、Codex、Claude Code、Gemini CLI、Antigravity、Grok Build、Kimi Code を検証済み granularity で取得します。unavailable / partial source を推測 counter に変換せず明示します。
- **Snapshot-consistent CLI/MCP usage report (#1449)** — `traceary report` と MCP `get_report` は current finalized observation だけを集計し、unavailable dimension を保持し、provider-reported cost と estimated cost を分離し、run fact の重複を除外し、source ごとの complete/partial 範囲を返します。

### Changed
- **Versioned host-source / privacy contract (#1448)** — provider が報告する local source、retry/stream boundary、additive と snapshot の意味、許可する metadata を host ごとに定義しました。network interception、billing dashboard scraping、本文を含む hook、token count 推測、default telemetry は対象外です。
- **Release accounting QA (#1457)** — 8 日間の complete report と隔離した headless probe により、focused completion をすべて分類し、Codex/Grok terminal counter を重複なしで照合し、private body を読まず unavailable/partial host path を記録しました。

### Fixed
- **Codex queued-capture 診断 (#1498)** — doctor は committed usage と durable hook spool に安全に queue 済みの evidence を区別し、capture が存在しないという誤報を避けます。
- **上限付き current-first spool replay (#1504)** — hook delivery は現在イベントを上限付きで公平な retry batch より先に処理します。並行 consumer は分離した inflight file を claim し、link payload を拒否し、stale claim を上限なしの起動処理なしで復旧します。
- **Grok report timestamp (#1506)** — headless usage に Unix epoch ではなく UTC の ingest time を割り当て、同じ provider identity の正確な replay は Traceary session をまたいでも冪等に保ちます。

### Notes
- migration `000027` から `000030` は additive かつ rollback-compatible です。既存 event/session body を書き換えず、network telemetry を有効にしません。
- follow-up 修正後の既知 live Codex/Grok headless probe は availability 100% でした。upgrade 前の hook spool backlog は運用負債として監視し、v0.32 の上限付き current-first replay で drain します。
- release 全体の証跡と残る運用確認は `docs/release/v0.32.0-qa.ja.md` に記録しています。

## [v0.31.0] - 2026-07-22

### Added
- **payload class 別 retention 契約 (#1446)** — destructive executor より先に、版付き plan schema と日英の安全設計で、厳密な候補 identity、recovery 証拠、期限、確認、crash recovery、rollback を定義しました。
- **復元可能な raw-body retention (#1444)** — 明示的な `store retention plan|apply|restore` で、event/session/source metadata を保持したまま、対象となる prompt、transcript、command-audit の body を prune できます。plan は厳密 identity と検証済み recovery archive を固定し、apply/restore は transaction、確認、冪等性、中断後再開を備えます。
- **archive / SQLite backup の容量 retention (#1443)** — 明示的な `store retention files plan|apply` で、期間・件数・割り当て byte 上限を class ごとに独立して適用します。executor は現在の store に一致する検証済み recovery floor を保護し、不完全な証拠を拒否し、inventory 全体を再検証し、root 内に閉じた lock/journal/ledger と race-safe tombstone を使います。

### Changed
- **読み取り専用 retention readiness と release dogfood (#1445)** — opt-in の doctor/status check が、plan を作成・適用せず body と archive/backup の容量を報告します。copied-store drill で誤 confirmation、exact apply、retry 収束、archive/backup restore、代表 metadata/full-body read、SQLite integrity を確認しました。
- **read surface の body availability (#1444)** — CLI/MCP projection は空 content を捏造せず、構造化 availability metadata で保持済み body と意図的に利用不可の body を区別します。

### Fixed
- **unsafe retention root の readiness (#1486)** — doctor が descriptor に基づく `apply_root` の所有者・mode 証拠を報告し、group/other-writable、非所有、未対応、不明の root を警告します。exact apply は同じ fail-closed 判定を再利用し、手動実行のままです。

### Notes
- migration `000026` は追加のみで rollback 互換です。通常の upgrade では body prune や file 削除を行いません。
- v0.31 の raw-body / file-capacity plan/apply/restore は明示的・手動・opt-in であり、install、update、hook、doctor、通常の read command はこれらの plan を適用しません。既存の automatic archive-before-GC は `retention.mode=archive_then_gc` による別の opt-in 機能で、既定値は `disabled` のままです。SQLite compaction も別操作のままです。
- MCP tool の追加はありません。release QA と recovery 証拠は `docs/operations/retention-dogfood-v0.31.ja.md` に記録しています。

## [v0.30.0] - 2026-07-22

### Added
- **上限を明示した本文なしのイベント参照 (#1439, #1428, #1433, #1459)** — list/search の projection でイベント本文を読まずに、安定した field 選択、truncation metadata、構造化 handoff の command provenance を返せます。SQLite は本文を全件ロードして後で捨てず、要求された列だけを読みます。
- **workspace attribution と delivery の診断 (#1431, #1435, #1429, #1465, #1467)** — 加算的な provenance table で session の canonical workspace と event ごとの effective workspace を分離し、複数ホストからの同一 hook 再送を冪等化しました。履歴を削除せず、workspace conflict、exact redelivery、明示的な上限付き heuristic candidate を報告します。
- **one-shot lifecycle の明示モデル (#1430, #1436, #1434, #1473)** — session に runtime mode と terminal reason を記録します。`traceary session run` は success / failure / timeout / signal を一度だけ確定し、`session repair-one-shot` は stale な one-shot 行を dry-run 優先で修復します。並行 writer の検証も追加しました。
- **CLI/MCP 共通の振り返り report (#1438)** — MCP `get_report` と `traceary report` が complete/partial 集計 metadata、source ごとの観測件数・時刻範囲、明示的な `result_cap` truncation provenance を共有します。

### Changed
- **report の command・failure・interval semantics (#1440, #1432, #1438)** — wrapper command と failure reason を一貫して正規化しました。日付のみの境界は明示 timezone と暦日を含む終了、RFC3339 の終了は従来どおり正確な排他境界を使い、全 report source で一つの request snapshot を共有します。
- **read surface の文言と制御 (#1458)** — `--wide` を誤った固定列数ではなく「従来のタブ区切り形式」と説明します。report の `--page-size` は内部 paging だけを制御し、部分集計には明示的な `--result-cap` が必要です。

### Fixed
- **Antigravity Stop の exact-redelivery replay (#1465)** — copied-store dogfood で、Stop の再送が受理済み event 一件のままで、計測した exact duplicate rate が release 閾値を下回ることを確認しました。
- **report page の無制限 allocation (#1479)** — CLI と MCP は 100,000 を超える page size を report 実行前に拒否します。巨大整数でも slice allocation の panic ではなく通常の validation error を返します。

### Notes
- v0.30.0 の SQLite migration は加算的で rollback 互換です。既存の session/event 行を書き換えたり削除したりしません。
- MCP は read-only の新規 `get_report` を含む 9 tool を公開します。
- release 全体 QA と修正済み follow-up は `docs/release/v0.30.0-qa.ja.md` に記録しています。

## [v0.29.0] - 2026-07-20

### Added
- **Kimi Code を first-class サポート (#1393)** — Kimi Code CLI（0.27.0 で live 検証）を Traceary のホストとしてネイティブ対応。`integrations/kimi-plugin/` パッケージとして提供し、1 つの `kimi.plugin.json` manifest に 10 個の lifecycle hook rule、Traceary MCP server、3 つの共有 memory/session skill を宣言。`scripts/install-kimi-plugin.sh` でインストールし（公式の local install を再現: generation dir へのステージ、atomic な symlink 切替、`enabled` 状態を保持した `installed.json` 更新）、`traceary doctor --client kimi` で確認できます。
- **Kimi hook contract と sanitize 済み fixture (#1394)** — SessionStart/End、UserPromptSubmit、Pre/PostToolUse、PostToolUseFailure、Stop、SubagentStart/Stop、Notification、（auto trigger の）PreCompact/PostCompact の payload contract を live probe し、sanitize 済み fixture と fixture を検証する contract test としてコミット。
- **Kimi の session / prompt / tool / transcript 記録 (#1396)** — 非公開の `traceary hook kimi` アダプタが snake_case payload を共有 hook runtime に正規化（content block の prompt をテキスト化、`tool_output` を audit 出力へ、`error{code,message,retryable}` を message→code→unknown の fallback 付きの失敗シグナルへ）。assistant の transcript は session wire log（`session_index.jsonl` → `agents/main/wire.jsonl` の `content.part` think/text block）から best-effort で復元し、読み取りは symlink 解決後に Kimi home の sessions root 配下に限定。
- **Kimi の compact / subagent ライフサイクル (#1397)** — `PreCompact`/`PostCompact` の marker（`trigger`。summary 本文なし）と、Agent tool の `PreToolUse`（`tool_call_id` で相関）+ `SubagentStop`（latest-active-child fallback。Claude と同一 semantics）による subagent の親子紐付け。
- **Kimi の doctor チェック (#1399)** — `traceary doctor --client kimi`（opt-in）が CLI 検出、plugin の install/enable/version 一致、検証済み 10 ルールに対する hook coverage、MCP 登録（plugin 宣言または `mcp.json`）、skill 一覧を報告。probe エラーが private path を露出しないことも保証。
- **日英の Kimi ガイドと dogfood 証跡 (#1400)** — install / coverage / トラブルシューティングのドキュメント、README の host テーブルへの行追加（Full capture tier）、および live dogfood（plugin 経由で session/prompt/audit/transcript/session end を記録し、live session から MCP 応答）。

### Fixed
- **Claude 版 session-history skill を共通文言に統一 (#1412)** — 他の 5 ホストが 1 つの文言に揃う間に Claude 版が drift していました。共有 skill parity check の下、全 6 ホストのパッケージが byte 一致になりました。

### Documentation
- **README の host テーブルに欠けていた Grok 行を追加 (#1409)** — 公開済みの host-coverage matrix と一致する内容で補完。
- **host coverage matrix の status 意味を明文化 (#1410)** — `wired` / `available` / `unsupported` を文書化（ホストの能力ではなく配線状態）、host-contract の語彙との関係も併記。
- **Kimi install script の swap 経路テスト (#1411)** — direct-copy からの移行、generation flip + prune、一時 link のクリーンアップを sandbox 化した振る舞いテストで固定。

### Notes
- v0.29.0 に破壊的な SQLite migration はなく、MCP ツールの追加もありません。
- Kimi Code の hook は plugin manifest 経由でのみ配布されます。`traceary hooks install --client kimi` は意図的に fail-closed（`~/.kimi-code/config.toml` への TOML マージは行いません）で、`traceary hooks print --client kimi` が手動設定用の TOML rule を出力します。
- Kimi 公式 marketplace への提出はこのリリースのスコープ外です。

## [v0.28.0] - 2026-07-17

### Added
- **Archive-before-GC dogfood 決定ログ (#1373)** — multi-GB store の copy 演習（dry-run/apply/verify）、automatic mode は既定 disabled、#1386 フォローアップの扱いを記録。
- **手動 archive-before-GC (#1371)** — `traceary store archive create|verify|restore` が GC 適格な cold 行を版付き package（gzip tar + manifest digest、任意で env 経由 passphrase）へ export し、完全性検証後に限り `--delete-after-verify` で厳密 identity 削除できます。restore は PK 冪等です。
- **Grok marketplace 公開パッケージ (#1301)** — marketplace catalog テンプレート + generator、clean-home install/update/uninstall smoke、二言語の投稿/導入 docs。ローカル install は決定的 fallback のまま。
- **opt-in automatic archive-then-gc (#1372)** — `config.json` の `retention.mode=archive_then_gc`（既定 `disabled`）が session start/end で opportunistic に archive+delete-after-verify を実行。DB 単位 lease、interval marker、passphrase は env 名のみ、doctor `archive-retention` で状態表示（秘密は出さない）。

### Fixed
- **opportunistic GC 下の stale-active-sessions backlog (#1363)** — session GC が hook soft deadline と競合しないよう切り離し（30s timeout）、session end でも実行、interval を 1h に短縮、`doctor --fix` で `session gc` を適用可能に。
- **バイナリ upgrade 後の host plugin version drift (#1361)** — ホスト別 refresh ヒントの明確化、post-upgrade チェックリスト docs、Grok install path 検出、Antigravity dual-path で健全 path があるとき不完全 twin を soft-skip。

### Changed
- **store gc の古い extracted candidate を hard DELETE ではなく decay に変更 (#1368)** — `store gc --target memories`（および `all`）は、14 日窓を超えた未レビューの `extracted` / `extracted-hidden` / `compact-summary` candidate を即削除しません。`status=expired` へ遷移し、keep-days の物理 GC まで restore 可能です。
- **rejected メモリも store gc の keep-days 対象に (#1369)** — `store gc --target memories`（および `all`）は `status=rejected` かつ `--keep-days` より古い行を `expired`/`superseded` と同様に物理削除します。accepted / candidate は対象外。dry-run の件数表示は従来どおりです。

### Notes
- v0.28.0 に破壊的 SQLite migration はなく、新しい MCP tool もありません。
- automatic archive-then-gc は **opt-in**（`retention.mode` 既定 `disabled`）。
- Grok public marketplace 掲載は `docs/integrations/grok-marketplace-submission.ja.md` に従い release tag の SHA を pin して xai-org/plugin-marketplace へ PR する運用です（ローカル install は継続サポート）。

## [v0.27.0] - 2026-07-17

### Fixed
- **hook spool replay (#1342, #1353, #1355)** — timeout-kill された hook は durable spool record を残し、後続 hook と `traceary doctor --fix` が oldest-first の bounded batch で drain します。session start / subagent start/stop は既に記録済みの境界を success 扱いし、部分 commit 後の backlog を解消します。
- **memory-extract queue drain (#1343)** — 未処理 extraction job を session key に限らず relaunch し、総試行上限と terminal GC（retention 後）で収束します。
- **stale managed hook generation (#1345)** — doctor がインストール済み Traceary 管理 hook の timeout を現行 generation と比較し、`doctor --fix` で refresh できます（典型: Gemini `timeout: 5000` vs パッケージ `10000`）。

### Changed
- **hook soft deadline (#1344)** — host 向け hook は既定 8s の soft deadline（パッケージ 10s budget 未満。`TRACEARY_HOOK_SOFT_DEADLINE` で上書き）。detached worker は signal のみ。doctor は ~1 GiB 超で `store-size` WARN。
- **memory/bundle ファイル分割 (#1346)** — lifecycle 作業前の 800 行目安に沿った behavior-preserving 分割。

### Notes
- v0.27.0 に破壊的 SQLite migration はなく、新しい MCP tool もありません。
- **v0.28.0 へ defer（#1341 で明示）:** #1264 memory inbox decay/restore、#1309 archive-before-GC、#1301 Grok public marketplace。ローカル Grok インストールは matching release tag から継続サポート。

## [v0.26.1] - 2026-07-16

### Fixed
- **dotenv の誤検出** — sensitive-path は先頭の `.` を要求（`.env` / `.env.*`）。bare な `env` や shell の “env vars” 定型句で `list --sensitive` が溢れない。
- **replay timeline の肥大化** — HTML/Markdown replay の timeline activity は `traceary timeline` と同じ 72 rune 上限を使い、数 MB の prompt/transcript 本文を生埋め込みしない。

## [v0.26.0] - 2026-07-16

### Added
- **sensitive-path audit 分類 (#1257)** — command audit を dotenv / SSH / cloud credential / browser profile / 鍵材料の intent として分類します（secret redaction と host capture coverage とは別 claim）。`traceary list --sensitive`、`show --json` の `command_audit.sensitive`、doctor の `sensitive-access-audit` で表示し、blocking はしません。
- **host 申告 session model (#1265)** — additive な `sessions.model` に host が渡した opaque な model 文字列を保存します（Claude/Codex hook）。host が省略したら空。捏造しません。sessions JSON は `model,omitempty`。
- **Markdown replay (#1262)** — `traceary replay --format markdown` が GitHub 表示可能な digest を書き出します（本文は truncate + fence 安全化）。既定 HTML は変更なし。
- **期間指定 retrospective report (#1263)** — `traceary report` が `[from,to)`（既定は直近7日）の sessions / capture coverage / failures / failure_loops / top_commands を集約します。成功時 exit code は 0。

### Documentation
- **OTel GenAI export 決定 (#1258)** — conventions が experimental な間のネットワーク export は no-go。local-first 既定を維持（`docs/research/otel-genai-export.ja.md`）。
- **次ホスト評価 (#1256)** — Copilot CLI を第一候補、opencode は二次ウォッチ。このリリースでは host package なし（`docs/research/next-host-evaluation.ja.md`）。

### Notes
- v0.26.0 の SQLite migration は additive な `sessions.model` のみ。
- 新しい MCP tool なし。既定のネットワーク telemetry なし。

## [v0.25.0] - 2026-07-16

### Fixed
- **退役した `integration` command stub の削除 (#1266)** — v0.20.x 以降に削除予定だった残骸 `traceary integration` subtree を取り除きました。unknown-command 挙動をテストと integrations verifier で固定します。

### Changed
- **doctor / hook_runtime のファイル分割 (#1259)** — 巨大化した `doctor.go` / `hook_runtime.go` を既存責務に沿って分割し、意図的な挙動変更なしでホスト作業の変更増幅を抑えます。
- **packaged hook script の single-source 化 (#1260)** — 互換ラッパーの正本は `scripts/hooks/*.sh`（prompt / compact / Grok を含む）です。package membership を明示し、`integrations sync-hooks` でコピーを再生成、`integrations verify` がドリフトで失敗します。
- **host coverage matrix の正本化 (#1261)** — lifecycle × host マトリクスの機械可読正本は `application/hostcoverage/matrix.json` です。日英 docs 表を生成・検証し、doctor の host-capability メッセージと event-coverage enrichment 期待値も同じ embedded matrix を読みます。

### Documentation
- **Grok 0.2.101 再 probe (#1299, #1300)** — live 再 probe でも standalone な `PostToolUseFailure` / `PermissionDenied` / `SessionEnd` は未発火で、subagent spawn は `spawn_subagent` tool のみ（`SubagentStart` / `SubagentStop` の parent/child hook 契約なし）。coverage は `docs/hooks/host-contract.json` と unavailable 設計メモに version 付きで残します。

### Notes
- v0.25.0 に破壊的な SQLite migration はなく、新しい MCP tool もありません。
- **明示的に延期（#1312 に記録）:** #1301 の public Grok marketplace 公開。ローカルソース導入は引き続き `scripts/install-grok-plugin.sh` + 対応タグでの `traceary doctor --client grok` をサポートします。
- memory inbox decay/restore (#1264) と archive-before-GC (#1309) はこのリリース対象外です（後続マイルストーンで追跡）。

## [v0.24.0] - 2026-07-16

### Fixed
- **Antigravity の空 `workspacePaths` (#1308)** — `agy` 1.1.x が untrusted / headless 実行などで `workspacePaths: []` のまま hook を発行しても、`hooks.json` ディレクトリではなく host process の cwd 連鎖から project workspace を復元します。既定の workspace filter でも event が見えるようになります。doctor は `~/.gemini/config/plugins/traceary` と `~/.gemini/antigravity-cli/plugins/traceary` の両方で version / MCP 登録を検査します。
- **Claude print mode の transcript (#1307)** — `claude -p` の Stop は JSONL flush と競合し、`transcript_path` に assistant 行がまだ無いことがあります。Stop payload の `last_assistant_message` にフォールバックし、空の場合は成功 transcript を捏造しません。
- **remember skill の candidate 契約 (#1288)** — Claude / Codex / Gemini / Antigravity / Grok の `traceary-memory-remember` は `manage_memory action=propose` を使い、明示 remember を `status=candidate`（never auto-accepted）に揃えます。package 間コピーは同一で、`accepted` 矛盾が戻ると `integrations verify` が失敗します。

### Added
- **AI-safe sessions snapshot profile (#1245)** — `traceary sessions --snapshot --json --profile ai` が agent resume 向けに bound した envelope（retrieval hint、件数 / hygiene、大きい body や candidate fact 配列なし）を返します。既定の operator snapshot JSON は変更しません。
- **tool-aware audit compact summary (#1243)** — list / snapshot の read 面で大きい `Edit` / `Write` / `Read` / shell audit body を path・size・hash・head/tail と `traceary show` hint の summary に投影します。永続化と `traceary show` はフル fidelity のままです。
- **retry-loop doctor diagnostics (#1244)** — `traceary doctor` が recent failed command audit を workspace / agent / command / error class（EISDIR、missing path、oversized file、sandbox bypass 等）でまとめ、sample event ID と preflight hint を出す読み取り専用 `retry-loops` check を追加しました。

### Notes
- v0.24.0 に破壊的な SQLite migration はなく、新しい MCP tool もありません。
- **明示的に延期（#1310 に記録）:** #1264 memory inbox decay/restore と #1309 archive-before-GC は High-risk の multi-PR トラックのままです（後続マイルストーン。v0.25.0 では未出荷）。archive/GC の自動実行は導入時も fail-closed / opt-in です。このタグでそれらの機能を出荷したとは扱わないでください。

## [v0.23.0] - 2026-07-14

### Added
- **Grok Build 契約の検証 (#1273)** — Grok Build 0.2.99 の実環境 payload を機密情報を除いて取得し、version 付き fixture で session、prompt、tool、Stop、compact の対応 field を固定しました。未観測の独立した失敗、session end、subagent の関係は推測せず、利用不可と明示します。
- **Grok のネイティブ識別子と core runtime (#1274, #1275)** — `grok` を Traceary の正式な host とし、session、prompt、tool audit、Stop のネイティブ hook entrypoint を追加しました。Stop の transcript 取得は host が渡す `updates.jsonl` を読み、Grok が hook 完了後に最終メッセージを追記する場合は durable な分離 retry job で再試行します。
- **Grok compact lifecycle marker (#1276)** — `PreCompact` と `PostCompact` は検証済みの `source` field から前後の phase marker を別々に記録します。source がない場合は unavailable として保存し、summary 本文や未検証の subagent 関係を生成しません。
- **Grok ネイティブ plugin (#1277)** — 検証済みの hook 7件、ローカル Traceary MCP server 1件、共通の memory/session skill 3件をリポジトリ内パッケージに同梱し、決定的な構造検証と隔離した install smoke test を追加しました。
- **Grok doctor check (#1278)** — `traceary doctor --client grok` が CLI、plugin の有効状態とバージョン一致、project hook の trust、導入済み hook の厳密な契約、MCP/skill の内容、直近 event coverage を確認します。Grok inspect から得た hook target path や transcript 本文は表示しません。

### Documentation
- **導入・dogfood ガイド (#1279)** — Grok Build のインストール、更新、trust、トラブルシュート、対応範囲、最小化した dogfood 証拠を英語・日本語で文書化しました。

### Notes
- v0.23.0 に破壊的な SQLite migration はなく、新しい MCP tool もありません。Grok plugin は既存の Traceary MCP server を再利用します。`Stop` は turn 境界であり session end ではありません。Grok Build 0.2.99 は、文書化された `SessionEnd`、独立した失敗、policy gate 対象の subagent payload を検証時に実環境で発行しなかったため、このリリースでは対応を主張しません。今後の作業は #1299、#1300、#1301 で追跡します。

## [v0.22.0] - 2026-07-14

### Added
- **Antigravity plugin の機能同等化 (#1249)** — 配布する Antigravity plugin に hooks だけでなく Traceary MCP server と memory skills を同梱しました。doctor は MCP 登録と配布版・インストール版のバージョン一致を検証し、古い plugin が残る場合は再インストール手順を示します。
- **現行 Antigravity の capture coverage (#1250)** — Antigravity hooks が現行 payload の prompt と transcript を関連付け、turn 全体の coverage を記録するようになりました。不完全な turn は無効化しつつ、旧形式の transcript data は保持します。doctor は transcript 本文を露出せず、件数を制限した metadata から coverage を報告します。
- **Codex compact と subagent の境界 (#1251)** — Codex plugin が `PreCompact` / `PostCompact` の境界 marker を捕捉し、subagent の stop event を親 session と関連付けます。対応する境界 semantics を docs と regression test で固定しました。
- **Codex plugin hook の trust 診断 (#1252)** — doctor は現行 Codex plugin hook 一式が完全に信頼されている場合だけ healthy と報告します。trust 状態が不完全または確認不能な場合は安全側に倒し、完全な信頼を確認するまで手動 fallback hook を保持します。
- **activity-aware な session 自動 GC (#1253)** — hook ingestion が開始時刻ではなく最新 activity に基づく、rate limit 付き stale-session cleanup を実行します。process 間 activity lease は atomic に公開され、自動的に期限切れとなり、同時実行中の session を cleanup race から保護します。
- **hook write path の durable queue (#1269, #1270)** — host の timeout kill で中断された hook event を durable spool に保持し、turn ごとの memory extraction を durable な非同期 queue で実行します。同期 capture path から timeout と extraction latency の影響を外しつつ、待機中の処理を失いません。
- **Codex hook 重複登録の修復 (#1271)** — doctor が Codex hook の重複登録を検出し、無関係な hook 設定を維持したまま lossless かつ atomic に修復できるようになりました。

### Fixed
- **Claude SessionEnd cancellation の reconciliation (#1254)** — 解決済みの Claude hook cancellation marker を照合し、doctor が現在対応すべき SessionEnd failure だけを表示するようになりました。

### Changed
- **Gemini CLI の maintenance mode (#1255)** — Gemini extension は既存 install 向けに維持しますが、Google による Antigravity CLI への移行後は maintenance-only とし、新規 install には Antigravity plugin を案内するよう docs を更新しました。

### Notes
- 新しい MCP tool はありません。破壊的な data migration は追加しておらず、新しい queue と cleanup path が使う reliability state は追加のみで migration-safe です。

## [v0.21.4] - 2026-06-20

### Added
- **Antigravity doctor の導入経路の明確化 (#1236)** — `traceary doctor --client antigravity` は Antigravity hook の導入状態を、独立した経路として `antigravity-hooks-workspace`、`antigravity-hooks-user`、`antigravity-cli-plugin`、および集約サマリー `antigravity-hooks` で報告するようになりました。user-level または CLI plugin の経路が健全な場合、存在しない workspace `.agents/hooks.json` は `warn` ではなく `skip` になります。サポート対象のどの経路にも `traceary` グループがない場合だけ warning を出し、存在する経路の設定が Antigravity で読み込めないほど壊れている場合は failure として報告します。
- **Antigravity の記録レベル status (#1235)** — doctor に `antigravity-capture-levels` を追加しました。これは常に `pass` の status 専用 check で、`start_supported`、`tool_audit_supported`、`final_turn_supported`、`final_turn_unavailable` を区別して報告します。これにより `agy --print` の挙動が明確になります。print mode では session start と `run_command` audit は記録されますが、host がその mode で `Stop` / finalization hook を発行しないため、最終 transcript / turn 境界は記録できません。

### Documentation
- Antigravity integration、lifecycle、hook README、hook contract docs に短い `agy --print` capture matrix を追加し、Antigravity が `transcriptPath` 付き `Stop` を発行した場合にのみ transcript を記録することを明確化しました。

このリリースには SQLite schema migration はなく、新しい MCP tool もありません。

## [v0.21.3] - 2026-06-20

### Added
- **履歴上の hook content の restore 可能な dedupe (#1227)** — `traceary store dedupe content-events` は履歴上の hook 由来 `prompt`/`transcript` の duplicate 行を監査し、`--apply` を付けると hard delete せず、event を復元可能な archive へ隔離します。既定は何も変更しない dry-run です。`--restore <run-id>` は apply が archive した event を再作成し（all-or-nothing で、既存 event id の上書きを拒否）、`--client codex|all` で agent スコープを指定し、`--strict` は時間差に関係なく完全一致 duplicate group をすべて報告し、`--json` はすべての mode で利用できます。duplicate の identity は `content-event-reliability` 診断と一致します（`kind, client, agent, session_id, workspace, source_hook, trim 済み body`）。write-side guard は trimming なしの exact body を使うため異なります。既定ではほぼ同時（診断と同様に連続レコードをペアで cluster する 10s の近接 window）の group のみが対象で、group ごとに残す canonical 行は Go 側で parse した最も早い RFC3339Nano の `created_at`（同値は event id で tie-break）です。malformed timestamp の group はスキップして報告し、command audit は candidate として選ばれません（この表現が隠していた cascade の危険は #1862 を参照してください）。apply は transaction 安全かつ冪等で、隔離した行は `events` の外へ移動されるため通常の `list`、`sessions --snapshot`、`doctor`、`context`、MCP の read surface から消えます。additive な schema migration `000019` が `event_content_dedupe_archive` テーブルを追加し、既存の `events` 行を移動・削除・書き換えしません。通常の upgrade/migration は自動クリーンアップを行いません。`content-event-reliability` の doctor チェックは新しい dry-run コマンドを案内し、現在の write path が新規 duplicate をすでに抑止していることを明記します。設計メモと rollback 手順は `docs/storage/README.ja.md` を参照してください。

### Documentation
- **Antigravity headless `agy --print` の capture level (#1225)** — headless な `agy --print` 実行では session start (`PreInvocation`) と `run_command` audit (`PreToolUse` + `PostToolUse`) のみが記録されることを明文化しました。print mode は `Stop` を発行しないため、最終 transcript / turn 境界は host が `transcriptPath` 付き `Stop` を発行する interactive 実行でのみ記録されます。これは想定どおりの capture level であり install 失敗ではありません — dogfooding (Traceary 0.21.2、`agy` 1.0.10) で確認済みです。英語/日本語の Antigravity 統合ドキュメントと host-coverage マトリクスにこれを正確に記載し、read 側の例を `traceary list --agent antigravity` に変更しました（hook event は `client=hook`, `agent=antigravity` で記録されるため `--client antigravity` では 0 件になります）。`agy` の起動や実 transcript の読み取りを行わずに print mode の capture level を固定する回帰テストを追加しました。

## [v0.21.2] - 2026-06-20

### Added
- **stale な Gemini インポート由来の Antigravity CLI plugin の検出 (#1220)** — `traceary doctor --client antigravity` に `antigravity-cli-plugin` check を追加しました。`~/.gemini/antigravity-cli/plugins/traceary` 配下の Antigravity CLI plugin 設定ファイル（`plugin.json` / `hooks.json` / `hooks/hooks.json`）のみを読み取り、サポート対象の Antigravity hook runtime へ移行した後も残った legacy な Gemini 形式の plugin ファイルを remediation 手順付きで警告します。サポート対象のトップレベル `traceary` hook group では pass し、CLI plugin ディレクトリが存在しない場合は skip するため、`traceary hooks install --client antigravity` ユーザーが失敗扱いになりません。
- **docs** — 英語 / 日本語の Antigravity integration docs に、stale な Gemini インポート由来の CLI plugin の移行手順を記載しました。

このリリースには SQLite schema migration はなく、新しい MCP tool もありません。

## [v0.21.1] - 2026-06-20

### Added
- **Antigravity hook / plugin の正式サポート (#1213)** — Antigravity を diagnostics 専用から実際の Traceary hook client に昇格しました。`traceary hooks print/install --client antigravity` が Antigravity の hook-group 形式の `hooks.json`（workspace の `.agents/hooks.json` または user-level の `~/.gemini/config/hooks.json`）を生成・マージし、`traceary` 以外の hook group をすべて保持します。リポジトリには公式 Antigravity plugin スキーマに従う `plugin.json` と同じ `traceary` hook group を同梱した `integrations/antigravity-plugin/` を追加しました。
- **Antigravity イベントカバレッジ** — `PreToolUse` / `PostToolUse` を `stepIdx` で対応付けて `run_command` の audit を記録し、`PreInvocation` で `conversationId` をキーにした冪等なセッション開始 / リフレッシュを行い、`Stop` でセッションを閉じずに turn transcript と turn boundary を記録します。
- **Antigravity doctor check** — `traceary doctor --client antigravity` が `antigravity-capability`（CLI / app-bundle 検出。credential 読み取りや browser 自動操作は行わない）と `antigravity-config`（解決された `hooks.json` に `traceary` group が登録されているか、未登録時は `--upgrade` を提示）を報告します。
- **docs** — integration / hooks / lifecycle / release の docs で Antigravity をサポート対象 host として記述し、`PreToolUse` / `PostToolUse` の対応付け、`Stop` の transcript / turn boundary、公開 hook surface の制約を説明しました。

このリリースには SQLite schema migration はなく、新しい MCP tool もありません。

## [v0.21.0] - 2026-06-20

### Added
- **automation 向け doctor warning (#1175)** — `traceary doctor` に `--warnings-ok` を追加しました。CI / smoke check では warning-only report を exit code `0` として扱え、failure は引き続き `1`、warning 件数と各 check の severity は JSON report に残ります。
- **command audit payload の上限処理 (#1173)** — command audit の input/output payload を保存前に切り詰めるとき、head / tail の文脈を残し、CLI / MCP の write result に original byte metadata を出し、`audit.max_input_bytes` / `audit.max_output_bytes` の config 既定値で調整できるようにしました。
- **sessions snapshot の late-event 反映 (#1172)** — `traceary sessions --snapshot` / `--json` がセッション終了後に遅れて届いたイベントを正しく反映するようになりました。GC 後のアクティブセッション検索も確実に解決します。
- **hook の重複書き込み抑制 (#1167)** — hook pipeline がリトライ窓内の prompt / transcript 書き込みを重複除去し、hook 再発火による冗長な row を防ぎます。
- **memory 候補の hygiene (#1169)** — `traceary sessions --snapshot --json`（`reliability.memory.candidate_hygiene` フィールド）が hygiene カウントを報告し、抽出時に明らかな code / diff 断片をレビューキューから除外することでオペレーターが意味のある候補だけを確認できます。
- **Claude イベントカバレッジ診断 (#1174)** — `traceary doctor` が Claude のイベントカバレッジのギャップを検出し、hook のキャンセル漏れを専用の diagnostic として表示します。
- **Gemini カバレッジ警告 (#1171)** — `traceary doctor` が Gemini セッションデータで boundary-only または audit-only なカバレッジを検出した場合に警告を出し、計装の欠落を示します。
- **Gemini compact 計装 docs と doctor check (#1176)** — `traceary doctor` が Gemini の compact イベント計装を検証し、docs で実環境での compact カバレッジの確認方法を説明します。
- **Antigravity 機能検出 (#1195)** — `traceary doctor --client antigravity --json` が Antigravity のインストール状況を調査し、`not_installed`（アプリバンドルも CLI も見つからない）・`tool_unavailable`（アプリ/CLI は存在するが公開の headless/hook/package サーフェスが未確認）・`not_authenticated`（将来/予約済み：サポートされたサーフェスでインストールされているが認証または設定が未完了。認証情報を読み取るのではなくサポートされた CLI/contract チェックで検出）・`available`（将来）の 4 ステートのいずれかを報告します。ローカル開発環境では `/Applications/Antigravity.app`（バージョン 2.1.4）がインストールされており公開 CLI/hook contract は未確認のため、現在のステートは `tool_unavailable` です。Antigravity はデフォルトの doctor クライアントリスト（`["claude","codex","gemini"]`）に含まれません。`--client antigravity` を明示的に指定してください。

### Fixed
- **audit-reliability 診断の重複 (#1168)** — audit-reliability doctor check が同一候補グループに対して重複した diagnostic を出さなくなりました。
- **Claude hook diagnostic cleanup matching (#1174)** — cleanup matching を厳密化し、キャンセルされた Claude hook 呼び出しが無音でドロップされず正しくキャプチャされるようになりました。
- **SQLite のタイムスタンプ比較 (#1185)** — SQLite クエリのタイムスタンプ比較を正規化し、秒以下の精度フォーマットの差異による境界ミスマッチを解消しました。

### Changed
- **Codex Stop はターン境界 (#1170)** — `Codex Stop` をセッション終了ではなくターン境界イベントとして正しく説明するよう、docs と診断を修正しました。実際の Codex host の挙動に合わせた修正です。
- **Clean My Agent 互換性の設計ノート (#1177)** — Traceary と Clean My Agent プロトコルの互換性方針を示す設計ノートを追加しました。
- **Gemini CLI をレガシーに変更、Antigravity 移行状況ページを追加 (#1197)** — README・統合ガイド・Gemini extension docs で、Gemini CLI が Google AI エージェントホストのレガシー実装であり、Antigravity がアクティブな後継であることを明記しました。新設した [Antigravity 移行状況ページ](./docs/integrations/antigravity.ja.md) は v0.21.0 時点でのローカル調査結果（app パス・bundle ID・バージョン・URL スキーム・ユーザーデータディレクトリ）を記載し、公開 CLI / hook contract が未確認であることを示しています。Antigravity の capability detection は #1195 で実装済みです。#1196 の判断として、v0.21.0 では Antigravity の hook・package・生成メタデータ・リリースアセットを意図的に同梱しません。#1195 でサポート対象の公開 CLI / hook contract が存在しないことが確認されたためで、`doctor` は偽の package を同梱する代わりに Antigravity を `tool_unavailable` として報告します。Gemini CLI extension package は既存インストール向けに引き続き提供されます。

### Notes
- v0.21.0 には SQLite schema migration と新しい MCP tools の追加はありません。hook 診断・memory hygiene・audit 正確性・session snapshot 精度に focused した dogfood reliability リリースです。
- リリース前に実環境 Traceary workspace での dogfood 検証を実施しました (#1178)。

## [v0.20.1] - 2026-05-31

### Added
- **doctor の hook 整合性 warning (#1152)** — `traceary doctor` が host config 内の Traceary 管理 hook 重複登録を検出し、dry-run-first の remediation guidance を表示します。integration verifier も packaged hook asset に duplicate managed entry が混入した場合に失敗します。
- **audit reliability の dogfood signal (#1153)** — `traceary doctor` に bounded な `audit-reliability` check を追加しました。duplicate command-audit candidate group と workspace-drift candidate を count と sample event ID だけで報告し、command input/output body は出しません。

### Changed
- **MCP search semantics の明確化 (#1155)** — MCP search tool schema と docs で、`query` は literal な full-text search string であり、`OR` のような boolean 風の文字列は any-match operator ではないことを明記しました。

### Fixed
- **command audit の workspace attribution と duplicate row (#1149)** — Codex command audit は stale な hook session state より explicit workspace / cwd evidence を優先します。SQLite ingestion は hook retry window 内のほぼ同一の command-audit row を抑制します。
- **pipe された JSON / snapshot の broken-pipe exit (#1154)** — CLI の JSON / snapshot command は、downstream pipe が閉じた場合を通常の Unix pipeline condition として扱い、broken-pipe error を noisy に表示しないようにしました。
- **Traceary self-inspection audit noise (#1150)** — hook audit ingestion は Traceary の read-only self-inspection command、Traceary MCP read tool、明示的な `TRACEARY_NO_AUDIT` opt-out を skip します。一方で通常の generic tool audit は保持します。

### Notes
- v0.20.1 には SQLite schema migration と新しい MCP tool の追加はありません。audit correctness、hook diagnostics、dogfood signal quality に focused した patch release です。

## [v0.20.0] - 2026-05-29

### Added
- **ツール失敗の first-class 捕捉 (#1116, #1117)** — `list --failures` が再び機能します。どの host も post-tool hook payload に数値 exit code を出さないため、Traceary は構造的な `failed` フラグで失敗を記録するようにしました。Claude の `PostToolUseFailure`（トップレベル `error`）と Gemini の spawn レベル `tool_response.error` を failed としてマークし、Codex は構造化された失敗信号を出さないためフラグなし監査として記録します。hook contract docs も host の実態に合わせて修正しました。
- **cockpit のメモリ inbox backlog (#1115)** — cockpit の Memory タブが inbox の滞留状況（accepted / candidate / new-since-last-review のカウント）を、cheap な `CountByStatus` クエリで表示します（高コストな reliability scan も `List` も使いません）。memory cues は Memory タブに留め、session-focused な Top/Sessions は session 専用のままです。
- **memory inbox cleanup の composition summary (#1114)** — `memory inbox cleanup` がマッチした候補の `total / by_source / by_type` 集計を表示し、`--apply` の前に batch の内訳を確認できます。reject/preview 専用で、bulk accept は evidence-first review の方針を尊重するため意図的に除外しています。

### Changed
- **reliability scan 飽和時の真値 candidate/accepted カウント (#1111)** — reliability surface が bounded scan limit で頭打ちにせず、`CountByStatus` から正確な accepted/candidate 総数を報告します。
- **抽出 noise gate の強化 (#1113)** — auto-extraction がレビューの修正指示断片（`修正案:` / `Fix:` / `**Fix**:`）を inbox から隠します。恒久的な制約を含む行は隠さないよう durable-signal ガードを付けています。
- **repository tooling の Go 移行 (#1118, #1119, #1120, #1121, #1122)** — maintainer 専用の repository helper を Python から単一の `go run ./cmd/repo-tooling ...` entrypoint に移行しました。`integrations verify` / `docs verify-i18n` / `release verify-changelog` / `docs verify-landing` / `release bump-version` が4本の `scripts/verify_*.py` と `scripts/bump_version.py` を置き換え、文書化された repo-tooling 移行順を完了しました。CI・Makefile・release workflow・CONTRIBUTING を Go コマンドに配線済み。残る Python スクリプト（例: `verify_release_manifests.py`）は移行計画外です。
- **command group の厳格化 (#1142)** — command group（`memory` / `store` / `session` とそのサブ namespace）が、未知の subcommand に対して help を出して exit 0 する代わりに、usage エラー + 非ゼロ exit で失敗するようになりました。group を素の引数なしで実行した場合（例: `traceary memory`）は従来どおり help を表示します。typo した subcommand が exit 0 していたことに依存する script は今後 loud に失敗します。
- **MCP / handoff contract の正直な記述 (#1106, #1107)** — cross-machine handoff doc を実際に出荷している five-table bundle に合わせ、MCP の 8-tool surface を現行の frozen contract として記述しました。

### Removed
- **CLI 整理 (#1108, #1109, #1110)** — 参照のない `session-top` alias を削除し、v0.14 / v0.15 の migration-error コマンド stub を撤去、空の integration command subtree を deprecate（非表示化）しました。

### Notes
- スキーマ: additive migration `000017` が `command_audits.failed`（`NOT NULL DEFAULT 0`）を追加します。既存行は `0` になります。MCP tool の変更はありません。`command_executed` の JSON 出力に additive で `omitempty` な `failed` フィールドが加わり、bundle export/import でも round-trip します。
- テスト: CLI test package は `TestMain` で `TRACEARY_LANG=en` を固定し、golden snapshot を locale-hermetic に保ちます (#1105)。

## [v0.19.0] - 2026-05-26

### Added
- **Tail-first cockpit shell (#1053, #1054)** — `traceary tui` は Home triage board ではなく Live/Tail stream から開くようになりました。Claude/Codex に近い tab navigation、row movement、Enter/Esc の drill-in/back、recent Traceary event の live auto-follow semantics を備えます。
- **専用 Sessions tab と editable Settings (#1055, #1056, #1083)** — cockpit は Tail と Sessions を別 tab として扱い、Settings では TUI を離れずに language / read / redaction 設定を arrow-key form controls で安全に更新できます。
- **Evidence-first Memory review hardening (#1057, #1066)** — Memory review は supporting refs が追加されるまで evidence のない accept / edit-distill をブロックします。`traceary memory inbox attach <id> --evidence kind:value [--artifact kind:value]` を追加し、対話的な review TUI でも `r` で attach action を保留してから accept / edit-distill できるようになりました。
- **日本語 TUI copy refresh (#1058)** — literal command name は英語で copy しやすいまま維持しつつ、日本語 cockpit / Memory review copy を更新しました。
- **Host-native memory activation file のバージョン管理 (#1050)** — Traceary 管理の Claude/Gemini memory import stub と生成済み project memory projection を repository に含め、dogfood activation state を将来の agent と共有できるようにしました。
- **Primary Sessions dashboard command (#1083)** — operator 向け dashboard command として `traceary sessions` を追加しました。恒久的な互換 alias の `traceary top` と同じ filter、live TUI、`--snapshot`、`--json` を備えます。
- **Evidence-rich Memory inbox inspection (#1091)** — `traceary memory inbox show <memory-id>` を追加し、`memory inbox list` に `CONFIDENCE` / `REVIEW` column を追加しました。operator は候補を判断する前に source context、evidence refs、artifact refs、guidance、accept-readiness を確認できます。

### Changed
- **Subcommand なしの `traceary` が対話 terminal で Tail-first TUI を開くように変更 (#1060)** — stdin/stdout が TTY のとき、subcommand なしの `traceary` は `traceary tui` と同じ Tail-first cockpit を開きます。非対話 caller では deterministic な help / fallback output を維持するため、script からは `traceary list`、`traceary sessions --snapshot [--json]`、`traceary doctor --json` などの明示的な script-friendly command を優先してください。`traceary top --snapshot [--json]` は恒久的な互換 alias として引き続き使えます。
- **Cockpit review invariants を regression coverage 化 (#1059)** — cockpit に関する過去の Codex review findings を regression として固定しました。weak-memory accept confirmation、80x24 dogfood smoke、日本語 narrow snapshot、Settings write safety を含みます。
- **Latest-session schema test alignment (#1068)** — latest-session test が runtime database と同じ production migration-backed schema path を使うようになりました。
- **Cockpit のメモリ確認 glossary を整理 (#1070)** — TUI、CLI help、`top --snapshot` の empty state、関連する memory review error message では候補キューを英語で “memory review queue”、日本語で `メモリ候補の確認キュー` と一貫して呼ぶようにしました。一方で、`traceary memory inbox ...` の literal command path、`candidate(inbox)` metric、既存の `top --snapshot` section header は script で copy しやすいよう維持しています。
- **Sessions text snapshot に operator 向け name を追加 (#1083)** — `traceary sessions --snapshot` と互換 `traceary top --snapshot` の text row は、raw な `workspace=` / `agent=` metadata の前に `name="..."` を含むようになりました。JSON snapshot schema は変更していません。text を読む script は位置ではなく `key=value` field として parse してください。
- **Cockpit の Tail / Sessions surface を単純化 (#1082, #1083, #1092)** — Tail は terminal height に合わせて広がる read-only stream になり、scroll / follow control は残しつつ detail drill-down をなくしました。旧 Top surface は session-only な Sessions tab に昇格し、cockpit navigation は `Tail | Sessions | Memory | Settings` になりました。メモリ候補、stale memory cleanup、reliability scan は Memory タブまたは standalone の `traceary sessions` / 互換 `traceary top` surface に置きます。
- **Cockpit Settings navigation を global tab behavior に統一 (#1081)** — Settings 上の left/right と tab/shift-tab は、highlight 中の setting を変更せず cockpit tab 間を移動します。設定値の変更は Enter または直接 value shortcut で staging します。

### Fixed
- **CLI session-end attribution inheritance (#1078)** — 既存 session を終了するとき、`traceary session end` は省略された client / agent / workspace を default の `cli` / `manual` attribution で上書きせず、対応する session start から継承した attribution を end event に保持するようになりました。
- **Cockpit Tail rendering parity (#1089)** — cockpit Tail row は compact `traceary tail` と同じ color semantics を使い、ANSI wrapping 前に row width を hard cap します。truncated / wrapped line が TUI viewport を崩す問題を防ぎます。
- **Sessions dashboard scalability (#1090)** — Sessions surface は session が多い場合でも使えるよう、dashboard row を active / recent priority で並べます。snapshot 出力は変えず、identity-first row を読みやすく保ち、cockpit view 向けに subtree priority を cache します。
- **Cockpit Tail truncation marker cleanup (#1097)** — cockpit Tail row は大きすぎる payload を引き続き compact 化してから表示しますが、live stream の横幅を消費していた literal な `[truncated]` suffix は表示しなくなりました。
- **Sessions inline detail context (#1098)** — Sessions detail を開いても、Sessions 概要・選択中 row の context・dashboard が同じ tab 内に残るようになりました。長い detail でも大きめの terminal で高さを取りすぎないよう budget します。

### Notes
- v0.19.0 には SQLite schema migration と新しい MCP tools の追加はありません。
- `Formula/traceary.rb` は tagged release workflow が生成するため、release-preparation PR では編集しません。

## [v0.18.0] - 2026-05-24

### Added
- **reference に基づく cockpit UX baseline (#1035)** — v0.17 cockpit を成熟した terminal UI pattern と比較して監査し、v0.18 の情報設計、global navigation、状態 feedback、release acceptance rule を定義する bilingual design doc を追加しました。
- **永続的な cockpit navigation shell (#1040)** — `traceary tui` に Home / Live / Doctor / Memory / Sessions / Settings の番号付き global section を追加し、常時見える section chrome、tab / shift-tab navigation、cockpit 内の `Esc` back、`q` / Ctrl-C quit を整理しました。
- **discoverable な contextual actions (#1041)** — `?` help overlay が現在の cockpit screen に応じた action menu を表示するようになりました。使えない shortcut は隠し、Live detail、Doctor remediation、Memory review、Sessions、Settings の有効な next action だけを案内します。
- **actionable な Home triage board (#1043)** — cockpit Home は raw count dump ではなく、problems、新着 activity、memory inbox、active sessions、recent failures、health を優先度付き card と next-action target で表示します。
- **cockpit dogfood snapshots と release checklist (#1044)** — golden snapshot、keyboard path test、terminal-size smoke、bilingual manual dogfood checklist を追加し、cockpit regression を release 前に検出できるようにしました。
- **日本語 cockpit UI (#1045)** — command 名は copy しやすい英語のまま残しつつ、cockpit navigation、Home card、footer/help、Doctor/Live/Sessions、Memory review decision guidance を日本語化しました。
- **cockpit Settings section (#1046)** — `6 Settings` cockpit section を追加し、config path/status、environment override diagnostics、read-only preset/rule summary、`ui.language` / `read.color` / `read.fields` / 検証済み `redact.extra_patterns` の staged safe update を扱えるようにしました。

### Changed
- **Memory review decision を evidence-first に変更 (#1042)** — cockpit Memory review は candidate memory を accept する前に source、confidence、quality signals、evidence/artifact count、candidate age、duplicate/supersede hint、accept-as-is checklist を表示します。low-confidence と `extracted-hidden` candidate は追加の accept confirmation が必要です。
- **CLI language precedence を config 可能に変更 (#1046)** — operator-facing CLI/TUI language は `TRACEARY_LANG` > config `ui.language` > built-in English の順で決まります。環境変数 override が無い場合、Settings 保存後に現在の cockpit language も更新します。

### Notes
- v0.18.0 には SQLite schema migration と新しい MCP tool はありません。
- `traceary top`、`traceary tail`、`traceary doctor`、`traceary session handoff`、`traceary memory inbox review` などの script-friendly command は引き続き利用できます。cockpit はそれらの surface の上に載る discoverable な operator console です。
- Settings write は conservative です。invalid / unreadable な config JSON は上書きせず、regex 追加は staging 前に検証し、write は atomic replacement で行います。

## [v0.17.1] - 2026-05-23

### Fixed
- **release-bot Homebrew autolabel の hardening (#1021)** — PR 側の `autolabel` job は、release workflow が生成する Homebrew formula branch (`maintenance/homebrew-v*`) では skip するようになりました。これらの PR は release note 分類の入力ではないため、その理由を workflow comment に明記しています。通常の human / Dependabot / feature branch 向け autolabel は `issues: write` permission を明示して継続し、CI で release-drafter workflow guard も検証します。

### Notes
- v0.17.1 は release automation のみを対象にした patch release です。CLI 挙動変更、SQLite schema migration、新規 MCP tool はありません。

## [v0.17.0] - 2026-05-23

### Added
- **operator cockpit entrypoint (#990)** — `traceary tui` で TTY 専用の operator cockpit を明示的に開けるようになりました。operator が `top` / `tail` / `doctor` / `session handoff` / `memory inbox review` を個別に覚えなくても、1 つの入口から確認を始められます。非対話 caller は従来どおり deterministic な script 向け command を使い、TTY なしで cockpit を起動した場合は fallback guidance を受け取ります。
- **cockpit home status model (#991)** — cockpit home は active session、直近の失敗、recent command、candidate memory、accepted memory 数、stale session signal、large payload 数、doctor status をまとめて表示し、operator が 1 つの triage surface から始められるようになりました。
- **cockpit 内 live tail (#992)** — cockpit から live event-tail pane へ切り替えられるようになりました。follow / refresh と event detail drill-down を持ち、既存の event formatting / query path を再利用します。script や専用 terminal session 向けの `traceary tail` はそのまま残ります。
- **memory inbox notification と review flow (#993, #994)** — cockpit が candidate memory 数、remember-intent priority、新着 candidate warning を表示し、cockpit から直接 memory review を起動できるようになりました。operator は cockpit を離れずに accept / reject / skip / edit-distill / evidence 確認を行えます。
- **doctor warnings pane (#995)** — `traceary tui` から doctor details を開けるようになりました。既存 doctor report の failure / warning を grouped view として表示し、hook / MCP / configuration の問題を live work と並べて確認できます。
- **永続 cockpit last-seen state (#996)** — cockpit は user state directory に local last-seen timestamp を保存します。event boundary ID を追跡して新着 event 数の重複・取りこぼしを避け、local notification state を消したい operator 向けに `traceary tui --reset-state` を追加しました。

### Changed
- **明示 cockpit entrypoint を安定 path としてドキュメント化 (#997)** — README、CLI reference、interactive docs で、v0.17.0 の operator entrypoint は `traceary tui` であり、bare `traceary` は変更せず cockpit を自動起動しない help / usage 表示を維持する、と説明しました。

### Notes
- v0.17.0 には SQLite schema migration も新しい MCP tool もありません。
- cockpit state file は local operator state であり、project data として共有されません。削除しても cockpit notification checkpoint がリセットされるだけです。
- 既存の `traceary top`、`traceary tail`、`traceary doctor`、`traceary session handoff`、`traceary memory inbox review` は直接利用・automation 向けに引き続き使えます。

## [v0.16.0] - 2026-05-23

### Added
- **host context 取得前の stale active session 保護 (#982)** — host 向け context 経路で stale threshold を超えた active session を識別し、放置された session が現在の working context を黙って隠さないよう cleanup guidance を表示するようにしました。
- **memory inbox backlog control (#986)** — `traceary memory inbox list` に age / quality filter を追加し、`traceary memory inbox cleanup` で accepted memory には触れずに古い candidate や低品質 candidate を dry-run-first で reject できるようにしました。
- **remember-intent promotion の可視性 (#987)** — memory inbox と top snapshot に remember-intent candidate count と source filter を追加し、明示的な「remember this」由来の candidate を review / promote しやすくしました。
- **`traceary top --snapshot` の dogfood reliability metrics (#988)** — text snapshot / JSON snapshot に additive な reliability section を追加し、stale active session、accepted/candidate memory count、candidate age、recent command/failure pane の large payload count を確認できるようにしました。

### Changed
- **session / event / memory の workspace resolution を共通化 (#983)** — workspace-scoped handoff と context loading が exact-match-first の parent/child fallback を共有し、child workspace の request が event evidence 経由で parent-scoped session に一致した場合は user-visible hint を出すようにしました。
- **大きな command payload を context surface で上限付きに (#984)** — top snapshot、handoff context、MCP session context の recent command / failure payload に共通 truncation policy と metadata を適用し、巨大な command output が host-agent context window を圧迫しないようにしました。
- **accepted memory を durable-memory context の既定に (#985)** — host context は既定で accepted memory を優先し、candidate memory は別枠で報告します。未レビューの extraction 結果が trusted long-term context として扱われるリスクを下げました。

### Notes
- v0.16.0 には SQLite schema migration と新規 MCP tool はありません。
- `traceary top --snapshot --json` の `reliability` key は additive です。既存 consumer は引き続き `sessions` / `failures` / `recent_commands` / `candidates` / `stale_memories` を読めます。
- candidate memory は review-first のままです。対話的な整理には `traceary memory inbox review`、一括 reject の前には `traceary memory inbox cleanup --dry-run` を使ってください。

## [v0.15.0] - 2026-05-10

### Added
- **`traceary top --snapshot --json` に stale memory data を追加 (#959)** — top data loader が sessions / recent failures / recent commands / candidate memories に加えて stale durable memories も取得するようになりました。JSON snapshot envelope には additive な `stale_memories` (`{ count, items }`) キーが追加され、row は durable-memory summary field に `reason` を加えた shape です。
- **`traceary top` に stale memory ペインを追加 (#960)** — live dashboard と text snapshot に 5 つ目のペイン / セクションとして stale durable memories を表示します。memory hygiene の作業候補を日常 read surface で見られるようにし、新しい command は追加していません。
- **`traceary top` のペイン内 `/` search (#961)** — フォーカス中 dashboard ペインで `/` による incremental filter が使えるようになりました。Enter で filter を保持し、`/` で既存 filter を再編集、Esc で active filter をクリアします。
- **`traceary top` の Enter-to-detail drill-down (#962)** — highlight 中の session / event / candidate memory / stale memory row から scroll 可能な detail modal を開けるようになりました。session detail は lineage と recent events を表示し、event / memory detail は既存の CLI detail renderer を再利用します。

### Changed
- **release-drafter Dependabot 取り込み (#953)** — release prep 前に `release-drafter/release-drafter` と autolabeler action の pin baseline を 7.2.1 から 7.3.0 へ更新しました。
- **Go dependency Dependabot 取り込み (#954)** — TUI-heavy な作業に入る前に、`github.com/charmbracelet/bubbles` 1.0.0、`github.com/anthropics/anthropic-sdk-go` 1.41.0、`golang.org/x/*` 更新を含む Go dependency group を取り込みました。
- **削除済み alias docs verifier を v0.15 対応に更新 (#958)** — `scripts/verify_docs_no_removed_aliases.py` が、歴史的な移行 allow-list の外で v0.15 で削除された flat memory verb や `integration codex uninstall` を推奨する docs を検出するようになりました。
- **`memory inbox review` の id 単位 failure を command failure として返すよう変更 (#963)** — queued decision は引き続き最後まで適用し、stdout の `FAILED` 行も従来通り出力します。一方で partial review は非ゼロ error を返すため、shell automation が成功扱いしません。
- **README / CLI reference / stability policy / changelog を v0.15 に同期 (#964)** — top search / detail / stale-memory ペイン、`stale_memories` JSON envelope key、v0.15 alias removal、Dependabot 取り込み結果を docs に反映しました。

### Removed
- **hidden flat memory alias を削除 (#956)** — v0.14 で hidden deprecated alias として残していた `memory accept`、`memory reject`、`memory remember`、`memory propose`、`memory distill`、`memory extract`、`memory import codex`、`memory import instructions`、`memory export`、`memory activate`、`memory hygiene scan`、`memory hygiene apply`、`memory graph add`、`memory graph list`、`memory supersede`、`memory expire`、`memory set-validity` を削除しました。canonical な `memory inbox` / `memory store` / `memory admin` path を使ってください。
- **cleanup 専用 `traceary integration codex uninstall` を削除 (#957)** — v0.14 の移行期間を終えたため hidden cleanup command を削除しました。Codex plugin の install / uninstall は Codex CLI 公式の `/plugins` flow を使い、legacy install の手動 cleanup 手順は Codex plugin ガイドに残しています。

### Notes
- v0.15.0 には SQLite schema migration と新規 MCP tool はありません。
- `traceary top --snapshot --json` の `stale_memories` キーは additive です。v0.14 envelope の `sessions` / `failures` / `recent_commands` / `candidates` を読む既存 consumer はそのまま動作します。
- flat memory verb と Codex uninstall cleanup path の v0.14 deprecation window は完了しました。新しい script では canonical grouped path のみを使ってください。

## [v0.14.0] - 2026-05-07

### Added
- **共通 Bubble Tea TUI 基盤を `presentation/cli/tui` に追加 (#924)** — Bubble Tea / Bubbles / Lip Gloss を内製しすぎないよう、対話 CLI 向けの小さな共通パッケージを追加しました。Lip Gloss の共通スタイル、共有 keymap (移動 / paging / 選択 / refresh / help / quit、Ctrl-C と Esc も quit に bind)、TTY ガード、`Run` エントリ (TTY でなければ起動を拒否し、terminal restoration と signal handling は Bubble Tea に委譲) を提供します。今後の `memory inbox review` UI と再設計版 `top` dashboard はこの基盤の上に乗ります。本リリースではユーザーから見える挙動の変更はありません (`traceary top` は従来の renderer のままです)。
- **対話的 `traceary memory inbox review` を追加 (#925)** — candidate durable memory の inbox を巡回する TTY 専用の walk-through を共通 TUI 基盤 (#924) の上に追加しました。フィルタ群 (`--workspace` / `--agent` / `--session-family` / `--type` / `--source` / `--include-hidden` / `--limit`) は `memory inbox list` と揃えてあるため、スナップショット表示と対話的レビューをフラグ調整なしで往復できます。Accept / reject は既存の `MemoryUsecase.Accept` / `Reject` ユースケースをそのまま呼び出すため、dedupe や status 遷移の意味づけは従来どおりです。edit / distill は operator 自身に新しい fact を入力させ、`memory store distill --replace=supersede` 経由で記録するため、candidate の LLM 出力をそのまま採用することはありません。非 TTY で起動した場合はエラー終了し、exit code は `2`、fallback guidance として `memory inbox list` と `memory inbox accept|reject` を案内します (バッチ / scripted caller 向け)。

### Changed
- **`traceary top --snapshot` を再設計済み dashboard に合わせて拡張 (#929)** — `traceary top --snapshot` および `traceary top --snapshot --json` の非対話 snapshot 出力を、#928 で導入した 4 ペイン dashboard と同じデータに合わせて拡張しました。これによりパイプ / CI / スクリプト経由の利用者も live view と同じ情報を取得できます。テキスト出力には `ACTIVE SESSIONS` / `RECENT FAILURES` / `RECENT COMMANDS` / `CANDIDATE MEMORIES (count=N)` のセクションヘッダーが追加されました (active session tree のフォーマットは変更なし)。JSON 出力は `sessions` / `failures` / `recent_commands` / `candidates` (`{ count, items }`) を持つ envelope オブジェクトでラップする形に変更しました。session node のフィールド shape は従来通りですが、トップレベルが「session node の配列」から envelope オブジェクトに変わったため、配列をそのまま読み取っていたスクリプトは envelope の `sessions` を読むよう更新が必要です。空のペインも `[]` / `count=0` でシリアライズされるため、消費側はキーが常に存在することに依存できます。各ペインの行上限は dashboard と揃えており (failures 50 / recent commands 50 / candidates 25)、session ペインは引き続き `--limit` を使用します。
- **`traceary top` を共通 TUI 上の multi-pane dashboard に移行 (#928)** — live `traceary top` を共通 `presentation/cli/tui` 基盤 (#924) 上の Bubble Tea model に置き換え、active sessions / 直近の failures / 直近の command_executed / durable memory inbox candidates の 4 ペイン構成にしました。tab / shift+tab でフォーカスペインを切り替え、↑/↓ (および pgup/pgdn / g / G) で各ペインを独立にスクロール、`r` で snapshot 再取得、`?` でヘルプ overlay を切り替え、`q` / Ctrl-C / Esc は共通の安全網を経由して安全に終了します。ペインは `topDataLoader` (#927) を共有しているため、フィルタと lineage 処理は `--snapshot` / `--snapshot --json` と完全に同じ経路です。スナップショット出力とコマンド名は変更していません。非 TTY 呼び出しは従来どおり snapshot text writer にフォールバックします。狭い端末ではペインあたり 1 行の viewport まで縮小し、小さなウィンドウでも操作不能にならないようにしてあります。
- **`traceary top` のデータ取得をテスト可能な loader に切り出し (#927)** — `RootCLI` に直書きしていた active session tree の取得と lineage 展開を、`presentation/cli/top_data.go` の `topDataLoader` という小さな seam にまとめ、`loadSnapshot` 経由で sessions / failures / recent commands / candidate memories をまとめて取得できるようにしました。cobra command は従来どおり text / JSON snapshot を出力し、session 取得だけを loader 経由に切り替えています。failures / recent commands / candidates 用の経路は同じ loader にすでに繋がっていますが、multi-pane dashboard を追加する #928 までは利用しません。loader の各メソッドは決定論的な fixture を使った内部テストでカバーされており、dashboard が育っても境界の挙動を観測できる状態にしてあります。
- **`traceary-memory-review` skill が対話 CLI を「人間が手動でレビューする際の優先 fallback」として案内するように更新 (#926)** — Claude Code / Gemini CLI / Codex に同梱している `traceary-memory-review` skill を更新し、operator 自身が端末で durable memory inbox を捌きたい場合の preferred human fallback として `traceary memory inbox review` (#925 で追加) を明示しました。あわせて、対話的レビュー (`memory inbox review`) と script / batch 用途の `memory inbox list` + `memory inbox accept|reject` を別々の fallback として案内し、混同しないように記述を分離しました。no-auto-accept guardrail も MCP `manage_memory(action="accept")` だけでなく CLI batch 系コマンドにも適用されるよう明文化し、operator から個別 id 単位の明示指示が無い限り candidate を accept しないというルールを再徹底しています。skill version は `1.1.0` に bump しました (trigger phrases は変更なし)。
- **`memory inbox accept` / `reject` で positional id と `--id-only` をサポート (#923)** — `traceary memory inbox accept <id>` と `traceary memory inbox reject <id>` が単一 id の典型ケースで動作するようになり、canonical な inbox パスが対話的に打ち込む形と一致します。canonical な 2 コマンドには `--id-only` (`--json` と排他) も追加し、旧 flat `memory accept <id> --id-only` / `memory reject <id> --id-only` の strict superset となるようにしました。1 件成功時は memory id だけが stdout に出力され、バッチでは成功 1 件ごとに 1 行で id を出力します。id 単位の失敗は stderr に書き出し、終了コードは非 0 です。既存の `--ids id1,id2,...` 形式はバッチスクリプトと MCP 呼び出し向けにそのまま利用でき、`--id-only` を指定しない場合の dedupe / failure の意味づけも変更ありません。hidden deprecated alias の `memory accept` / `memory reject` の stderr deprecation notice も positional canonical 形を案内するように更新しました。
- **memory CLI を `inbox` / `store` / `admin` 名前空間に再編成 (#922)** — `traceary memory --help` で日常 read 用途 (`memory search` / `memory show` / `memory list`) と並んで grouped surface (`memory inbox` / `memory store` / `memory admin`) を案内するようになりました。flat な実装 verb (`memory remember` / `memory propose` / `memory distill` / `memory extract` / `memory accept` / `memory reject` / `memory supersede` / `memory expire` / `memory set-validity` / `memory import` / `memory export` / `memory activate` / `memory hygiene` / `memory graph`) は hidden な deprecated alias として動作を維持し、実行時に canonical な置き換えと v0.15 削除予定を含む 1 行の deprecation notice を stderr に出力します。JSON / stdout 出力は変更していないため、scripted caller や AI integration はそのまま動きます。

### Docs
- **v0.14 memory コマンド面の整理計画 (#921)** — `docs/operations/memory-command-surface.md` と日本語版を追加し、現在の `traceary memory ...` のすべてのパスを棚卸して v0.14 の目標ツリー (`memory inbox` / `memory store` / `memory admin`) にマッピングしました。`memory search` / `memory show` / `memory list` は日常 read 用途として top-level に据え置きます。v0.14 で hidden な deprecated alias として残し、v0.15 で削除する旧パスを明示しています。
- **CLI 安定性と非推奨ポリシー (#931)** — `docs/cli-stability.md` と `docs/cli-stability.ja.md` を追加し、v0.14 のコマンドサーフェスを public / admin / plumbing の 3 ティアに分類しました。stderr 1 行の deprecation 通知フォーマット（stdout / `--json` / NDJSON はバイト一致を維持）、1 マイナーの互換ウィンドウ、v0 と v1 の削除ポリシーを明文化しています。README とドキュメント索引から CLI リファレンスと並んで本ポリシーをリンクするように更新しました。
- **v0.14 に向けた README / CLI リファレンス / operator docs の同期 (#932)** — README pair に v0.14 の memory namespace (`memory inbox` / `memory store` / `memory admin`) と対話的な `memory inbox review` を日常 read コマンドと並べて記載しました。`docs/cli/README.md` と `docs/cli/README.ja.md` の durable memory セクションを v0.14 namespace 構造に再編し、TTY 専用 `memory inbox review` のキー操作と非 TTY 時の exit code `2` fallback を明記、`traceary top` の multi-pane dashboard リファレンスを拡充、削除された top-level alias (`init` / `backup` / `gc` / `handoff` / `compact-summary`) と hidden な Codex `integration codex uninstall` cleanup の移行バナーを書き直しました。storage / backup / operations / memory / interactive ガイドは canonical な `traceary store ...` と `traceary session handoff` のパスを使うよう統一し、削除された alias を推奨しないようにしました。新規 `scripts/verify_docs_no_removed_aliases.py`（CI に組み込み）により、移行表の外で削除済み v0.14 alias を新たに推奨してしまう docs を検知します。

### Removed
- **deprecated な top-level command alias を削除 (#918)** — `traceary init` / `traceary backup` / `traceary gc` / `traceary handoff` / `traceary compact-summary` は実行可能 command として登録されなくなり、`traceary --help` からも消えました。旧名を実行すると、canonical な置き換え (`traceary store init` / `traceary store backup ...` / `traceary store gc` / `traceary session handoff` / `traceary session handoff --compact-only`) を案内する usage error で終了します。これらの alias は v0.9 から deprecation 通知を出していました (#696)。v0.14.0 で予定どおり削除します。
- **非推奨だった `traceary-memory-capture` skill stub を削除 (#919)** — Claude Code plugin / Gemini CLI extension / Codex plugin の各パッケージから placeholder の `traceary-memory-capture` skill を削除しました。inbox の整理と session recap には `traceary-memory-review`、明示的な durable memory の書き込みには `traceary-memory-remember` を使ってください。
- **`traceary integration codex install` を削除 (#920)** — 旧 install path は実行可能 command としては機能しなくなりました。実行すると v0.14.0 での削除を明示し、Codex 公式の `/plugins` flow を案内する usage error を返して終了します。`traceary integration codex uninstall` は、削除済みの install path から移行するユーザー向けに hidden な cleanup 専用 command として残してあります (`traceary integration codex --help` には表示されません)。v0.15 で削除予定です。

## [v0.13.1] - 2026-05-04

### Changed
- **compact read 行が interactive terminal 幅を使うように (#908, #912, #914)** — `traceary list` / `traceary search` / `traceary tail` の compact text output は、interactive terminal に出力する場合に従来の固定 100 column cap ではなく検出した TTY 幅を使います。pipe / redirect / non-TTY 出力は従来どおり 100 column fallback を維持するため、scripted output は安定したままです。`--wide` と `--json` は compact formatter contract の外にあります。dogfood では 3 コマンドすべてについて TTY / pipe の両経路を確認し、formatter budget の regression test も追加しました。
- **v0.13.1 向け dependency maintenance (#879, #910)** — `github.com/mattn/go-runewidth` を 0.0.23、`github.com/modelcontextprotocol/go-sdk` を 1.6.0、`github.com/pelletier/go-toml/v2` を 2.3.1、`modernc.org/sqlite` を 1.50.0 に更新しました。上流の挙動変更がある MCP SDK の `SetError` と Streamable HTTP cross-origin path は Traceary では使っていないことを確認し、新しい SQLite driver でも SQLite-backed store tests は通過しています。
- **release-drafter action pin の更新 (#878, #911)** — `release-drafter/release-drafter` と autolabeler action の pin を上流 `v7.2.1` commit に更新しました。supply-chain hygiene のため full-SHA pinning は維持しています。

### Notes
- v0.13.1 は patch release です。schema migration、新規 CLI flag、host activation の挙動変更はありません。

## [v0.13.0] - 2026-05-03

### Added
- **Claude Code host-native activation (#892, #893)** — `traceary memory activate --target claude` が、`CLAUDE.md` 内の managed import stub と `.traceary/memories/claude.md` 内の accepted memory からなる二ファイル activation pair を plan / diff / status 表示し、明示 `--apply` で適用できるようになりました。`traceary doctor --client claude` も同じ status と dry-run/apply remediation を表示し、構造 smoke test は初回 apply、冪等な再 apply、最終 `in_sync`、doctor pass を検証します。
- **Gemini CLI host-native activation (#894, #895)** — `traceary memory activate --target gemini` が、`GEMINI.md` と `.traceary/memories/gemini.md` に対して Claude と同じ read-only status / dry-run / diff / 明示 apply workflow を提供します。apply は user-authored な host context と Gemini が所有する `## Gemini Added Memories` content を保持し、`traceary doctor --client gemini` は actionable な activation check を表示します。
- **Activation target contract と docs (#889, #896)** — 新しい host-native activation ADR で、Claude/Gemini の path、import-stub marker layout、status state、安全ルール、`.gitignore` policy、却下した代替案、release sub-issue sequence を定義しました。memory / CLI / integration docs は、Codex・Claude・Gemini を横断する 1 つの workflow として activation を説明します。

### Changed
- **共通 activation infrastructure (#890, #891)** — marker parsing、managed-region replacement、host target resolution、安全な activation file I/O を host 非依存の primitive に整理しました。二ファイル planner は host context stub と external memory file それぞれの action / status / diff を追跡し、external memory file を先に書き、symlink / directory / newer marker などの unsafe target を拒否し、冪等に動作します。
- **Activation workflow の dogfooding 証跡 (#896)** — release-prep docs に、Claude / Gemini の一時 fixture で `status -> dry-run --diff -> apply -> apply -> status -> doctor` を通した dogfood 結果を記録しました。Codex activation の挙動は v0.12.0 から変更ありません。

### Notes
- v0.13.0 は、v0.12 の Codex activation contract を維持しながら Claude Code / Gemini CLI の host-native activation を完成させる minor release です。
- Claude / Gemini の live runtime probe は、host authentication と初回 import approval が環境依存であるため、引き続き `TRACEARY_ENABLE_CLAUDE_RUNTIME_SMOKE=1` / `TRACEARY_ENABLE_GEMINI_RUNTIME_SMOKE=1` による opt-in です。default の smoke / dogfood path は、Traceary 側の決定論的な file planning、apply、冪等性、preservation、doctor behavior を検証します。

## [v0.12.0] - 2026-05-02

### Added
- **Durable-memory candidate の品質制御 (#857, #864)** — extraction が diff fragment、generated-code marker、単独 shell command（`rtk ...` wrapper を含む）、review-only conclusion、一時的な作業宣言、PR round chatter などの低 signal noise を隠すようになりました。一方で durable な日本語 / multilingual preference や constraint は保持します。
- **明示 remember / lifecycle 由来の抽出経路 (#856, #862, #865)** — explicit な "remember this" prompt、短い remember-intent follow-up と隣接 context、post-compact summary、clear/reset summary から、manual note だけに頼らず evidence ref 付きの reviewable durable-memory candidate を提案できるようになりました。
- **Candidate distillation (#858)** — `traceary memory distill` が 1 件以上の candidate memory を operator が整えた accepted fact に変換します。source ref を保持し、元 candidate の keep / reject / supersede handling を選べます。
- **Codex memory bridge の拡張 (#859, #860)** — Codex import は `~/.codex/memories/*.md` 配下の multi-file Markdown memory layout を決定論的に読みます。export は workspace memory と一緒に `global` memory も含められるため、host-level の運用ルールを repository-specific fact と一緒に渡せます。
- **Codex native activation (#866, #861, #867)** — `traceary memory activate --target codex` が dry-run/diff planning、read-only status (`missing`, `stale`, `in_sync`, `invalid`)、明示的な `--apply` 書き込みに対応しました。既定 target は Traceary 管理の Codex memory file (`~/.codex/memories/traceary.md`) です。apply は管理ブロック外の user-authored content を保持し、冪等で、新しい marker version を上書きせず、text/JSON で activated count を返します。`traceary doctor --client codex` でも同じ activation status と remediation command を表示します。
- **Host activation strategy docs (#868)** — memory / integration docs で、Traceary accepted store、instruction-file export、host-native activation の違いを明確化しました。v0.12 で実装済みなのは Codex で、Claude / Gemini native write は #883 / #884 に明示的に defer しています。

### Changed
- **Workspace export は既定で global memory を含む (#860)** — `memory export` / MCP export は、明示 workspace に対して `--no-global` / `include_global=false` を使わない限り global scope entry も含めます。
- **Codex import は legacy safety を維持しつつ shard に対応 (#859)** — legacy `MEMORY.md` は従来の heading allow-list を維持し、それ以外の Markdown shard は任意 heading 配下の list item を per-file evidence/artifact ref と symlink/size guard 付きで取り込みます。

### Notes
- v0.12.0 は durable-memory の品質、curation、Codex-native activation に焦点を当てた minor release です。Claude / Gemini は v0.12 では MCP tools と instruction-file export を使います。これらの host-native activation write は今後の follow-up であり、このリリースには含まれません。

## [v0.11.2] - 2026-04-28

### Added
- **durable-memory intent の診断 (#851)** — `traceary memory extract --debug-signals` が candidate を作成せずに、segment 単位の抽出判断を説明するようになりました。検出 feature、推定 type、score、decision、reason、evidence ref、artifact ref、source metadata (`client`, `event_kind`, `source_hook`) を出力します。debug path は extraction の dedupe、最高 score 選択、candidate-limit 挙動に揃えているため、dogfooding 時に signal が proposed / hidden / skipped / ignored のどれになったかを確認できます。

### Changed
- **明示的な memory intent を keyword 追加ではなく分類 (#851)** — `Durable Memory:`、`Memory Note:`、`Remember:`、`Remember this:`、`覚えておいて:`、`記憶:` などの durable-memory intent を認識します。明示 intent は default で可視 candidate になるだけの score を持ち、type が曖昧な場合も `preference` / `constraint` / `decision` / `artifact` / それ以外は `lesson` に安全に fallback して、remember request を silent drop しません。

### Fixed
- **memory metric の false positive を抑制 (#851)** — generic な `Memory:` / `メモリ:` telemetry 風の行は explicit durable-memory intent として扱わないようにし、`Memory: 2 GB` のような通常の resource log が visible lesson candidate になることを防ぎます。

## [v0.11.1] - 2026-04-28

### Fixed
- **command audit 証跡を汎用 event surface から取得可能に (#842)** — `command_executed` の event body に command line / exit code / input payload / output payload を含め、`list` / `search` / MCP `list_events` / MCP `search` から Bash の検証証跡を取得できるようにしました。handoff の recent command summary は従来どおり command line のみに丸めます。
- **Claude compact summary から durable-memory candidate を生成 (#844)** — compact-summary event にも prompt / transcript / note と同じ heuristic extraction を適用し、日本語 label / durable marker (`決定`, `判断`, `制約`, `教訓`, `次回`, `確認済み` など) を認識するようにしました。Claude 風の日本語 summary が silent `[]` にならず、review-only candidate を生成します。
- **Codex の stale hook install を memory-capture gap として診断 (#843)** — `traceary doctor` が Codex `Stop` hook について `transcript` と `session stop` の両方を要求し、`UserPromptSubmit` / transcript capture の欠落が durable-memory extraction を starvation させることを明示します。修復導線は `traceary hooks install --client codex --upgrade` です。

### Changed
- **memory extraction の可視性判定を signal scoring 化 (#835)** — `extracted` / `extracted-hidden` の判定を、文字長だけでなく structured label、evidence ref、artifact ref、英日 durable marker、Latin/CJK 長さを組み合わせた score で行うようにしました。duplicate candidate は source 判定前に dedupe key ごとの最高 score を選ぶため、弱い先行 signal が強い structured evidence を隠しません。

## [v0.11.0] - 2026-04-27

### Added
- **lifecycle 観測ドキュメント (#817, #818)** — `docs/hooks/lifecycle-events.md` と `docs/hooks/host-coverage.md` (en+ja) を新設し、6 つの lifecycle event kind と host 別 wiring matrix を整理しました。
- **hook 駆動 L2/L3 memory pipeline (#825, #826, #829, #831)** — Claude `PreCompact` の summary を `sessions.summary` に sync し、subagent-stop / session-end hook が `source=extracted` / `status=candidate` の memory を auto-extract、`handoff` と `get_context` の payload に candidate を status marker 付きで含めるようになりました。
- **品質フィルタ + extracted-hidden 可視性 (#831, #833)** — auto-extract された candidate を文字長ヒューリスティック (Latin 20 / CJK 10 runes、artifact 系は除外) でフィルタし、新規 `extracted-hidden` source は store には残しつつデフォルトでは表示しません。CLI / MCP search ともデフォルトでは `extracted-hidden` を除外し、明示時のみ含めます。
- **14 日経過した stale candidate の自動 expire (#834)** — gc が 14 日以上前の auto-extract された candidate (`source IN ('extracted', 'extracted-hidden')`) を削除します。FK 制約を壊さないよう、`supersedes_memory_id` で参照している側を先に NULL 化します。
- **SKILL 再定義 (#821, #822)** — `traceary-memory-review` (review/inbox/recap 専用) と `traceary-memory-remember` (明示要請時の write 専用) を 3 ホストすべてに同梱し、旧 `traceary-memory-capture` を deprecate しました。
- **Gemini lifecycle wiring (#819, #820)** — Gemini CLI で `BeforeAgent` を `prompt` event 源に、`PreCompress` を `compact_summary` marker に配線しました。
- **日次 host hook drift check (#828)** — `docs/operations/scheduled-tasks.md` に、上流 host hook reference と `host-coverage.md` の日次 diff を `/schedule` で回す手順を記載しました。
- **memory モデル docs (#823, #824, #827)** — README を 3 層モデル表現に揃え、`candidate` status の表記を統一、`evidence_refs` / `artifact_refs` の kind enum を公開しました。

### Changed
- **`traceary top` の East Asian Wide 文字対応 (#836)** — `top` / `event_text_formatter` / timeline padding の column 計算を rune count から runewidth ベースに置き換えました。host locale の差で結果が変わらないよう、init 時に `runewidth.DefaultCondition.EastAsianWidth` を narrow に固定しています。
- **MCP body truncation (#837)** — `list_events` / `get_context` / `search` で event body を default 500 runes で truncate し、`body_truncated` / `body_length` marker と `body_limit` / `full_body=true` の override を追加しました。truncate 時には `body_blocks` を出さず、再取得は同じ呼び出しに `full_body=true` を付ける指示を schema に明記しています。

### Notes
- Codex CLI の `compact_summary` は upstream openai/codex#16098 が未着地のため v0.11.0 でも未対応です。
- v0.11.0 は minor release: schema 変更なし、JSON contract の追加のみです。

## [v0.10.3] - 2026-04-26

### Breaking changes
- **`traceary top --snapshot --json` contract の分離 (#795)** — top snapshot JSON は `traceary session tree --json` の contract 再利用をやめ、top 専用 contract に分離しました。既存の session tree field は維持しつつ、live dashboard consumer 向けに `latest_event_kind` / `latest_event_message` / `latest_event_at` を追加します。

### Added
- **`traceary top` 行に workspace と latest event を表示 (#794)** — text snapshot と live TUI の各行に `workspace=…/owner/repo`（末尾保持、36 runes で truncate）と `last=<kind>: <message>`（80 runes で scrub + truncate、event が無い session は `-`）を追加し、並列 session を一目で区別できるようにしました。interactive 推奨フロー doc でも `traceary top` を最初の live 確認コマンドとして紹介します。
- **`SessionSummary` に latest event metadata を追加 (#793)** — `list_sessions.sql` / `list_session_tree.sql` / `session_lineage.sql` に `latest_events` window function CTE を追加し、`LatestEventKind` / `LatestEventMessage` を 1 query で取得します。tie-breaker は `created_at DESC, id DESC`、新規 index `idx_events_session_created_at_id_desc` を追加しました。body は `ExtractPlainBody` を必ず通すため transcript の thinking block は message に到達しません。MCP `session_status` payload は新 field を露出しないことをテストで担保します。

### Performance
- **`list_sessions` を集計前に pagination する (#793)** — `LIMIT` / `OFFSET` を `filtered_sessions` CTE 内に push down し、event 集計が呼び出し側が要求した page 分の session にだけ走るようにしました。


## [v0.10.2] - 2026-04-26

### Fixed
- **Hook audit / subagent-stop test の時間爆弾** — `TestRootCLI_HookAuditCommand_UsesActiveSubagentSession` と `TestRootCLI_HookSubagentStopCommand_EndsChildAndClearsActiveState` の `started_at` がハードコードされており、24 時間 TTL (`hookActiveSubagentStateTTL`) を超えると `pruneHookActiveSubagentState` がアサート前に状態をクリアして失敗していました。v0.10.1 の Homebrew formula PR の CI で発覚。`time.Now().UTC()` を使う形に修正し、常に TTL 内に収まるようにしました。

## [v0.10.1] - 2026-04-26

### Fixed
- **`Agent` tool 名に対する PreToolUse subagent capture (#785)** — Claude Code の plugin hook が PreToolUse:subagent-start で `Task|Agent` を matcher に取るよう修正しました。以前は `Task` のみを受け付けていたため、現行の Claude Code が `Agent` という tool 名で dispatch する subagent 呼び出しが active-subagent state file も子 session 行も生成せずに通過していました。v0.10.0 リリース後の dogfooding (#778) で発見しました。

## [v0.10.0] - 2026-04-26

### Added
- **Bundle manifest v2 skeleton (#737)** — bundle export は `events` の table registry entry (`table_name`, file, row count, SHA-256 checksum) を含む `manifest_version=2` を書き出します。import は v1 reader path を維持し、`bundle import` に `--on-conflict {skip,replace,error}` と予約済みの `--missing-parent {reject,skip,backfill}` flag を追加しました。
- **Bundle durable memories (#739)** — bundle export は scope、validity、supersession、evidence refs、artifact refs を含む `memories.ndjson` を追加します。bundle import は `memories_imported` / `memories_skipped` を表示し、新規 import された memory は source が accepted でも review 必須の `candidate`（candidate trust default）として保存するため、cross-machine の memory trust が自動昇格しません。
- **Marketplace release manifest verification (#713)** — `scripts/verify_release_manifests.py` が Claude/Codex marketplace manifest の存在と、Claude / Gemini / Codex plugin manifest の version が root の `VERSION` と一致することを検証します。CI、release workflow、`make release/bump` が公開前にこの guard を実行します。
- **`traceary doctor` の sectioned output (#734)** — doctor report を `Environment` / `Database` / `Plugins` / `MCP` / `Hooks` に分類し、JSON に additive な `sections` / `summary` / `exit_code` を追加しました。check severity は `PASS` / `WARN` / `FAIL` に正規化し、終了コードは all pass = `0`、fail あり = `1`、fail なし warning あり = `2` です。
- **Experimental Anthropic native memory-tool backend (#742)** — `pkg/anthropicmemory` が Anthropic SDK の `BetaMemoryTool20250818CommandUnion` payload を受け取り、Traceary local の `memory_tool_files` table を backend にした SDK `tool_result` content を返す Go handler を公開します。tool contract は `memory_20250818` に pin し、upgrade は SDK field の自動 bump ではなく manual review 必須です。live API smoke 用 example は `examples/anthropic-memory/` にあります。

### Docs
- README と Claude plugin docs は、削除済みの `claude plugins install` CLI 表記ではなく Claude Code の `/plugin marketplace add` → `/plugin install` flow を案内します。
- `docs/release/README.{md,ja.md}` に release manifest verification と、version drift 時の `make release/bump VERSION=X.Y.Z` 修正手順を追加しました。
- `docs/integrations/anthropic-memory-tool.{md,ja.md}` — native memory tool と Traceary MCP `manage_memory` の使い分け、path traversal / size limit の threat model、SDK wiring、storage inspection / backup、experimental status、version pinning を説明します。`docs/integrations/agent-sdks.{md,ja.md}` は誤っていた Python lock-in 理由を削除し、native Go backend へ link します。

### Breaking changes
- **MCP tool 統合 (#708, breaking)** — MCP server が公開する tool はちょうど 8 個になりました。旧 24 tool 名は削除し、action parameter dispatch に移行しました:

  | 旧 tool | 新しい呼び出し |
  |---|---|
  | `propose_memory` | `manage_memory(action="propose", ...)` |
  | `remember_memory` | `manage_memory(action="remember", ...)` |
  | `accept_memory` | `manage_memory(action="accept", ids="<id>", ...)` |
  | `reject_memory` | `manage_memory(action="reject", ids="<id>")` |
  | `expire_memory` | `manage_memory(action="expire", ids="<id>", ...)` |
  | `supersede_memory` | `manage_memory(action="supersede", target_id="<id>", fact="...", ...)` |
  | `set_memory_validity` | `manage_memory(action="set_validity", ids="<id>", valid_from="...", valid_to="...", ...)` |
  | `import_memory_instructions` | `manage_memory(action="import_instructions", ...)` |
  | `accept_memories_batch` | `manage_memory(action="accept", ids=[...], ...)` |
  | `reject_memories_batch` | `manage_memory(action="reject", ids=[...])` |
  | `retrieve_memories` | `query_memory(action="retrieve", ...)` |
  | `export_memories` | `query_memory(action="export", ...)` |
  | `memory_pack` | `query_memory(action="pack", ...)` |
  | `scan_memory_hygiene` | `query_memory(action="scan_hygiene", ...)` |
  | `start_session` | `manage_session(action="start", ...)` |
  | `end_session` | `manage_session(action="end", ...)` |
  | `active_session` | `session_status(action="active", ...)` |
  | `latest_session` | `session_status(action="latest", ...)` |
  | `session_handoff` | `session_status(action="handoff", ...)` |
  | `add_log` | `record_event(type="log", ...)` |
  | `add_audit` | `record_event(type="audit", ...)` |
  | `list_events` | `list_events(...)` |
  | `search` | `search(...)` |
  | `get_context` | `get_context(...)` |

- **CLI JSON timestamp と duration の freeze (#729)** — golden fixture を記録する前段として、CLI `--json` のすべての timestamp フィールド (`created_at` / `started_at` / `ended_at` / `valid_from` / `valid_to` 等) を UTC RFC3339Nano (`YYYY-MM-DDTHH:MM:SS[.nnnnnnnnn]Z`) に統一。`traceary session tree --json` は `duration_ms` を削除し `duration_sec` のみを保持。`traceary timeline --json` は string `duration` を numeric `duration_sec` に置き換え。

## [v0.9.0] - 2026-04-25

マイナーリリース: **multi-host local memory substrate completion (v1.0 前の安定化)**。v0.9 では v1.0 スコーピング前の portability + 構造ギャップを埋めます。CLI のトップレベル整理、durable memory への additive な temporal graph overlay、暗号化済みクロスマシン event バンドル、agent SDK 統合 docs の整備が中心です。

### Added
- **Memory graph overlay (#573)** — additive な `memory_edges` テーブルで、既存 memory ストア上に型付き関係 (`supersedes` / `contradicts` / `supports` / `related-to` / `causes`) を重ねます。各 edge は自身の半開区間 `[valid_from, valid_to)` を持ち、`--as-of` クエリが memory validity と合成できます。`traceary memory graph add <from> --to <id> --relation <type>` と `traceary memory graph list [--memory-id <id>] [--relation <type>] [--as-of <ts>]`。migration 000013 + 複合 partial index 追加。SQLite が主ストアのまま、graph DB 依存はなし。完全な評価は `docs/architecture/temporal-memory.ja.md` を参照。
- **暗号化可搬バンドル (#572)** — `traceary bundle export --out <path>` が XChaCha20-Poly1305 アーカイブ (Argon2id で鍵導出) を出力。任意の transport (AirDrop / scp / Syncthing / iCloud — すでに AEAD 暗号化済みのため) で運べます。`traceary bundle import` は冪等 (UNIQUE 衝突は `events_skipped` カウント)。v0.9 では events のみ。sessions / audits / memories / edges は #702 に follow-up。
- **Agent SDK 統合 docs (#571 + #564-A)** — `docs/integrations/agent-sdks.{md,ja.md}` で Claude Agent SDK / OpenAI Agents SDK / Google ADK を検証済みの MCP 統合例とともに整理。Python コードは追加なし — `traceary mcp-server` が canonical path。Anthropic native memory-tool backend は #699 で v0.10 defer。

### Changed
- **CLI トップレベル再整理 (#696)** — 管理系を `store` 配下へ移動 (`store init`、`store backup create/restore`、`store gc`)、session ブートストラップ系を `session` 配下に集約 (`session handoff`、`compact-summary` を置き換える `session handoff --compact-only`)。トップレベル数 22 → 16。旧 top-level `init` / `backup` / `gc` / `handoff` / `compact-summary` は **deprecated alias** として動作し続けますが、deprecation 通知は **stderr** にだけ送られます (v0.8.x のスクリプトで stdout が byte-for-byte 互換)。`--help` のリストからは隠されます。alias は v1.0 で削除予定。

### Dependencies
- `github.com/pelletier/go-toml/v2` 2.2.4 → 2.3.0
- `golang.org/x/mod` 0.34.0 → 0.35.0
- `golang.org/x/sys` 0.42.0 → 0.43.0
- `modernc.org/sqlite` 1.48.2 → 1.49.1
- 新規: `golang.org/x/crypto` (Argon2id + XChaCha20-Poly1305 を bundle 暗号化に使用)

### Docs
- `docs/architecture/temporal-memory.{md,ja.md}` — temporal graph 評価 + 最小 overlay 設計。
- `docs/integrations/agent-sdks.{md,ja.md}` — SDK MCP 統合マトリクスと example。
- `docs/operations/cross-machine-handoff.{md,ja.md}` — bundle export/import フロー、transport 推奨、schema 安全ルール。
- CLI リファレンスで `session handoff` / `store *` を canonical 表記として案内、旧パスは deprecated として記録。

### v0.9.0 に含まれる作業項目
- #696 v0.9-5 CLI subcommand 再整理
- #573 v0.9-3 temporal knowledge graph 評価 + 最小 overlay
- #571 v0.9-1 OpenAI Agents SDK / Google ADK 統合評価
- #564 v0.9-4 Claude Agent SDK 統合 (MCP 経路。native memory-tool backend は #699 へ split)
- #572 v0.9-2 暗号化 bundle export / import (events)

### Follow-up
- #699 — v0.10 で Anthropic native memory-tool backend を再評価
- #702 — v0.10 で bundle を sessions / audits / memories / edges に拡張

## [v0.8.2] - 2026-04-24

v0.8.1 quality phase で見つかった tech-debt をまとめた patch リリース。transcript の search が thinking block 本文を漏らさなくなり、MCP \`list_events\` は plain-text projection に加えて canonical block 形も返すようになり、\`--source-hook\` フィルタは複合 index を使い、\`presentation/cli/doctor.go\` は \`infrastructure/filesystem\` を直接 import しなくなりました。

### Added
- **MCP \`list_events\` / \`add_log\` が \`body_blocks\` を返す** — canonical transcript envelope は構造化された \`[{type, text}, ...]\` として公開されるので、プログラム的コンシューマは transcript を round-trip したり独自の block-aware renderer を書けます。既存の \`body\` フィールドは plain-text projection (thinking は含まない) を返し続けます。\`search\` と \`get_context\` は意図的に \`body_blocks\` を省略します (これらのサーフェスで thinking block の内容が漏れないようにするため)。
- **source_hook 用 SQLite 複合 index** — migration 000012 が既存の \`idx_events_source_hook\` を落として \`idx_events_source_hook_time (source_hook, created_at DESC, id DESC) WHERE source_hook IS NOT NULL\` に置換。primary-only query と legacy-fallback UNION ALL query の分離と合わせて、\`traceary list --source-hook <name>\` が covering index scan を使うようになり、created_at 順スキャンを in-memory でフィルタしていた旧挙動が解消されました。

### Changed
- **\`application\` に plugin / hooks inspector の契約を追加** — \`application.PluginCacheInspector\` + \`PluginCacheStatus\`、\`application.ClaudePluginDetector\` + \`ClaudePluginDetection\`、および \`application.HooksInspector\` の \`ExtractManagedKeyFromEntry\` メソッド。\`presentation/cli/doctor.go\` と \`claude_plugin_detection.go\` は \`infrastructure/filesystem\` を直接 import する代わりにこれらの interface 経由で利用するようになり、v0.8.1 quality phase で指摘された hexagonal の依存方向違反を解消しました。

### Fixed
- **\`traceary search\` が thinking-only match をスキップ** — v0.8.1 で \`ExtractPlainBody\` は表示面から thinking block を除外していましたが、SQL search は生の envelope に対して \`body LIKE ?\` を走らせていました。結果、thinking block 内にだけマッチする検索は、表示が空の行を返し、内部推論を search 面に漏らす形になっていました。SQL は canonical envelope に対して \`json_each\` で text block だけを取り出した射影に対して \`LIKE\` を走らせるようにしました (\`typeof()\` guard が \`DecodeCanonicalEnvelope\` と同等の契約を保証します)。legacy plain-text row と非 envelope JSON は従来通り生で searchable のままです。
- **Gemini CLI smoke 警告** — \`scripts/smoke_test_integrations.sh gemini\` は \`~/.gemini/projects.json\` に \`{}\` を書いていました。Gemini CLI 0.38 は \`{"projects":{}}\` を期待しており、\`ProjectRegistry.getShortId\` が cleanup 中に throw するため、smoke 出力に \`Early cleanup failed\` / \`Tool output cleanup failed\` が 2 件ずつ出ていました。正しい shape を書けば smoke coverage を弱めずに警告を黙らせられます。

### v0.8.2 に含まれる作業項目
- #682 transcript JSON envelope 内の thinking block を search から除外
- #683 \`--source-hook\` フィルタで source_hook index が使われるように修正
- #684 MCP list_events / add_log に body_blocks 追加
- #685 doctor が infrastructure/filesystem を直接 import しないように refactor
- #536 gemini smoke cleanup warning を silence

## [v0.8.1] - 2026-04-24

**hook の出処記録、transcript の構造化、validity 精度** を中心にした patch リリース。新しい `events.source_hook` 列が各イベントを生成した host 側 hook を正確に記録し、transcript / prompt の body は thinking と text を分離した構造化 JSON ブロックとして保存され、SQLite の memory validity フィルタは小数秒を落とさなくなったので半開区間 `[valid_from, valid_to)` の境界が正しく動きます。

### Added
- **`events.source_hook`** — 各イベントに、それを生成した hook 識別子 (`stop`、`subagent_stop`、`pre_compact`、`post_compact`、`session_start`、`session_end`、`user_prompt_submit`、`post_tool_use`、`after_agent`、`after_tool`) が付きます。hook 以外の書き込み (`traceary log`、MCP `add_log`) は NULL のままです。`traceary list --source-hook <name>` と MCP `list_events` の `source_hook` パラメータで絞り込め、`traceary show`、`list --wide`、`list --json`、`list --fields source_hook`、`context`、replay HTML すべてで表示されます。v0.8.0 以前の `[phase:subagent]` / `[phase:pre-compact]` body prefix row も、移行期間の fallback で同じ名前のフィルタに引っかかります。
- **transcript / prompt body の block 化** — 補助アシスタント transcript とユーザー prompt は `{"blocks":[{"type":"thinking","text":"..."},{"type":"text","text":"..."}]}` という JSON envelope で保存されるようになりました。block-aware なコンシューマは内部推論とユーザー向け回答を分離できます。legacy のプレーン文字列 row はそのまま round-trip します。envelope 形ではない任意の JSON body (例: `{"foo":"bar"}` の note) も手を加えずに保持されます。
- **`memory supersede --from / --to`** — CLI と MCP `supersede_memory` が置換先 memory の validity 境界を明示できます。`valid_to < valid_from` は `set-validity` と同じロジックで拒否します。
- **plugin cache multi-version warning** — `doctor` の stale チェックに、Claude plugin cache に複数バージョンの Traceary が共存しているとき (resumed session で `claude plugins update` を走らせた直後に起きがち) の警告を併合しました。fresh session で起動し直すガイダンスを返します。

### Changed
- **memory validity timestamp の保存形式** — `valid_from` / `valid_to` は固定長 9 桁 nano に正規化され、SQLite の辞書順比較が `time.Time` の比較と完全に一致するようになりました。v0.8.1 より前の row は migration 000010 で一度だけ書き換えます。validity フィルタは `datetime()` ラップを外したので partial index `idx_memories_valid_window` が実際に使われます。
- **`MemoryUsecase.Supersede` が validity を継承** — `memory hygiene apply` の supersede 遷移では、caller が明示的に上書きしない限り、置換先 memory が元の `[valid_from, valid_to)` 窓を引き継ぐようになりました。以前は捨てていて、`validity_overlap_supersede` が自己矛盾を作っていました。
- **hook body-prefix marker を write 側で廃止** — `hook_runtime` は `session_ended` に `[phase:subagent]` を、`compact_summary` に `[phase:pre-compact]` を付けなくなりました。代わりに `source_hook` が lifecycle を識別します。reader は v0.8.1 より前の row のために prefix fallback を維持します。

### Fixed
- **非 canonical な `--traceary-bin` basename** — `hooks install --upgrade` と `doctor` が、パッケージ済みバイナリが非 canonical なパス / basename (symlink、`/usr/local/bin/traceary-dev`、Homebrew cellar パス) にあるときでも Traceary-managed なコマンドを正しく認識します。以前の build は「追加」「削除」summary の誤報を出していました。

### Docs
- CHANGELOG 本ファイル (en / ja).

### v0.8.1 に含まれる作業項目
- #662 transcript / prompt body の JSON block 構造化
- #664 SQLite memory validity フィルタの小数秒脱落
- #665 `MemoryUsecase.Supersede` が valid_from / valid_to を伝播しない
- #666 Log redaction の統合
- #667 非 canonical な `--traceary-bin` basename の検出
- #670 doctor plugin-cache の active-snapshot / cache 不一致検出
- #672 events.source_hook 列 (書き込み側)
- #679 source_hook 読み取り側 — CLI / MCP filter + JSON field + replay HTML + body prefix marker retire

## [v0.8.0] - 2026-04-22

**replay UX / 時間的 memory / transcript 取得** を中心にしたマイナー: オペレーターが共有できる self-contained な replay HTML、memory ごとの有効期間窓、Claude Code / Codex CLI / Gemini CLI 全部の assistant 応答 transcript 取得。加えて Claude Code の 2026-Q2 hook (SubagentStop / PreCompact) を wire し、`traceary hooks install` / `doctor` の UX を締め直しています。

### Added
- **Replay export** — `traceary replay --out <path>` で inline CSS・外部アセットなしの self-contained HTML を 1 ファイルで書き出します。4 パネル (Sessions / Timeline blocks / Failure hotspots / Durable memories) と generated-at footer 構成。`--sessions` / `--events-per-session` / `--memories` / `--timeline-blocks` / `--hotspots` で各パネルの件数制御。timeline と hotspot は `traceary timeline` / `traceary list --failures-only` と同一意味なので相互参照できます。
- **transcript event** — 最終 assistant 応答を記録する新 event kind。Claude Code `Stop` (JSONL `transcript_path`) / Codex CLI `Stop` (`last_assistant_message`) / Gemini CLI `AfterAgent` (`prompt_response`) の 3 hook で発火。本文には built-in redactor とオペレーター設定の `redact.extra_patterns` が適用されます。
- **Memory の時間的有効期間** — accepted memory は `[valid_from, valid_to)` の half-open window を保持。`traceary memory set-validity --from / --to / --clear-to` で窓を設定、`traceary memory list --as-of YYYY-MM-DD` や MCP `session_handoff` / `memory_pack` が窓でフィルタするため任意時点へ time-travel した retrieval ができます。
- **Memory retrieval preset** — `traceary memory list --preset resume | review | incident` と MCP `session_handoff` / `memory_pack` に built-in の type / confidence / limit preset。`read.presets` のユーザー定義で同名を上書き可能。明示的な filter フラグは preset より優先。
- **Memory hygiene detector** — `memory hygiene scan` に `validity_overlap_supersede` を追加 (validity 窓を annotation した pair が重なるケース)。半開区間で disjoint な pair は historical fact として汎用 `supersede_candidate` からも除外されます。
- **Claude Code SubagentStop + PreCompact hook** — `traceary hook subagent-stop claude` と `traceary hook compact claude pre-compact` で wire。SubagentStop は `session_ended` + `[phase:subagent]` prefix、PreCompact は `compact_summary` + `[phase:pre-compact]` prefix として記録。`loadCompactSummary` が prefix を skip するので handoff / memory_pack は引き続き post-compact summary を返します。
- **PostToolUse matcher 拡張** — Claude hook install が `Bash` / `mcp__.*` に加えて `Read | NotebookRead | Edit | MultiEdit | Write | NotebookEdit | Grep | Glob | Agent | Task | TodoWrite | WebFetch | WebSearch | ExitPlanMode` を監査対象に。Claude Code 組み込みツールの利用をすべて audit できます。
- **`hooks install --upgrade`** — 非破壊マイグレーション。Traceary 管理分だけ置換、ユーザー追加分は保持、旧 event entry は strip、追加 / 更新 / 保持 / 削除の内訳を印字。`--force` とは排他。
- **`hooks install --matcher <preset>`** — `PostToolUse` の matcher preset `minimal` (`Bash` + `mcp__.*`)、`default` (+ v0.8-6 で追加された組み込みツール一覧。packaged install と同じ)、`all` (+ `.*`) の 3 つ。`--matcher` を省略すると `default`。
- **doctor の新 check** — `claude-plugin-cache` (cached plugin version vs marketplace manifest を semver 比較、古い場合は `claude plugins update` を案内) と `<client>-host-capabilities` (2026-Q2 のホスト機能を informational に表示)。
- **MCP 追加分** — `add_log` に redaction (built-in + `extra_redact_patterns`) が適用、`session_handoff` / `memory_pack` に `as_of` (時間 travel)、`retrieve_memories` が retrieval preset 対応。

### Changed
- **Read-only usecase を application 層に** — `ContextUsecase` / `ReplayUsecase` が `queryservice.*` を直接消費する設計になり、CLI / MCP は共通 builder を使用。Presentation 層で zero-value usecase を構築する fallback は削除。
- **Event body phase marker 共通化** — `domain/types/event_body_markers.go` に `EventBodyMarkerCompactPreSnapshot` / `EventBodyMarkerSubagentStop` を一元定義。kind を増やさず body prefix で phase を表現する方針なので下流消費は backwards-compatible。
- **Redaction leaf package** — `application/redaction` を write-side usecase に依存しない leaf package に整理。`transcript` / `add_log` 取り込みと `traceary log` / `hook audit` で同じ redactor 集合を共有。
- **Codex Stop の実行順序** — packaged Codex hook は `hook transcript codex` を先に、`hook session codex stop` を後に実行 (session-stop が workspace state file を clear するため、transcript は先に発火させて persisted workspace を使う)。

### Fixed
- **transcript redaction parity** — `hook_runtime.go` と MCP `add_log` が `extra_redact_patterns` を適用するようになり、audit path と同等のポリシーに。以前は transcript 本文だけ組織固有 secret shape が漏れていました。
- **CLI と MCP の null shape** — JSON 出力で CLI が `null` / MCP が `""` (あるいは逆) で食い違っていたフィールドを統一。空文字は省略、明示的 null は "未設定" 意味に固定。
- **`doctor` の pseudo-version semver 比較** — Go の pseudo-version (`v0.7.3-0.YYYYMMDDhhmmss-abc...`) を最新 release tag と semver 比較。dev build は "newer than the latest release" と報告されるようになりました。
- **`doctor` の plugin cache 古さ検出** — cached plugin manifest と marketplace manifest を読んで、cached が古ければ warn + `claude plugins update` を案内。
- **Hooks merge で `--matcher` だけ変更された pair** — managed key 比較に matcher も含めるようになり、preset 変更 (同 event・別 matcher) は `Refreshed` として扱われます。

### Docs
- `docs/hooks/contract{,.ja}.md` の三層 capability 表が transcript の新挙動と 2026-Q2 host-capability 付録を反映 (SubagentStop / PreCompact / Codex `last_assistant_message` / Gemini `AfterAgent` がすべて `wire 済み`)。
- `docs/integrations/codex-plugin{,.ja}.md` と `docs/integrations/gemini-extension{,.ja}.md` の「自動で組み込むもの」セクションに transcript hook を列挙。
- `docs/cli/README{,.ja}.md` に `--upgrade`, `--matcher`, `--timeline-blocks`, `--hotspots`, `--as-of`, `--preset` を該当コマンド配下で記載。

### Included work items for v0.8.0
- #566 v0.8-4 memory block 構造の評価
- #565 v0.8-3 temporal validity
- #606 v0.8-7 Claude Stop で transcript 取得
- #605 v0.8-6 PostToolUse matcher 拡張
- #570 v0.8-5 memory retrieval preset
- #563 v0.8-1 replay export
- #624 v0.8 quality-phase polish
- #625 v0.8-followup redaction leaf package 化
- #619 v0.8-followup transcript → memory extraction + MCP 説明
- #629 v0.8-followup SetValidity の CLI/MCP テスト
- #635 v0.8-followup propose_memory SKILL.md の誘導
- #640 v0.8-followup transcript kind の整合
- #633 v0.8-followup doctor plugin cache version check + upgrade docs
- #634 v0.8-followup doctor pseudo-version の semver 比較
- #626 v0.8-followup transcript extra_redact_patterns
- #628 v0.8-followup CLI / MCP の JSON null shape
- #617 v0.8-followup as_of ContextPackCriteria
- #648 v0.8-followup MCP add_log redaction
- #621 v0.8-followup PostToolUse matcher 2026-Q2
- #632 v0.8-followup hooks install `--matcher` preset
- #654 v0.8-followup monitoring UX agent を default に
- #637 v0.8-followup hooks install `--upgrade` flag
- #616 v0.8-followup auto-supersede heuristic (validity_overlap_supersede)
- #627 v0.8-followup replay bundle を application 層へ
- #636 v0.8-followup SubagentStop + PreCompact hook
- #630 v0.8-followup replay timeline + failure-hotspot panel
- #631 v0.8-followup transcript Codex / Gemini parity
- #666 v0.8.0 Log の redaction を EventUsecase 側に集約 (AuditRedaction と対称化)
- #667 v0.8.0 非 canonical な `--traceary-bin` basename を name prefix で認識

## [v0.7.2] - 2026-04-20

v0.7.1 の実運用で判明した tail polling の SQLITE_BUSY、audit 二重記録、hook install UX の問題を一括で潰す operational-safety hotfix です。

### 追加
- `traceary hooks install --global` で user-level config (`~/.claude/settings.json` / `~/.gemini/settings.json`) へ書き込めるようにしました。Codex は元から user-level なため `--global` は no-op 通知を出して続行します。`--global` は `--output` と排他で、HOME が相対パスの場合は拒否します。
- `traceary doctor` に `<client>-global-config` check を追加 (Claude / Gemini)。従来の project-level `<client>-config` と併せて両 scope の状態が一度に確認できます (Codex は既に user-level なため対象外)。

### 修正
- SQLite DSN に `journal_mode=WAL` / `synchronous=NORMAL` / `busy_timeout=5000` を有効化し、`traceary tail` の poll が短命な hook write にブロックされない / 一時的なロック競合は自動で retry される構成にしました。
- `traceary hooks install --client claude` は `~/.claude/settings.json` の `enabledPlugins` を参照して Traceary Claude Code plugin が有効な状態では install を skip し通知します。plugin + settings.json の二重登録で audit が 2 回記録される問題を解消。`--force` で plugin 開発時の両方登録を明示許可できます。
- `traceary doctor --client claude` は plugin + settings の二重登録を `warn` として報告し、plugin 有効時でも project 側の settings が破損していれば `fail` を維持します (従来は silent pass でした)。

### ドキュメント
- `docs/hooks/README{,.ja}.md` に `--global` / plugin-skip 挙動 / 追加された doctor check を記載。
- `docs/operations/README{,.ja}.md` に新 SQLite pragma と WAL sidecar の扱いを追記。
- `docs/backup/README{,.ja}.md` に live DB を sidecar (`<db>-wal` / `<db>-shm`) なしでコピーした場合の注意を追加。
- `docs/integrations/claude-plugin{,.ja}.md` に plugin 導入時は `hooks install` 不要である旨を記載。
- `docs/cli/README{,.ja}.md` の hooks install セクションに `--global` を追加。

### 対応 issue
- #607 v0.7.2-1 SQLite DSN WAL + busy_timeout
- #603 v0.7.2-2 hooks install / doctor plugin-aware dedup
- #604 v0.7.2-3 hooks install --global + doctor global-config check

## [v0.7.1] - 2026-04-20

v0.7 の Multi-AI レビューと v0.7.0 リリース workflow で洗い出された穴を塞ぐ patch リリースです。

### 追加
- `traceary memory hygiene scan --similarity <N>` に新 suggestion kind `supersede_candidate` を追加。同 scope で fact text は異なるが単語 Jaccard 類似度が閾値 (既定 0.6) 以上のペアを検出し、古い方を supersede 対象、新しい方の fact を置換テキストとして提案 (`replacement_memory_id` / `replacement_fact` / `similarity`)。`memory hygiene apply --ids` は `MemoryUsecase.Supersede` 経由で scope / type / refs を継承しつつ置換を適用。
- MCP `export_memories` (read-only) を追加。accepted memory を CLAUDE.md / AGENTS.md / GEMINI.md 形式の markdown として返し、agent host からファイルシステム経由でなくとも bridge を扱えるように。MCP `import_memory_instructions` は path / inline markdown のいずれかを受け取り candidate を propose する。

### 変更
- Bridge marker parser が `:v<N>` 形式の任意バージョンを regex でマッチするようになり、binary の既知最大版を超える `:v<N>` は警告を出す。exporter は引き続き `:v1` を書き出し、CLI の merge helper は新しいブロックを古いバイナリで上書きできないよう refuse するので、将来の `:v2` コンテンツが静かに失われることはない。
- Release workflow の umbrella auto-close matcher が、push された tag が `vX.Y.0` 形式のときに minor-version の title prefix (`v0.7: ...`) も受理するように拡張。将来の minor リリースで umbrella が自動 close される。

### 修正
- release workflow の `git tag` validation が `${{ inputs.tag }}` を shell へ直接展開していた GitHub Actions injection 形状を env 経由に変更。
- `mergeMemoryExportIntoExistingFile` の marker regex に行頭アンカーを追加し、prose (例: 手書きドキュメント内で marker 文字列に言及しているケース) が managed block として誤認されないように。
- `import_memory_instructions` MCP tool の annotation を `DestructiveHint: false` に修正 (`propose_memory` と同様、candidate を追加する additive write)。

### 対応 issue
- #592 v0.7.1-1 release workflow matcher
- #593 v0.7.1-2 similarity-based supersede suggestion
- #594 v0.7.1-3 MCP export / import instructions tools
- #595 v0.7.1-4 bridge marker `:v<N>` forward-compat parsing

## [v0.7.0] - 2026-04-20

Codex 標準化 + durable-memory governance リリースです。read UX (configurable columns / preset / color highlight / session follow) を進めつつ、Codex と subagent lineage の一級 capture を追加し、durable memory を inbox review / host ファイル双方向 bridge / hygiene ツールを備えた governed substrate に昇格させました。

### 追加
- `traceary memory import codex` で `~/.codex/memories/MEMORY.md` の User preferences / Reusable knowledge / Failures セクションを file evidence ref 付きの candidate として取り込み
- `traceary memory inbox list / accept --ids / reject --ids` と MCP `accept_memories_batch` / `reject_memories_batch` で candidate レビューを完結
- `traceary memory export --target <claude|codex|gemini> --out <path>` で accepted memory を `<!-- traceary-memories:begin:v1 -->` マーカー付き markdown として deterministic に書き出し、既存の手書きセクションは保持したまま管理ブロックのみを置換
- `traceary memory import instructions --source <...> --in <path>` で CLAUDE.md / AGENTS.md / GEMINI.md からの候補取り込みをサポート (marker 内は重複回避のため skip)
- `traceary memory hygiene scan` が `redaction_hit` / `expiry_candidate` / `duplicate` を提案、`memory hygiene apply --ids` で該当 transition を commit、MCP `scan_memory_hygiene` が読み取り専用で mirror
- `traceary tail --follow-session <prefix>` で特定 session の tailing (最低 8 rune、UUID 対応)
- `traceary session tree` JSON に `parent_session_id` / `depth` / `duration_ms` / `subagent_type` を追加、text 行に subagent role と `N cmds / M events`、`--root <session-id>` で subtree フォーカス、`--ongoing-only` で active lineage のみ
- `traceary tail / list / search` に `--fields` (列順指定)、`--preset` (built-in: `failures` / `prompts-only` / `compact-summaries` + user-defined)、`--color=auto|always|never` highlight を追加 (`NO_COLOR` + terminal-injection 対策込み)
- Codex hooks が `UserPromptSubmit` をサポート、公式 Plugin Directory レイアウトに準拠
- `traceary doctor` に `<client>-host-capabilities` informational check を追加し、2026 Q2 時点の host 機能ギャップ (Claude `SubagentStop` / `PreCompact`、Codex memory feature flag、Gemini 0.38.x memory-manager preview) を surface
- MCP tool metadata / annotations 監査で Tool Search 時代に適合

### 変更
- Codex 標準化 (v0.7-1) により Codex 統合が `/plugins` フローと Plugin Directory 規約に一致
- Read コマンドのデフォルト出力は fields / preset / color サーフェスで駆動 (`--wide --utc` は v0.6.1 バイト一致を維持)
- durable-memory の list criteria が `Sources()` を SQLite 層まで push-down し、inbox の `--source` が pagination 正しく動作

### 修正
- `traceary memory import codex` が symlink した MEMORY.md を EvalSymlinks 解決前の Lstat で拒否 (memory root 内の他ファイルへのリダイレクトを防ぐ)
- Bridge import の dedupe 事前ロードで実 SQLite が要求する limit>=1 を遵守 (Codex memories import 側の latent bug も同時修正)
- `memory export --out` が既存の CLAUDE.md / AGENTS.md / GEMINI.md の手書きセクションを破壊しなくなり、管理マーカー部分のみを置換
- `tail --follow-session` が filter 前の unfiltered batch で cursor を前進させるため、非一致 session の trafic が scan 窓を塞がない
- `session tree --ongoing-only` が `status=stale` セッションを除外 (end event が無いことを理由に ongoing 扱いしていた問題)
- sanitizer / size-guard / parser の堅牢性を memories import / bridge import 経路でまとめて改善

### 対応 issue
- #551 v0.7-1 Codex plugin directory
- #575 v0.7-2 Codex UserPromptSubmit capture
- #576 v0.7-3 Codex memories import
- #552 v0.7-4 host matrix / doctor / smoke refresh
- #553 v0.7-5 tail / list / search の configurable columns
- #554 v0.7-6 saved view presets
- #555 v0.7-7 highlight / color with NO_COLOR support
- #556 v0.7-8 `tail --follow-session`
- #557 v0.7-9 durable-memory review inbox
- #560 v0.7-10 CLAUDE.md / AGENTS.md / GEMINI.md bridges
- #561 v0.7-11 subagent lineage in session tree
- #568 v0.7-12 durable-memory hygiene (redaction / expiry / duplicate)
- #569 v0.7-13 MCP tool metadata / annotations audit

## [v0.6.1] - 2026-04-15

`tail` / `list` / `search` / `timeline` のターミナル視認性を改善したリリースです。

### 追加
- `traceary timeline` の workspace ごとのサブロウ表示と、`compact_summary` → 最初の `prompt` → kind count フォールバック順で選ばれるアクティビティ要約、さらに JSON 出力の `workspace_breakdown` 配列
- `tail` / `list` / `search` / `timeline` のテキスト出力に `--utc` フラグを追加（デフォルトは現地時刻のまま）
- `presentation/cli/event_text_formatter.go` を共通ヘルパーとして新設し、compact / wide 行フォーマッタや timestamp / session / workspace の短縮ロジックを `tail`, `list`, `search` で共有
- `docs/cli/README.md` / `docs/cli/README.ja.md` に `traceary timeline` セクションを追加。トップレベル README には「直近の動きを確認する」セクションと tail / timeline の使用例を追加

### 変更
- `traceary tail`, `traceary list`, テキストモードの `traceary search` のデフォルト出力を、約 100 カラムに収まる 1 行コンパクト形式 (`HH:MM:SS  kind  sess=<先頭8文字>  ws=<basename>  message`、現地時刻) に変更。`--wide` で従来の 7 カラム tab 区切りを復元でき、`--wide --utc` を組み合わせると v0.6.1 以前の出力をバイト単位で再現
- `traceary timeline` のブロックヘッダに `total events:` ラベルを追加

### 修正
- `traceary timeline` が workspace 空の legacy 行を breakdown や JSON `workspaces` 配列に漏らさないように修正
- `traceary timeline` で whitespace-only な `compact_summary` / `prompt` body が同一ブロック内の後続有効サマリ候補を上書きしていた問題を修正

### 対象イシュー
- #538 compact tail output with local TZ
- #539 timeline activity summary with per-workspace breakdown
- #540 add README examples for tail and timeline workflows
- #541 compact list and search output with local TZ parity

## [v0.6.0] - 2026-04-14

アーキテクチャ整合性と runtime entrypoint の整理を中心に進めたリリースです。

### 追加
- 4 層境界、runtime entrypoint の原則、`scripts/` の役割を明文化した software architecture guide
- session boundary / command audit / prompt capture / compact-summary capture を Go 側で受ける `traceary hook ...` サブコマンド
- Codex 向けの user-facing entrypoint である `traceary integration codex install` / `uninstall`
- maintainer 向け Python helper を `go run ./cmd/repo-tooling ...` へ移すための移行ガイド

### 変更
- packaged hook の生成先を、embedded な runtime shell script ではなく Go runtime entrypoint へ切り替えた
- repository 全体の Optional API を規約どおり `Some` / `None` / `Value` ベースへ移行し、旧 API は互換 alias として残した
- 代表的なテスト群で inline assertion と `cmp.Diff` を優先する形へ寄せた

### 修正
- hook runtime state の後始末を best-effort のまま安全側に寄せ、duplicate end marker や wrapper 経由の parent state をより堅牢に処理するよう改善した
- managed hook の判定、merge、Codex plugin の install/uninstall が、custom wrapper path や unrelated custom hook を壊さないよう修正した

### 対象イシュー
- #459 Optional[T] API の規約差分整理
- #506 software architecture 原則と runtime boundary の文書化
- #507 hook runtime logic の Go サブコマンド化
- #508 embedded runtime shell asset からの packaged hooks 移行
- #509 user-facing / maintainer workflow に残る Python 依存の整理
- #522 Codex 向け Python install helper の Go entrypoint 化
- #523 maintainer 向け Python helper の Go repo tooling への移行
- #525 Optional[T] の convention API への移行
- #527 shared Go testing convention に沿ったテスト整理

## [v0.5.2] - 2026-04-14

documentation の正確性、導線、GoDoc の磨き込みをまとめたリリースです。

### 追加
- durable memory の考え方と運用フローをまとめた `docs/memory/` の英日ガイド

### 変更
- storage / interactive guide を更新し、実際に出荷している `tail` / `handoff` / durable memory の挙動と一致させた
- public docs と operator 向け CLI help の `workspace` 用語をそろえた
- README / docs index の導線を、3 層モデル、lifecycle、hook contract、durable memory を中心に再構成した
- release/support guide を、現在の maintainer review flow と release automation に合わせて更新した
- `go doc` から層境界と compatibility surface を追いやすいように package/interface comment を厚くした

### 対象イシュー
- #500 実装済み挙動に合わせた storage / interactive docs の更新
- #501 docs と CLI help に残る workspace 用語の整理
- #502 docs 導線の改善と durable memory concept guide の追加
- #503 現在の maintainer workflow に合わせた release/support docs の更新
- #504 architecture discovery のための GoDoc package/interface comments 強化

## [v0.5.1] - 2026-04-14

read-side の使い勝手改善と documentation follow-up のリリースです。

### 追加
- 新規イベントを追跡表示する `traceary tail` コマンド (NDJSON 出力対応)
- 各リリースタグの changelog カバレッジをリリース前に強制する CI ジョブ

### 変更
- README を 3 層 memory model と host capability マトリクスを軸に再構成
- v0.2.2 〜 v0.4.0 の changelog エントリを補完

### 修正
- `traceary tail` follow mode の各 poll window を SQLite 単一 read snapshot の中でスキャンするよう変更。並行書き込み下で OFFSET ページングがイベントを silently に取りこぼすデータ欠落バグを修正
- durable memory extraction が caller 指定 redaction パターンで正規化した後のキーで既存 fact を dedupe するようになり、extra redact pattern をローテーションしても重複候補が発生しなくなった
- artifact-ref extraction を拡張し、dotted path や末尾句読点をカバーしつつ slash-prose の誤検出を除外

### 対象イシュー
- #473 memory candidate 用の artifact-ref extraction 拡張
- #474 redaction パターン変更後の extracted memory dedupe
- #477 v0.2.2 〜 v0.4.0 の changelog 補完
- #478 memory model と host capability を軸にした README 再構成
- #481 Traceary event stream の live tailing
- #483 CI とリリース準備での changelog coverage 強制
- #489 並行書き込み時の tail ページング取りこぼし修正
- #490 redaction パターン正規化を検証する dedupe テスト強化
- #491 tail 境界 dedupe と From 包含契約の固定

## [v0.5.0] - 2026-04-13

Durable memory と context-aware workflow を導入するリリースです。

### 追加
- typed scope / evidence ref / artifact ref / lifecycle を備えた first-class durable memory ドメインモデル
- durable memory の SQLite 永続化と query サポート
- durable memory 用 CLI コマンド群（`remember` / `propose` / `accept` / `reject` / `supersede` / `expire` / `list` / `search` / `show` / `extract`）
- `traceary handoff` / `traceary session handoff` / `traceary compact-summary` で共有する `ContextUsecase` ベースの structured handoff/context assembly
- MCP durable memory tools と memory-aware context retrieval
- session summary / compact summary / note・review・prompt signal からの candidate extraction

### 変更
- protected `main` 上の Homebrew maintenance PR 経路で、release workflow が GitHub App token を使うよう変更
- integration manifest と package metadata を `0.5.0` 系列へ更新

### 含まれるイシュー
- #457 Homebrew release PR を GitHub App token 経由に変更
- #453 audit log / working memory / durable memory の 3 層モデル定義
- #460 Memory aggregate と typed memory value object の導入
- #461 durable memory の SQLite 永続化と query サポート
- #462 manual memory lifecycle usecase と CLI コマンドの追加
- #463 ContextUsecase 導入と handoff/context 意味論の統一
- #464 MCP durable memory tools と memory-aware retrieval の追加
- #465 session / compact summary からの memory candidate extraction

## [v0.4.0] - 2026-04-12

timeline / prompt capture とアーキテクチャ堅牢化のリリースです。

### 追加
- `compact_summary` / `prompt` signal 向け EventKind 拡張と、`traceary log` / MCP `add_log` の `--kind` 対応
- `PostCompact` と `UserPromptSubmit` の generated hook、persisted compact-summary / prompt event の記録
- workspace 単位の活動観測に使える `traceary timeline` と timeline block query
- 拡張された hook surface に対応する lifecycle / privacy ドキュメント

### 修正
- session boundary 永続化、duplicate session 処理、compact/prompt 時の agent 解決をより防御的に改善
- hook の install/read path で危険な symlink traversal を拒否
- `--db-path` / `TRACEARY_DB_PATH` を全 subcommand で一貫して尊重
- interface 統合時に落ちていた query / input validation を復元

### 変更
- presentation / usecase / queryservice / sqlite wiring を multi-method interface と aggregate ごとの datasource 構成へ統合
- repository / type の責務を `domain/` / `application/types` 側へ寄せ、`domain/port` を削除
- CLI / MCP の JSON/output struct、DTO、Optional 伝搬を整理

## [v0.3.0] - 2026-04-11

workspace rename と consolidated-usecase アーキテクチャのリリースです。

### 追加
- 新しい application-layer query surface を支える `Client` / `Workspace` value object と filter criteria DTO
- Event / Session / Store の consolidated usecase interface と service-factory ベースの composition path
- 次のアーキテクチャ段階に必要な repository interface と session label サポート

### 変更
- hooks / CLI / docs / storage-facing API 全体で repo / work-context の概念を `workspace` へ改名
- datasource 構築時の DB path 注入へ移行し、presentation / MCP wiring を consolidated usecase ベースへ移行
- release checklist / dependabot / pinned actions / release-drafter split など、リリース運用まわりも更新

### 修正
- MCP session handoff が `session_id` を正しく引き継ぐよう修正
- workspace rename 後に残っていた `repo` 参照と generated plugin hook drift を除去
- release automation と review follow-up を tag 前に反映

## [v0.2.5] - 2026-04-11

session lifecycle と queryservice cleanup のリリースです。

### 追加
- `traceary session tree --json`
- session list 日付 filter 用の `--since` / `--until` alias
- `TRACEARY_PARENT_SESSION_ID` 経由の parent-session 伝搬

### 修正
- handoff / compact-summary が要求された session filter を session lookup に正しく渡すよう修正
- session end、duplicate session start、stale-session GC、invalid parent-session 入力時の扱いをより厳密に改善
- doctor のバージョン比較で build metadata を除去してから判定

### 変更
- stale session close を専用 usecase に抽出
- queryservice consumer interface を `domain/port` へ移動
- 残っていた inline SQL を embedded `.sql` に抽出

## [v0.2.4] - 2026-04-11

MCP audit enrich の patch リリースです。

### 追加
- `tool_input` が空のとき、MCP audit payload が `tool_name` に fallback

### 修正
- `traceary doctor` が Claude plugin install を正しい hook source として認識
- すでに終了済み session を終わらせたとき、黙殺ではなく warning を出すよう改善

### 変更
- 新しい patch release 運用に合わせて release/version-bump automation を更新

## [v0.2.3] - 2026-04-11

`v0.2.2` 向け review-fix patch リリースです。

### 修正
- `v0.2.2` 系列に対する review follow-up を反映

### 変更
- Homebrew formula metadata を `v0.2.2` リリース状態へ更新

## [v0.2.2] - 2026-04-11

query surface の使い勝手を高める patch リリースです。

### 追加
- `traceary list --from/--to`
- `traceary session list --client`
- client / agent / workspace / session / kind に対応した `list_events` MCP filter
- `traceary backup create` の positional argument 対応

### 修正
- `traceary show` が command-audit event の `exit_code` を表示
- `traceary search --failures` を有効な structured search constraint として扱うよう修正
- `traceary list --kind audit` が command-audit event を正しく解決
- CLI date parsing と session-list date-range validation を一貫化し、逆転範囲も拒否

## [v0.2.1] - 2026-04-11

v0.2.0 で残したスコープの補完リリースです。

### 追加
- `traceary session gc` コマンド（stale セッションの自動終了、`--dry-run` 対応）
- `session_handoff` MCP ツール
- `traceary search --failures` フラグ
- compact-summary テスト、golden file テスト
- hook 共通関数の集約

### 変更
- search_events SQL の go:embed 外出し
- goreleaser の formula 生成修正（`skip_upload: true`）
- release workflow に Homebrew PR の auto-merge 追加

## [v0.2.0] - 2026-04-11

コンテキスト保全と本番運用対応のリリースです。

### 追加
- compact/clear 後の自動コンテキスト保全（PostCompact + SessionStart hooks）
- `traceary compact-summary` コマンド（LLM不要のコンテキストポインタ生成）
- `traceary session handoff` コマンド（簡潔なセッション状態サマリー）
- `traceary session tree` コマンド（親子セッション階層の可視化）
- `traceary list --failures` フラグ（失敗コマンドのフィルタ表示）
- `exit_code` カラム追加（マイグレーション 000005）
- `traceary doctor` のバージョンチェック
- Hook contract ドキュメント（Claude/Codex/Gemini の能力ティア定義）
- 統合 contract テスト、マイグレーション回帰テスト

### 変更
- Gemini CLI の AfterTool を全ツール対応に拡張
- 24h 超の active セッションを stale として表示
- README を CLI ファーストのインストールフローに再構成
- Makefile を英語化 + ターゲット追加
- テスト名を全て日本語から英語に移行
- リポジトリインターフェースを `domain/port` に移動
- `list_sessions` の SQL を go:embed ファイルに外出し

### 含まれるイシュー
#236-#254（20件、#255 は合理的にクローズ）

## [v0.1.19] - 2026-04-10

この release では、CLI の可視性を高め、redaction を黙って弱める config 異常を見えるようにし、hook asset の重複管理を解消しました。

### 追加
- `traceary doctor` が `config.json` の状態を missing / loaded / unreadable / invalid で判別して表示
- 壊れた config により追加 redaction パターンが無効化されるとき、CLI / MCP の config 読み込みで警告を表示
- hook script の改行正規化と required flag セットアップ挙動の回帰テスト

### 修正
- `traceary session list` の text / JSON 出力で `label` / `summary` / `parent_session_id` を一貫して表示
- `traceary session label` と `session list` の拡張メタデータを CLI docs / top-level docs に反映
- セッションメタデータの表形式出力で tab / newline を正規化し、ターミナル表示崩れを防止
- package 化された hook script の改行を install 前に LF へ正規化し、Windows checkout 時の `/bin/bash\r` shebang 退行を防止

### 変更
- packaged hook asset を重複した文字列リテラルではなく、canonical な `scripts/hooks/*.sh` から生成するよう変更
- 残っていた Cobra required flag セットアップ時の panic を、required flag の挙動を維持したまま graceful error に置換
- 統合マニフェストのバージョンを `0.1.19` に更新

### 含まれるイシュー
- #219 CLI 出力と docs でセッションメタデータを一貫表示
- #220 config 読み込み失敗をオペレーターに可視化
- #221 hook script を packaging / test 共通の単一ソースに統一
- #222 残る CLI setup panic を graceful error に置換

## [v0.1.18] - 2026-04-10

セッションメタデータの充実とデータ品質の向上を行いました。

### 追加
- `sessions` テーブル新設 + 既存 events からのバックフィルマイグレーション
- `traceary session label <text> --session-id <id>` コマンド — セッションにラベルを付与
- `session list --label` フィルタ
- `traceary session end --summary` フラグ — セッション終了時にサマリーを記録
- `traceary session start --parent-session-id` フラグ — サブエージェントの親子関係を記録
- Claude Code hooks で MCP ツール呼び出し（`mcp__.*`）を記録
- Gemini CLI ワンコマンドインストールスクリプト

### 修正
- audit hooks でセッション開始時の repo を永続化し、CWD ベースの repo drift を防止
- MCP ツール呼び出し時に `tool_name` へ fallback するよう audit スクリプトを改善
- 日付バリデーションを queryservice 層に集約（infra 層の冗長なバリデーションを除去）
- doctor 設定チェックの `localizef` 引数過剰を修正

### 変更
- `session list` クエリを sessions テーブル主体に書き換え（events JOIN で集計）
- `SessionSummary` DTO に `label`/`summary`/`parent_session_id` を追加
- 統合マニフェストのバージョンを `0.1.18` に更新

### 含まれるイシュー
- #196 日付バリデーションの queryservice 層集約
- #200 hooks による MCP ツール呼び出し記録
- #201 セッションにラベル/タスク名を付与
- #202 セッション間の親子関係を記録
- #203 repo フィールドの正規化
- #204 セッション終了時にサマリーを記録
- #206 セッションメタデータモデルの導入
- #207 Gemini CLI インストール体験の改善

## [v0.1.17] - 2026-04-09

マルチエージェントワークフローの改善と CLI の使い勝手向上を行いました。

### 追加
- `traceary session list` コマンド — セッションごとの集約情報（ステータス、所要時間、イベント/コマンド数、エージェント内訳）を表示
- Claude Code のサブエージェント識別 — hooks が payload の `agent_type` を読み取り、サブエージェント内実行時に階層的なエージェント名（例: `claude/Explore`）を記録
- `session list` の `--from`/`--to` 日付フィルタ（YYYY-MM-DD バリデーション付き）

### 修正
- `list`/`search` のテーブル出力で MESSAGE カラムを 80 文字に切り詰め、改行を正規化 — 長いコマンドボディによるターミナル表示崩れを防止
- DB 初期化時の `chmod(0600)` エラーを best-effort に変更 — read-only ファイルシステムや他ユーザー所有の DB でも読み取り系コマンドが動作

### 変更
- CLAUDE.md / AGENTS.md / GEMINI.md に「1 issue = 1 branch = 1 PR（例外なし）」ルールを追加
- 統合マニフェストのバージョンを `0.1.17` に更新

### 含まれるイシュー
- #185 list/search 出力の MESSAGE カラム切り詰め
- #186 セッションサマリーコマンド (`session list`) の追加
- #187 Claude Code のサブエージェント識別対応
- #188 read-only ファイルシステムでの読み取りコマンド安全化
- #194 1-issue-1-PR ルールのガードレール追加

## [v0.1.16] - 2026-04-09

この release では、コード品質の改善、ユーザー設定可能な監査リダクションパターンの追加、CLI / MCP サーバー全体での debug レベル診断の充実を行いました。

### Added
- `~/.config/traceary/config.json` による監査リダクションパターンのユーザー設定 — 追加の正規表現パターンが CLI（`traceary audit`）と MCP サーバー（`add_audit`）の両方で組み込みルールの後に適用される
- `infrastructure/sqlite/` 全体で、抑制されていたクリーンアップエラーの debug レベルログ出力
- セッションおよびリポジトリコンテキスト解決の各フォールバック段階での debug レベルログ出力
- AI エージェントの動作統一のための `CLAUDE.md`、`AGENTS.md`、`GEMINI.md` プロジェクト規約ファイル
- `LoadConfig`、`compileExtraRedactPatterns`、`setupLogger` のテスト追加

### Fixed
- `init()` 内の `log.Fatalf` を `run()` からの graceful error return に置換 — 不正な `LOG_LEVEL` でスタックトレースではなくクリーンなエラーメッセージを出力
- MCP サーバーがリクエストごとではなく起動時に一度だけ config を読み込むよう修正

### Changed
- エージェント設定ファイルにイシュークローズポリシーを追加（実装 PR はサブイシューのみクローズ、親イシューはリリース PR でクローズ）
- AI エージェント設定ファイルを docs i18n チェックから除外
- 環境リファレンスドキュメントに config.json と追加リダクションパターンの説明を追記
- release 向け integration manifest version を `0.1.16` に更新

### Included issues
- #170 Replace panic calls in CLI initialization with graceful errors
- #171 Make audit redaction patterns user-configurable
- #172 Add debug logging for suppressed cleanup errors
- #173 Clarify error propagation in session resolution logic

## [v0.1.15] - 2026-04-09

この release では、`v0.1.14` の dogfood で残っていた follow-up を閉じ、ローカル専用 Git repository の扱いと `traceary doctor` の first-run 表示を実用的に整えました。

### Fixed
- `remote.origin.url` が無いローカル専用 Git repository でも、Git worktree ルートへ fallback するようにし、`traceary log` / `traceary audit` が active session を再利用できるようにした
- packaged hook script でも同じ fallback を使うようにし、Claude / Codex / Gemini integration と CLI の挙動をそろえた
- `traceary doctor` が host config 未作成などの first-run 状態を generic failure ではなく `warn` として返すようにした
- setup ガイダンスを妨げる hook script materialize 問題は、必ずしも壊れた install を意味しないため、より明確な `warn` メッセージで出すようにした

### Changed
- root README と CLI / hooks / environment docs に、local-only Git worktree fallback と `traceary doctor` の `warn` / `fail` の意味を追記した
- release 向け integration manifest version を `0.1.15` に更新した
- release guide の固定 tag 例を `v0.1.15` に更新した

### Included issues
- #165 Make doctor clearer on first-run integration states
- #166 Improve work-context detection for local-only git repositories

## [v0.1.14] - 2026-04-09

この release では、`v0.1.13` 以降に main へ入っていた integration / runtime 修正と、それを公開するための release metadata 整備をまとめて収録しています。

### Fixed
- 共通 `SessionEnd` hook を冪等化し、Gemini が session-end hook を重複で呼んでも `session_ended` を 1 回だけ記録するようにした
- Codex の local install helper が active plugin cache の配置、`codex_hooks` の有効化、`~/.codex/hooks.json` への Traceary hook マージまで行うよう修正した
- Codex の uninstall helper が `config.toml` 内の nested plugin subtable までまとめて消すよう修正した
- GoReleaser が生成する Homebrew formula の test を `traceary --version` に修正した

### Changed
- root README と host integration docs を、手動 CLI より plugin / extension 導入を先に案内する構成へ整理した
- release 向け integration manifest version を `0.1.14` に更新した
- 抜けていた `v0.1.12` / `v0.1.13` の changelog を補完し、release guide の古い固定 tag 例を解消した

### Included issues
- #159 Codex local install does not activate the Traceary plugin runtime
- #160 Gemini extension records duplicate `session_ended` events
- #161 Root README should prioritize plugin and extension install flows
- #163 Align release metadata with the current release line
- #164 Use --version in the generated Homebrew formula test

## [v0.1.13] - 2026-04-09

### Added
- `traceary log`, `traceary audit`, `traceary session {start,end,latest,active}` に `--json` を追加
- `traceary list` に `--kind`, `--client`, `--agent`, `--session-id`, `--repo` の構造化 filter を追加

### Changed
- `traceary session latest` を、同一 session context 内で最新の lifecycle boundary を優先する意味に再定義した
- manual command の default / JSON 出力 / hooks guidance を CLI help と docs で分かりやすく整理した

### Fixed
- 同じ session が複数回 start された場合でも、最新の `session_started` を優先するよう修正
- 同じ `session_id` を別 repo / agent が再利用している場合、他 context の lifecycle boundary を拾わないよう修正
- cross-context の latest-session / active-session lookup に対する regression coverage を追加

### Included issues
- #146 dogfood ergonomics follow-up
- #147 fix session latest semantics for ended sessions
- #148 align machine-readable output for mutating and session helper commands
- #149 improve `traceary audit` ergonomics
- #150 add structured filters to `traceary list`
- #151 surface environment variables and defaults in CLI help
- #152 improve `hooks print` discoverability
- #153 clarify and standardize manual CLI defaults

## [v0.1.12] - 2026-04-09

### Added
- Claude Code / Codex / Gemini CLI 向けの共通 native integration contract
- Traceary の MCP / hooks / commands / skill surface を含む Claude Code plugin package
- Traceary の MCP / hooks / commands / skill surface を含む Codex plugin package
- Traceary の MCP / hooks / commands / skill surface を含む Gemini CLI extension package
- integration validation / packaging coverage と install / update / uninstall / smoke-test guidance

### Included issues
- #140 native agent integrations
- #141 define the shared integration contract
- #142 publish a Claude Code plugin
- #143 publish a Codex plugin
- #144 publish a Gemini CLI extension
- #145 add install/update/uninstall/doctor guidance and smoke tests

## [v0.1.11] - 2026-04-09

### Added
- README やリリース画面で使える最小限の Traceary マーク

### Changed
- トップレベル README を短い導入ページに整理し、詳細な導線を docs 索引へ集約
- `docs/README.md` / `docs/README.ja.md` を詳細ドキュメントの中心として再構成
- README / CONTRIBUTING / 主要ガイドの日本語表現を見直し、より自然な文体に調整
- 脆弱性の連絡先を `CONTRIBUTING.md` / `CONTRIBUTING.ja.md` に集約し、独立した `SECURITY.md` / `SECURITY.ja.md` を廃止

### Included issues
- #133 public surface polish
- #134 rewrite Japanese docs into natural Japanese
- #135 simplify README and reduce link sprawl
- #137 reorganize docs landing pages and cross-links
- #138 reassess and minimize the security-policy footprint
- #139 add a minimal visual identity

## [v0.1.10] - 2026-04-09

### Fixed
- GoReleaser の Homebrew 設定が生成された archive ID を参照するよう修正し、tagged release で archive と tap formula を再び正常に公開できるようにした

## [v0.1.9] - 2026-04-09

### Added
- `--yes` 付きの安全な backup restore フロー
- mutating command 向けの script-friendly な `--id-only`
- `traceary audit` の named flags (`--command`, `--input`, `--output`)
- CLI / environment / storage / operations / interactive の専用 docs
- GoReleaser formula automation による Homebrew 配布導線
- recent events parity のための read-only MCP tool `list_events`
- Bash / Zsh / Fish / PowerShell 向け `traceary completion`

### Changed
- onboarding と hooks docs は guided setup と failure-mode check をより早く辿れるよう改善
- `traceary log` / `traceary audit` は、まず解決済み repo / work context に対する最新 non-stale active session を再利用し、見つからない場合だけ `default` に fallback するよう変更
- 公開向け README に CI / release badge と、privacy / no-telemetry / support posture を追加
- hooks / storage / operations docs で runtime assumption をより明示的に文書化

### Included issues
- #106 onboarding and daily-use ergonomics
- #107 safer backup restore flow
- #108 script-friendly mutating command output
- #109 named audit flags
- #110 CLI / env reference docs
- #111 onboarding / first-run docs
- #112 Homebrew distribution flow
- #113 guided setup for supported clients
- #114 storage model / schema / gc docs
- #115 active session defaults for manual log / audit
- #116 hook edge cases and failure-mode docs
- #117 MCP read workflow parity
- #118 public OSS trust and polish
- #119 concurrency / hook-state assumptions
- #120 interactive inspection ergonomics

## [v0.1.8] - 2026-04-08

### Added
- DB と hooks 設定を診断する `traceary doctor` / `traceary status`
- 公開向け `SECURITY.md` / `SECURITY.ja.md`
- `traceary backup create` / `traceary backup restore`
- `docs/backup/` 配下のバックアップ / マシン移行ガイド
- MCP の session lifecycle tools: `start_session`, `end_session`, `latest_session`, `active_session`

### Changed
- `hooks install` は既存の対応 client config に対して、既定で Traceary 管理下 hook を merge するよう改善
- portable hook scripts は runtime で `python3` を不要化
- `traceary audit` は common な secret っぽい値を保存前に伏せ字化し、CLI / MCP 出力で redaction を通知するよう変更
- 公開向け README / hooks / MCP 文書で command surface と platform support の説明を整合
- `traceary list` / `traceary search` は `--offset` による安定した pagination をサポート

### Included issues
- #88 operational safety and public usability
- #89 safe hooks config merge
- #90 doctor / status diagnostics
- #91 audit secret persistence hardening
- #92 public security policy
- #93 README / platform support alignment
- #94 list / search pagination
- #95 MCP session ergonomics
- #96 backup / export / import story
- #97 reduce hook runtime dependency friction

## [v0.1.7] - 2026-04-08

### Added
- MIT の `LICENSE` を追加
- 公開向け `CONTRIBUTING.md` / `CONTRIBUTING.ja.md` を追加
- `docs/mcp/` に公開向け MCP integration ガイドを追加

### Changed
- `traceary session end` で flag を省略した場合、対応する `session_started` から `client` / `agent` / `repo` を継承するように変更
- 公開向け install / release 導線と GitHub Actions の release 自動化を追加
- CLI の operator-facing message は既定で英語とし、日本語は `TRACEARY_LANG=ja` で opt-in に変更
- hooks install は既定で source checkout 外の portable script を materialize するように変更

### Included issues
- #72 public release readiness
- #73 project license の追加
- #74 session end の attribution 継承
- #75 公開向け CLI 英語化
- #76 公開 install / release distribution flow
- #77 source checkout 非依存の hooks install
- #78 CONTRIBUTING guide の追加
- #79 公開向け MCP server integration 文書

## [v0.1.6] - 2026-04-08

### Changed
- `traceary init` が「任意の明示 bootstrap」であることを help / docs で明確化
- `traceary session end` が session ID ではなく記録した event ID を返すように変更
- `hooks --client` が `claude-code`, `codex-cli`, `gemini-cli` を alias として受け付けるように改善
- Cobra 由来の positional-argument エラーを日本語化

### Included issues
- #60 `traceary init` の役割と暗黙 DB 作成の整理
- #61 `traceary session end` の出力契約整理
- #62 `hooks print --client` の discoverability 改善
- #63 CLI 引数エラーの日本語化

## [v0.1.5] - 2026-04-08

### Changed
- `search --kind` の discoverability を改善
- すべての CLI コマンドで `TRACEARY_DB_PATH` をサポート
- CLI 失敗時の stderr を plain `Error: ...` に統一

### Included issues
- #53 `search --kind` の discoverability 改善
- #54 `TRACEARY_DB_PATH` サポート
- #55 plain CLI error output

## [v0.1.4] - 2026-04-08

### Added
- README / README.ja.md に Quick Start
- `traceary hooks install`
- `traceary context` / `traceary handoff`

### Changed
- `search` に構造化フィルタを追加
- active session の stale 判定を追加
- audit truncation を設定可能に改善

### Included issues
- #40 Quick Start
- #41 hooks install
- #42 structured search filters
- #43 context handoff
- #44 stale session handling
- #45 audit truncation configuration

## [v0.1.3] - 2026-04-08

### Fixed
- `session latest` / `session active` の no rows エラー二重化を解消
- session lookup の not-found 判定を sentinel error ベースに整理

### Included issues
- #37 `session latest/active` の no rows エラー修正

## [v0.1.2] - 2026-04-08

### Added
- `traceary list`, `traceary search`, `traceary show` に `--json`
- `traceary session active`

### Changed
- `session latest` の no-rows 判定を修正
- `RootCLI` の依存注入を `RootCLIOptions` に整理

### Included issues
- #28 `session latest` の no rows 判定修正
- #29 主要読み取りコマンドの JSON 出力
- #30 active session 取得導線
- #31 command audit output 検索の再確認
- #32 `RootCLIOptions` による依存注入整理

## [v0.1.1] - 2026-04-08

### Added
- `traceary show <event-id>`
- `traceary session latest`
- `traceary hooks print --client <...>`

### Changed
- hooks 設定例の出力が CLI から直接行えるようになり、dogfood の手順を短縮
- `hooks print` の既定 binary 解決を安定した `traceary` コマンド名に修正

### Included issues
- #19 dogfood usability improvements
- #20 `traceary show <event-id>`
- #21 `traceary session latest`
- #22 `traceary hooks print --client`
- #26 `hooks print` の follow-up 修正

## [v0.1] - 2026-04-07

### Added
- SQLite ベースの local store
- `traceary init`, `log`, `audit`, `list`, `search`, `session start/end`, `gc`
- MCP server (`add_log`, `add_audit`, `search`, `get_context`)
- Claude Code / Codex CLI / Gemini CLI 向け hooks integration

### Included issues
- #11 bootstrap CLI and SQLite store
- #12 log / list
- #13 session start / end
- #14 audit log
- #15 gc / retention
- #16 search / work context
- #17 MCP server
- #18 hooks integration

[v0.1]: https://github.com/duck8823/traceary/releases/tag/v0.1
[v0.1.1]: https://github.com/duck8823/traceary/releases/tag/v0.1.1
[v0.1.2]: https://github.com/duck8823/traceary/releases/tag/v0.1.2
[v0.1.3]: https://github.com/duck8823/traceary/releases/tag/v0.1.3
[v0.1.4]: https://github.com/duck8823/traceary/releases/tag/v0.1.4
[v0.1.5]: https://github.com/duck8823/traceary/releases/tag/v0.1.5
[v0.1.6]: https://github.com/duck8823/traceary/releases/tag/v0.1.6
[v0.1.7]: https://github.com/duck8823/traceary/releases/tag/v0.1.7
[v0.1.8]: https://github.com/duck8823/traceary/releases/tag/v0.1.8
[v0.1.9]: https://github.com/duck8823/traceary/releases/tag/v0.1.9

[v0.1.10]: https://github.com/duck8823/traceary/releases/tag/v0.1.10
[v0.1.11]: https://github.com/duck8823/traceary/releases/tag/v0.1.11
[v0.1.12]: https://github.com/duck8823/traceary/releases/tag/v0.1.12
[v0.1.13]: https://github.com/duck8823/traceary/releases/tag/v0.1.13
[v0.1.14]: https://github.com/duck8823/traceary/releases/tag/v0.1.14
