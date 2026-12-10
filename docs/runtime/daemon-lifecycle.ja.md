# Daemon の明示終了と中断履歴

[English](./daemon-lifecycle.md)

この文書は実装済みの shutdown SDK/CLI、更新 handoff、default-off opt-in descriptor、継続性 fence を説明します。保守者は2026-11-05に安全な実装と物理/native認定の分離を明示承認しました。実機 lifecycle 認定は [#2494](https://github.com/duck8823/traceary/issues/2494)、最終 installed-AI 統合認定は [#2498](https://github.com/duck8823/traceary/issues/2498) に未完了として保持します。実装の統合をリリース・実 AI 全般の復旧認定と扱いません。

## detach と shutdown の違い

出力 reader や window を閉じる操作は detach だけです。所有 PTY を閉じたり agent を終了したりしません。完全終了は別の preview/confirm 操作です。PTY master を閉じると **SIGHUP、制御 terminal の喪失、agent 終了、作業喪失**が起き得ます。master close は child/descendant の終了証明ではありません。実際の owned Wait と受理済み coordinator の照合が完了するまで daemon は lease と管理 endpoint を保持します。HUP を無視する child があれば draining が続きます。利用できる停止操作は別途明示する元 process group への `runtime stop` だけです。自動 TERM/KILL escalation、orphan sweep、adoption、入力再送、session 自動再開はありません。

master は daemon 自身が所有します。恒久仕様である安全な同 native session の明示再開に、別 PTY holder は必須ではありません。旧 PTY/process の復元は保証しません。

## 正確な全 roster を preview する

[managed launch](./managed-launch.ja.md) の手順で private runtime を登録します。以下の `<...>` は返された値に置き換えます。`/absolute/private/runtime` は placeholder であり、インストール先の指定ではありません。

```sh
traceary daemon status --runtime-dir /absolute/private/runtime --json
traceary daemon shutdown preview --runtime-dir /absolute/private/runtime --epoch <epoch>
```

preview は native effect を起こさず、新規 launch も止めません。CLI は有界な全 page を取得し、全 roster の件数と digest を検証してから JSON を表示します。行には selection/state/publication uncertainty だけを含め、terminal bytes、command、環境変数、保存 PID は含めません。実際の active ownership は最大 256 件です。終了後の publication uncertainty が残るため、preview は launch record 上限の 1,024 件まで扱います。これは追加の native 制御権ではありません。pending launch/control/exit-publication があれば confirm を拒否できます。

元の **8 個すべて**の binding 値を保持してください。digest/ID は相関値であり、人間が読んだ・承認したことの暗号学的証明ではありません。launch、control の受理・完了、終了、publication の変更で旧 plan は stale になります。次 page の取得では plan を置換しませんが、新しい preview の作成では置換します。

## cancel、confirm、receipt

`cancel`、`confirm`、`receipt` には同じ binding flags を指定します。

```sh
traceary daemon shutdown cancel --runtime-dir /absolute/private/runtime \
  --epoch <epoch> --preview-id <preview-id> --revision <revision> \
  --roster-digest <digest> --total-runs <total-runs> \
  --pending-launches <pending-launches> --pending-controls <pending-controls> \
  --pending-reconciliations <pending-reconciliations>
```

cancel は confirm の受理前に元 preview を破棄するだけです。閉じた terminal を復元しません。confirm するときは `cancel` を `confirm` に置き換え、**`--acknowledge-work-loss`** を追加します。counter は canonical decimal（`00` でなく `0`）で指定します。任意 PID・filename・executable・signal は受け付けません。server は現在の epoch/revision/全 roster と pending work がゼロであることを再確認し、durable intent の後に native effect を行います。commit 後は新規 launch/input/resize を拒否します。生存 child には別途明示する guarded original-group Stop を利用できます。

`draining` は terminal close を示し、**daemon/process/descendant の終了を意味しません**。`pending`/`unknown` は delivery 成功や再試行許可ではありません。caller cancel、ACK の喪失・不正・矛盾、一部 close、永続化の不確定で `unknown` になります。daemon の終了処理と競合して最後の Stop ACK が失われる場合もあります。client/daemon は不確定な effect を自動再送しません。owner に接続できる間は元 binding の `receipt` を使い、終了後は read-only history を使います。

intent 予約の commit が不確定なら、新規 launch/input/resize を凍結し、master を閉じたり shutdown commit 済みと扱ったりしません。owner は元の read-only decision receipt と、別途明示する guarded Stop を維持します。空 roster でも lifecycle commit が不確定なら clean marker を記録せず、後から child が実際に終了しても不確定性を消去しません。単なる新規 launch の凍結では、明示承認した安全な shutdown の権限を取り消しません。

## offline history と上限

```sh
traceary daemon shutdown history --runtime-dir /absolute/private/runtime
```

history は既存 private metadata だけを開きます。daemon の起動、core store の作成・migration、PID adoption、native session 排他の検証、resume の許可は行いません。`clean` は daemon marker の publication だけを示します。後続 daemon が clean に終了しても、旧 unknown/orphaned の証拠は unknown のままです。元 launch/control outcome を exited/delivered に書き換えません。

`lifecycle.json` は owner-private・versioned で最大 16 MiB、共有 128 MiB envelope に含めます。shutdown intent は epoch を跨いで保持し、最大 **1,024 件**です。容量・storage・schema・ownership の問題では暗黙の pruning/repair をせず、新規 mutation を拒否します。read-only evidence を実行権限に変換しません。history の opt-in preference や deferred-update metadata は、host manager/updater がインストール済み・動作中である証拠ではありません。

## crash/restart と endpoint 所有権

`endpoints.json` は固定 2 socket だけの owner-private・versioned な receipt で、最大 4 KiB です。両 endpoint を組として mutation 前に検証し、再 bind と durable receipt publication を lifecycle epoch の記録・readiness より先に完了します。reclaim には実際の daemon 排他 lease、同じ物理 private root、現在 UID・単一 link の socket（`0600`、または bind と `chmod` の間の crash で残る umask 由来の権限。ただし probe のため owner が接続できる権限に限る）、期限付き Unix dial の `ECONNREFUSED`、unlink 直前の root/lease/stat 再検証が必要です。接続成功は active/busy であり cleanup 許可ではありません。稼働中 daemon は lease を保持しているため probe より前に拒否されます。socket 作成から receipt publication までのどの時点の crash でも（新しい socket を `0600` に絞る前を含む）、receipt に記述されない（または古い receipt しかない）socket が残りますが、同じ lease/stat/probe の証明で reclaim するため、手動削除なしで次回起動が回復します。owner の書き込み権限がない mode で残った socket は probe できないため拒否のままです。client は引き続き `0600` の socket にだけ接続し、process の umask は変更しません。receipt の破損・未知 version、foreign file、symlink、setuid/setgid/sticky bit、追加の hard link、その他の probe error では socket や lifecycle history を変更せず拒否します。

復旧するのは所有権を確認できた socket path だけです。旧 child の kill/adoption や session resume 許可は行いません。receipt は共有 private metadata 128 MiB 予算に含め、publication 失敗時は ready daemon を公開しません。悪意ある同一 UID との競合に対する完全分離は主張しません。

## 電源変化と因果的な観測の継続性

macOS では固定の kernel timestamp `kern.sleeptime`/`kern.waketime` だけを参照します。検証済みの組を 2 回読み取って完全一致を要求し、読み取り完了までの時間と時計の境界を確認します。組の変化、時計の逆行、参照不能・不整合、30 秒以上の watcher gap で旧 intake context を失効させます。参照できても sleep が進行中なら unknown です。1 秒周期の watcher で idle/in-flight evidence を失効させますが、intake と guarded projection read/commit でも直接再確認するため、poll 間の短い sleep で旧 stamp が現在有効と扱われることはありません。これらの参照は sleep の要求や host の電源設定変更を行いません。

明示的に構成した causal receiver には **enqueue 前**の opaque stamp を渡し、遅延した dequeue 時には付け替えません。queue overflow と consumer error では queued/in-flight scope を失効させ、stale item が新 stamp を取得することを防ぎます。native read が停止しても gate ごとに single-flight とし、caller の全待機を 250 ms に制限して process ownership lock を保持しません。遅れて返った read で失効済み scope を再開せず、daemon shutdown は中断不能な native read の終了を待ちません。gate revision と run ごとの native event revision は別の軸です。正常な poll が戻っただけでは native interaction の知識を復元せず、現在の完全な binding に対して新しく独立検証した event が必要です。

これは adapter contract であり host 認定ではありません。causal receiver は descriptor/host/version/worktree/run/generation/epoch/native event の因果関係を検証し、元 stamp で projection commit と現在の read の両方を guard する必要があります。非空 metadata や transport 受付はその検証ではありません。causal receiver を明示構成した場合はそれだけに配送し、power evidence が未対応でも history receiver に fallback しません。他 platform には現在認定済み power witness がありませんが、従来の history-only 配送は native freshness を主張せず維持します。通常の one-shot SDK socket の close は通信 gap と扱いません。入力・承認・停止・再開の権限を追加せず、これらの command から host 固有 native receiver を暗黙に有効化しません。

## 更新ポリシーの実装範囲

owner API は child の停止や通常の launch/control の凍結を行わず、継続的な更新延期を記録します。status は process 件数だけでなく、pending run/control/reconciliation/lifecycle/uncertainty の全阻害条件を含みます。target 変更と epoch 初期化を跨いで元の UTC 起算時刻と通知公開履歴を保持します。status 参照では通知を消費せず、対応済みの明示 attempt は busy・永続化失敗時にも attempt notice を返します。idle attempt の成功が返すのは正確な空 shutdown preview だけで、installer の競合実行許可ではありません。

別の foreground scheduler が 24 時間後の private metadata notice を永続公開し、native power polling を遅延させません。`notified_24h` は公開の重複抑止であり、**人間への表示や OS 通知の配送証明ではありません**。応答喪失後も overdue status を参照できます。lifecycle metadata coordinator は実際の owner join に含め、以前の shutdown preview を失効させます。不確定な commit では新規 effect と clean marker を拒否します。binary updater は実行しません。ローカル opt-in descriptor は後述し、実機/native 検証は別の認定 Issue に未完了として残します。

owner 側の update handoff は shutdown coordinator を再利用しますが、正確な**空** digest/roster、pending counter がゼロ、対象 target の一致、明示的な daemon exit の確認を構造的に要求します。新規 work で preview は stale になり、生存 PTY を閉じることはできません。既存の private envelope 内で元 shutdown intent の確定と対応する延期情報の退役を原子的に行い、その後に coordinator を join します。失敗時は software 更新成功と扱わず不確定性を保持します。同 ticket の join は元の purpose と target の両方の一致が必要です。closed terminal がゼロの `draining` receipt でも、OS 終了・更新の適用・旧 session 排他の証明ではありません。通常の confirmed shutdown は登録済みの最後の応答書き込みを有界に待ち、accept/attach loop は待ちません。通信喪失は引き続き unknown であり、再送許可ではありません。

## 明示的な update CLI

```sh
traceary daemon update status --runtime-dir /absolute/private/runtime --epoch <epoch>
traceary daemon update attempt --runtime-dir /absolute/private/runtime --epoch <epoch> \
  --target-version <version> --target-protocol <canonical-number>
```

status は通知を消費しません。attempt は notice と現在 owner の metadata を出力し、更新成功とは扱いません。active/pending/uncertain work があれば `deferred`、quiescent なら `quiescent_snapshot_not_permission` と正確な空 `preview` を返します。対応済みの拒否でも notice を出力して error を返す場合があります。永続化の可能性がある応答喪失・不正・mixed/queued・不一致は `unknown` とし、自動再試行しません。再送せず status を確認してください。正常な poll や notice は native 入力・承認・session resume の権限ではありません。

空 handoff は `daemon update handoff` に両 target flags、shutdown 節の**元 preview の 8 flags すべて**、**`--acknowledge-daemon-exit`** を指定します。ゼロ/pending count と digest の完全一致が必要です。`--acknowledge-work-loss` は update handoff の代用ではなく、非空 preview は必ず拒否します。CLI は `current_owner_metadata_only_not_installation` を表示し、updater 実行、core store 作成、daemon/agent の起動、launchd の導入、不確定 effect の自動再送を行いません。接続可能な間は元 shutdown receipt、終了後は既存 root の history を確認します。指定 version/protocol の適用成功は主張しません。

## 残る検証

実 CLI の shutdown/cancel/history、有限 agent fixture による crash/restart、read-only native power API 参照、合成した causal queue/wake test は実装検証であり、実 AI/native-session や物理 macOS sleep/wake の認定ではありません。socket の bind と `chmod` の間や endpoint receipt publication 前の crash を含め、daemon は crash 後に再起動できますが、foreign・unsafe・応答する socket は変更しません。許可済み環境での物理 macOS sleep/wake、host 固有 binding/reduction、更新延期・通知、正確な opt-in host descriptor、認定用の最終独立 review/native/full CI/wave gate は後続認定で引き続き必須です。実装統合にも独立 review・fresh CI/security・実装限定 wave を要求します。これらの command は host の login settings、launchd job、workstation sleep、配布を変更しません。

## ログイン時自動起動のローカル設定（インストールなし）

自動起動は既定で無効です。以下のコマンドは Daemon・エージェントの起動、core DB の参照、ログイン項目の検査、ジョブのインストール・削除、`launchctl` の実行を行いません。

```sh
traceary daemon autostart status --runtime-dir /absolute/private/runtime
traceary daemon autostart opt-in --runtime-dir /absolute/private/runtime --enabled=true
traceary daemon autostart descriptor --runtime-dir /absolute/private/runtime
traceary daemon autostart opt-in --runtime-dir /absolute/private/runtime --enabled=false
```

`opt-in` は false の場合も `--enabled` の明示が必要です。選択された所有者専用の runtime metadata root だけを作成できます。`status` と `descriptor` は既存 root が必要で、存在しない root は作成しません。status は `opt_in`、`installation_state: "unknown"`、`host_inspection: "not_performed"`、`starts_agents: false` を返します。無効化はローカル設定だけを変更し、別途インストールされたホストジョブを削除しません。

macOS の `descriptor` は事前の opt-in も必要で、エスケープ済み plist を標準出力へ出します。root は正規形の絶対パス・印字可能な UTF-8・所有者専用・物理同一性が不変で、runtime socket のパス長制限内でなければなりません。実行ファイルは現在実行中の実ファイルを正規化し、信頼できる所有者、安全なパーミッション、同一性・内容の安定性を検証します。descriptor は root 由来の固定 label、厳密に `[currentExecutable, daemon, serve, --runtime-dir, canonicalRoot]` の引数、`RunAtLoad=true` だけを持ち、環境変数・シェル・エージェント・再開・更新コマンドを含みません。他のプラットフォームでは descriptor 生成を明示的に拒否します。生成はインストールでも、その許可でもありません。返却前に実行ファイルと root を再検証しますが、その後のファイルシステム変更までは保証しません。ホストへのインストール・設定・配布は別途許可が必要で、これらのコマンドでは行いません。

## observation・native recovery との統合

lifecycle branch に現在の main の observation/recovery 実装を統合し、置き換えません。
launch/resume ticket が1件でもあれば、完了済み・明確に拒否済みの receipt を含めて、後から lifecycle に登録できません。
実行受付後に新しい startup marker を発行しません。
通常 launch と明示 native resume は lifecycle admission fence を共有します。
shutdown 準備中・確定後、lifecycle 起動中は新しい実行を拒否しますが、完了済み receipt は再送せず確認できます。
実 handle を保持した resume は durable な結果の確定まで、shutdown/update の正確な publication pending 件数に残します。
handle が移譲されていない曖昧な resume は既存の pending reservation を保持し、clean marker を生成しません。
busy/unknown は終了の証明ではありません。
lifecycle/recovery response は、known-refusal error の場合も互いの data family を拒否します。

単一の observation drainer は、main の owner-private unbound intake receipt と、任意 causal receiver の queue 前の元 continuity stamp を、それぞれの経路で保持します。
local receipt や healthy sample から native-current authority を作りません。
新しい ObserveBound 経路は有効化せず、将来認定される native-current の commit/read も同じ元 stamp を必要とします。
PTY lifecycle close は継続 reader と private Claude recovery metadata を維持し、その snapshot/cleanup は実 Wait 後に行います。
実機 sleep/wake はユーザーが後回しにした NOT_RUN のままで、合成統合検証を実機・native 認定や完了と扱いません。
