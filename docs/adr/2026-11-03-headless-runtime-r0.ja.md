# UIから独立したローカルruntime checkpoint（R0）

[English](2026-11-03-headless-runtime-r0.md)

- 状態：2026-11-03 の [#2473](https://github.com/duck8823/traceary/pull/2473) の maintainer による merge で**受入済み**。各 leaf の実装・認定 gate は維持する。
- 設計Issue：[#2471](https://github.com/duck8823/traceary/issues/2471)。
- 親：[#2414](https://github.com/duck8823/traceary/issues/2414)。
- 基準：`dc6055f6545749c449708f621217a60bc4a105f7`。
- 対象：macOS、ローカルownerのみ。公開TCP、remote relay、cloudは含めない。
- 採否：主sessionでの設計会話と人間の受入。goal、fixture成功、レビュー推奨、PR作成だけではR0を受け入れたことにならない。

## 要求と判断の境界

2026-11-03、ユーザーはDaemonとUI採用の分離を明示承認した。
headless Go daemonはclientのclose/reopenを越えてmanaged agent processとPTYを所有し、有界出力と明示的な対象限定操作を提供する。
nativeの証拠があるinteraction状態だけを投影する。
Daemon不在でも既存CLIの取得は継続する。
認証、課金、権限、承認判断は実AI CLIに残す。

従来のDesktop D0一括停止を、**headless scopeだけ**R0に置き換える。
[UI D0 #2424](https://github.com/duck8823/traceary/issues/2424)は開いたままとし、Electron/Wailsは未採用を維持する。
IME、VoiceOver、複数monitor等はUI/native統合trackの必須gateとして残し、R0の前提にはしない。
R0の設計・文書・隔離probeは今すぐ進められる。
製品runtime実装は、このcontractのレビューと人間による明示受入後に開始する。
過去の不合格、unknown、hardware gateを合格に変更しない。

非対象：wrapper、PATH shim、alias、shell-profile変更、必須`session run`、agent自動resume、credentialの参照・コピー、新しいmodel API、core store migration、Sessionのrunning/ended lifecycle、review自動送信、Memory自動採用、Desktop実装、署名、配布。

## 概念モデルと不変条件の所有者

| 概念 | 振る舞い・所有者 | 不変条件 |
|---|---|---|
| Session | 既存coreの履歴group | 時刻とIDは生存や権限ではない |
| Target | registryのcanonical project/worktree/store identity | 選択変更で起動済みrunを再bindingしない |
| Host profile | operator所有のexecutable/version/argv規則 | 管理clientはprofile IDを渡し、任意executable/argv/envを渡さない |
| Run | runtime所有child handleと固定target/profile | 保存PID、cwd、会話IDだけでは入力・停止を許可しない |
| Generation | 起動ごとのidentityとdaemon epoch | 古いcallback/receiptで新実行を変更しない |
| Binding | descriptorと独立検証したnative witness | 環境変数hintやdescriptor pathの所持は認可ではない |
| Observation | adapter証拠、source identity、単調受信時刻 | 因果関係や版が不明ならunknown |
| Projection | 受理した観測のpure reducer | 表示状態から承認・入力の権限を生成しない |
| Recovery record | durableなnative session/targetと排他resume intent | 同会話・新run。旧owner非稼働を推測せずinput再送なし |
| Input receipt | request identityと有界な配送結果 | 部分配送・中断はunknown、自動再送しない |

Process、interaction、capture health、client connection、commit済みhistoryを別軸とする。
`Stop`はturn boundaryであり、process終了や安全な自動入力の証拠ではない。
permission eventはtelemetryであり、人間向けpromptの表示とは限らない。

## 責務、package、interface

| 所有者 | 担当 | 担当しないもの |
|---|---|---|
| 新`domain/runtime` | run/target/generation identity、投影・上限の不変条件 | SQL、socket DTO、OS child handle |
| 新`application/runtime` | consumer単位のregistry/runtime serviceと狭いport | CLI表示、protocol parse、native syscall詳細 |
| 新`infrastructure/runtime` | private metadata、Unix IPC、PTY/child所有、host adapter I/O | core Session lifecycle、課金・認証判断 |
| 既存`application/usecase`・query service | history/Memory/refinementの規則とcore永続化 | terminal buffer、registry layout |
| `presentation/cli` | 明示operator command、検証したprotocol変換 | native状態の推測、巨大service logic |
| 後続native UI | 型付きallowlist consumer、人間操作 | raw SQLite/socket/file/shell、credential |

これは責務境界であり、汎用plugin frameworkではない。
public contractを変えない範囲で各Issueのfile配置を詳細化できる。
既存`application/usecase/memory_usecase.go`の`MemoryUsecase`と実装、`presentation/cli/session_run.go`を比較する。
RPCごとにusecase classを作らず、Registry/Runtime serviceの対象単位methodとする。
対話PTYを既存one-shot runnerへ追加しない。
core domain/usecaseからruntime infrastructureへ依存させず、entry pointで組み立てる。

## Operator surfaceと互換性

追加command groupは`traceary daemon`（serve/status/shutdown計画）と`traceary runtime`（registry、profile、launch/list/attach/input/resize/stop/resume）とする。
個々のflagとJSON出力は担当実装Issueで出荷前に固定する。
`traceary runtime observe`は狭いhook受付であり、汎用command runnerや承認endpointではない。
既存hookのstdout/判断、exit、redaction、receipt/spool contractは不変とする。
hookの記録を副作用としてDaemonを自動起動しない。

operatorがlocal CLIで実絶対executableと固定argvをhost profileへ明示登録する。
Daemonは起動時にprofileをsnapshot・検証し、信頼しない管理callerによるexecutable/argv/cwd/任意env/store pathの上書きを認めない。
登録target IDを使う。
実CLIは継承したhost認証を利用できるが、Daemonはsecretを検査・serializeしない。
保存は安全な起動metadataとallowlist対象の非機密override名だけとし、env値やraw terminalを保存しない。
HOMEやglobal設定を置換して隔離を装わない。

## Version 1 local IPC contract

`$XDG_STATE_HOME/traceary/desktop/runtime/`、既定`~/.local/state/traceary/desktop/runtime/`にowner-private Unix socketを2つ設ける案とする。

- `daemon.sock`：型付き管理要求と出力購読。
- `observations.sock`：derived metadataのみ。input/stop/approval/Memory操作なし。

rootは絶対canonical pathとし、private runtime pathのsymlink component、UID、信頼する祖先のgroup/world writableを検査する。
bind/connect前にOSのsocket path長、directory 0700、socket 0600を検査する。
unsafeな既存path、owner/mode相違、稼働instance競合を拒否する。
他processのsocketをunlinkしない。
cleanup時にowner/device/inodeを再検証し、path検査だけで同一UIDの敵対的raceを完全防御したとは主張しない。
対応OSではdescriptor-relative/no-follow操作を使い、identityを検証できなければ拒否する。
client/server双方がpeer UIDを検査し、macOSでは実OSのpeer APIを使う。
失敗をprocess名やcwd一致で代替しない。

脅威境界は同じownerのlocal serviceであり、**ownerとして動く悪意あるsoftwareからの隔離ではない**。
OS peer identityは必須だが特定native hostの証明ではない。
公開run/session IDやsocket pathを独立した認可credentialとしない。
native観測bindingには信頼できるhost/version witnessが必要で、曖昧ならunbound/unknownとする。

frameは4 byte unsigned big-endianのbyte長に続くUTF-8 JSON objectとし、prefixを除き最大65,536 byteとする。
oversize、途中切断、不正UTF-8、未知field、schema不適合はframe全体を拒否し、先頭部分だけを受け付けない。
handshakeでprotocol version 1とroleを宣言し、socket選択でrole/operation allowlistを固定する。
未知versionはmutation前に拒否する。
request IDを有界化し、管理targetにはepoch/run/generation/固定target identityを含める。
responseはaccepted/rejected/unsupported/busy/gap/delivery-unknown/exitedを区別する。
英語diagnosticへraw payload/env/command引数/secretを含めない。
PTYのbinary byteは明示base64 fieldであり、状態として解釈するJSON textではない。

観測roleから管理roleへ切り替えられない。
管理は名前付きtyped methodだけとし、`exec`、任意file参照、generic method reflectionを設けない。
native UIのsender/frame検証は後続の追加境界であり、peer UIDで代替しない。

## 上限とadmissionの判断

以下はv1の保守的admission値であり、過去probeから導いた性能保証ではない。
変更は明示contract/test更新とし、実装時に固定負荷でmemory/overload挙動を証明する。

| 対象 | v1上限・結果 |
|---|---|
| 観測frame | 64 KiB、全体拒否 |
| CLI任意配送 | connect/handshake/writeを含む単調時計250 ms全体予算、best effort |
| 観測queue | Daemon単位256 frameかつ8 MiB、先に達した方でbusy拒否 |
| 管理connection | 同時32、超過はallocation前にbusy拒否 |
| run別PTY出力 | 2 MiB byte ring、eviction時cursorを進めgap明示 |
| subscriber出力 | 購読別256 KiB、run別最大4購読、遅いconsumerはgap付き切断 |
| active run | 256、新launchを拒否し既存runをevictしない |
| launch履歴 | 未決着launch record 1,024件、保持総数4,096件。決着済みの超過分は記録付き遷移で退役（後述） |
| memory上の決着済み所有run | epoch別256件（child handleと出力ring）。決着・照合・ticket解放済みの最古runからevict。live・未照合・不確定runはevictしない |
| 解放済みlaunch request ID | epoch別4,096件（requestと最終snapshotのみ）。FIFOの冪等window |
| input request | decode後16 KiB、超過はwrite前に拒否 |
| receipt ledger | run別1,024件、本文なしmetadataのみ。16件をstop/lifecycle用に予約し、inputを先に拒否。不明receiptを忘れない |
| registry | project 100、worktree 1,000、超過mutationを拒否 |
| 永続runtime metadata | 全体128 MiB、version付きowner-private atomic write、超過拒否 |
| interaction投影 | waitingを含め最初の非重複受理から60秒 |

consumerが遅くても出力pumpはPTYをdrainして有界ringへ送る。
subscriberを無期限待機しない。
gapと欠落byte区間を明示し、evictionを越えた正確な配送を保証しない。
metadata予算とPTY buffer予算は別とする。
raw terminalは既定でmemory内のみ。
registry/receipt/run/ユーザーdraftを黙って消去しない。

### 決着済みrecordの保持

累積履歴で新しい作業を締め出さず、かつ黙って消去しない。
各永続documentは、live・不確定・復旧可能なrecordと*決着済み*recordを区別する。

| Document | 退役可能（決着済み） | 退役しない |
|---|---|---|
| `execution.json` launch | publication不確定のない`exited`で、recovery record・resume attempt・control receipt group・interruptionから参照されていない | `reserved`、`live`、publication不確定、参照されているrecord |
| `receipts.json` control group | runが決着済みで全receiptが`delivered`/`rejected` | `pending`/`unknown` receiptを含むgroup |
| `lifecycle.json` shutdown | 前epochの`draining`/`rejected` | 現epoch、`pending`、`unknown` |
| `recovery.json` recovery unit（recordとそのrunの全resume attemptを一体で退役） | recordの終了を観測済みでrunがpublication不確定なしに決着済み。runの全attemptが`confirmed`か`failed_before_start`。confirmed後継runが決着済み。他のconfirmedでないattemptがそのrunを後継としていない。第一候補は`confirmed` resumeで消費済みの最も古いunit（決着済み）。それがない場合に限り、一度もresumeしていない最も古いunit（attemptなし、または`failed_before_start`のみ）。record上限では最新1,024件を超えた最も古い未resumeのrunがresume不能になる。attempt上限ではattemptを1件以上持つunitだけが対象なので、record数が1,024未満でもfailed attemptを持つ未resumeのunitが退役しうる | `reserved`/`started`/`unknown` attemptを含むunit、liveまたは不確定な元runや後継、終了未観測のrecord、他attemptの後継receiptとして読まれるrecord、admission中のresumeの元run |

退役はadmissionが上限を超える場合に限り、最も古い対象recordを除き、新recordと**同一の**atomic writeでcommitする。
そのwriteは`retired` summary（累積件数とcommit revision）を記録し、envelopeをversion 2へ進める。
旧readerはunsupportedとして拒否し、欠けた履歴を完全とみなさない。
summaryは除いた内容を含まない。metadata exportは`retired_runs`、`retired_control_runs`、`retired_shutdowns`、`retired_recovery_records`、`retired_resume_attempts`、`retired_dormant_recovery_records`を報告する。
対象がなければ新recordを上限errorで拒否し、liveまたは復旧可能なrecordをevictしない。

`recovery.json`はrecovery unitを一体で退役するため、`retired_records`と、attemptを除いた場合は`retired_attempts`のsummaryを記録する。
attemptだけを除くとrunの二重resumeやrequest IDの再実行を許し、recordだけを除くとattemptが参照先を失うためである。
消費済み（決着済み）unitはresume能力を失わないため先に退役する。
それがない場合は一度もresumeしていない（dormant）最も古いunitを退役する。record上限では新しいrunが必ずrecordを得て最新1,024件がresume可能なままとなり、最も古い未resumeのrunはresume不能になる。
attempt上限ではattemptを1件以上持つunitだけがslotを空けるので、そのunitだけを対象とする。したがって`failed_before_start` attemptを持つ未resumeのrunは、record数が1,024未満でもresume不能になりうる。
この退役はresume能力を除いた唯一の退役なので、`retired_records`の部分集合として別の`retired_dormant` summaryにも数える。
live・reserved・started・unknown・不確定なunitとadmission中のresumeの元runは退役しない。対象がなければ新しい記録を上限errorで拒否する。
退役済みrunのresumeや退役済みattemptのrequestの重複はrecordが見つからず`changed`として回答し、何も起動しない。
resumeがrecordを読んでからattemptを予約するまでの間に別runのadmissionでunitが退役した場合、予約は元recordを見つけられず、resumeはphase `unknown`の`invalid`として拒否され、何も起動しない。
所有runの復旧recordを永続化できなかった場合、そのrunの後続resumeは`changed`ではなくjournalの失敗（例: `limit`）を報告する。
native bindingの読み取りとrecordの書き込みには、それぞれ別に2秒の予算がある。時間切れになった書き込みは、安定した原因 `recovery record write timed out`（daemon codeは`rejected`）として報告する。resumeの呼び出し側が自分のdeadlineと取り違えうる生のdeadline errorとしては報告しない。この原因は所有Runtimeのメモリ上にだけ保持する。daemonの再起動後や、settled runが追い出された後のresumeは、封印済みのrecordが存在しないため`changed`と答える（resumeで起動した後継runには、resume確認時（終了前）に書いた未封印recordが残り、保持され続けることがある）。原因は永続化しないので、新しいmetadata fieldやstatus面は不要である。recovery文書が満杯であることは、metadata exportのrecord数で引き続き確認できる。
終了は`execution.json`に書いてから、recordを`recovery.json`に書く。この二つは別々の書き込みである。`execution.json`が総上限に達していて、終了したばかりのlaunchが参照されていないsettledなlaunchのうち最古の場合、そうしたlaunchを古い順に退役させる別のlaunchの受け入れが、二つの書き込みの間にそのlaunchを退役させることがある。そのときrecordは結び付けるlaunchがないため`invalid`として拒否され、resumeはその原因を報告する。これは受け入れる。終了前に未終了recordを書くと、終了のたびに書き込みが一回増え、その間でcrashすると退役されない未封印recordが残る。resumeで起動した後継runではすでにそうなりうるが、すべてのrunの終了でそうすると、その漏れが全runに広がる。両fileにまたがる一つのlockを取るには新しいjournal操作が必要で、それでもcrashに対しては不可分にならない。どちらの場合も、runが失うのはresumeできることだけである。process履歴が誤ることはない。

未決着上限1,024がlaunchのadmission上限である。
総数4,096は、それに加えて別々に有界なrecovery record・resume attempt・control group（各1,024）から参照される決着済みrecordを覆う。
したがって未決着が1,024未満なら、退役可能な非参照の決着済みrecordが必ず存在する。
確定的なstart失敗で残ったreserved recordはpublication前のcrashと区別できないため未決着のままとする。

memory上では、成功したlaunch/resumeのrequest ticketを、所有runが終了しその終了を永続的に照合した時点で解放する。
runを所有している間の重複は同じrunを共有する。
失敗・中断・不確定のrequestはticketを保持し、再実行しない。解放済みresumeの重複は永続attemptから回答する。

解放済みlaunchのrequest IDは小さなtombstone（同一requestと最終決着snapshotのみ。childや出力は持たない）で重複排除を続ける。
transportを失い、返されたrequest IDで再試行したclientは二つ目のchildではなく同じrunを受け取る。別bindingでIDを再利用した場合はchangedとして拒否する。
tombstoneはepoch別4,096 IDのFIFO windowで、永続launch履歴の上限に合わせる。
これより古い重複は有界な冪等windowの外であり、新しいlaunchとして受理される。clientはwindowを超えた重複排除に依存してはならない。

決着済み所有run（child handleと最大2 MiBの出力ring）はmemory上でepoch別256件に制限する。
active run上限と同じ値とし、最悪時の出力memoryをlive予算の2倍に抑える。
対象は終了し、publication不確定なしで永続照合され、request ticketを解放済みのrunに限る。最古から順にevictし、制御coordinatorが実行中のrunは飛ばす。
live・未照合・不確定runはevictしない。
evict後のrunは`List`/`Page`から消え、`Attach`/`Control`/`Receipt`はnot foundを返し、projection読者はgapを観測する。永続のlaunch・receipt・recovery recordには影響しない。

## 起動、対象検証、明示操作

`Launch(profileID, targetID, requestID)`は登録canonical Git worktree/common-dirとstore identityをspawn直前に検証し、実binaryをshellなしで直接起動する。
変更・消失はfail closedとする。
所有child handleと固定descriptorを新run/generation/epochへbindingする。
有界request ledger内ではlaunchは冪等で、同時重複で2 processを作らない。
launch失敗/cancelはchild所有を照合してから成功・失敗を返す。
descriptor fileはowner-privateでsecret/model promptを含めない。

`Input`/`Resize`/`Stop`は現在target/generationと明示的な人間操作を要する。
保存PIDではなく、操作境界内でtargetとchild所有を再検証する。
人間が意図して操作するmanual terminal keystrokeはinteractionがunknownでも使えるが、それを根拠に自動review paste/Enterや承認判断を許可しない。
input receiptにrequestとwrite済みbyte数・結果を記録する。
部分write/crashの可能性があればdelivery-unknownとする。
重複・不明receiptを再生しない。
Daemon再起動後の旧epochはstaleであり、exactly-onceとして復旧しない。
Stopは所有process groupへの明示操作のみとし、descendantとwork-lossを説明する。
orphanへの自動signalやPIDでのadoptionを行わない。

外部起動は履歴/unbound観測だけでmanaged runとしない。
native session/resume IDは相関に限る。
native証拠で観測bindingしてもinput/approval権限は増えない。

## Detach、終了、crash、更新、wake

client close/crashはdetachだけとし、Daemonはchild handle/PTY masterを保持する。
reconnectではrun/generation snapshotと有界byte cursorを要求し、不明・evict済みcursorへgapを返す。
購読で新launchを行わない。
process exitは所有wait handleで観測し、native hookの解釈と分離する。

判断は**Daemon自身がPTY masterを所有し、復旧仕様上は別PTY holderを必須としない**。
holderはprotocol/process所有境界を増やすため後続へ送り、crash復旧が無償だとは扱わない。
Daemon crashでmasterが閉じSIGHUP/agent終了/work-lossが起こり得る。
再起動時の旧active recordはunknown/orphanedで、保存PIDの再open/attach/kill/resumeを自動実行しない。
元のPTY/processの復元は復旧要件ではない。
恒久的な製品仕様は、以下の**中断後に同じnative agent sessionを明示操作で安全に再開できること**とする。
これは初期版だけの妥協ではなく、別holderも必須ではない。
将来holderを導入するなら別の設計変更として扱う。

完全終了は現在epochとactive run集合へ固定したplan/confirmの2段階とする。
影響run、PTY close/SIGHUP/終了/work-lossを表示しcancel可能にする。
run集合が変われば旧planを拒否する。
確定shutdownと新launchを競合させない。
window closeを完全終了へ変換しない。
OS logout/shutdownのflushはbest effortで、安全終了の保証ではない。

active runがあればdaemon/protocol更新を延期し、更新試行時と24時間後に通知するが強制停止しない。
auto-startはopt-in、既定offで、agentは起動しない。
launchd job導入やlogin設定変更は別の明示scope許可を要し、既定ではdescriptorを隔離検証する。
sleep/wake/gapでinteraction freshnessを失効させる。
heartbeatではなく新しい因果的にboundな証拠を要する。
native sleep/wakeは実macOS証拠を要し、合成時計はreducer contractだけを検証する。

## 中断後の安全なセッション再開 — 製品仕様

2026-11-03、ユーザーはsession単位の復旧を製品仕様として明示選択した。
中断で旧PTY/processが終了してもよい。
復旧を認定したhost/profileには、実CLI自身のnative resumeで**同じ検証済み会話を再開する**明示操作を提供する。
新chatの作成や過去入力の合成replayを復旧と扱わない。
旧process/terminal内容や実行途中toolの復元は要件ではなく、初期版に限定した仕様でもない。

recoverableと表示する前に、検証済みnative identityのowner-private/version付き復旧recordを保存する。
内容はcanonical host/version/profile、native conversation ID、canonical project/worktree/store、旧run/generation、固定起動規則、観測したchild/process identity、復旧状態とする。
macOSに適したfile/parent-directoryのdurabilityを伴うatomic writeとし、raw prompt/terminal byte/secret/任意resume command文字列を含めない。
recordは相関情報であり認可ではない。
復旧とlive interactionは別に認定する。
session identityと排他的所有を独立に検証できるなら、waiting状態がunknownというだけでresumeを禁止しない。

2026-11-04、ユーザーは保証範囲を「Tracearyが管理する旧AI process」に限定すると明示決定した。
この決定は、すべてのdescendantと外部native ownerの非稼働まで証明する旧要件を置き換える。
通常CLIのnative resumeを使い、迂回のためのbroker、app-server実行mode、wrapper、model APIを追加しない。
Traceary外で起動されたnative CLIの調停や、すべてのtool／子孫processが終了した保証は対象外とし、その境界を表示する。
globalなnative session排他を保証したことにしない。

operatorが中断runを選び、元の復旧targetを確認する。
Tracearyから同じ会話を再開する操作は、同時に1件までとする。
native sessionの存在、元canonical worktree/store/profileの同一性と利用可能性、正確なhost/versionのresume対応、管理対象の旧AI process終了を確認する。
実際の所有handleのWait結果、またはPID再利用を区別するbirth identityを含む記録済みprocess identityのfreshな確認を用いる。
保存PID、親process消失、経過時間、orphan表示だけでは判断しない。
その管理processが生存中、またはidentity／終了を確認できない場合はblocked/unknownとし、推測・adoption・killで再開可能にしない。
Tracearyの同時・重複resumeから2つ目のownerを起動しない。

version付きtyped resume adapterを通じて設定済み実CLIを直接起動し、host認証/approvalと固定targetを維持する。
現在のdaemon epochで新run/generationを発行し、中断元への関連を残してbindingを再検証する。
旧callback/input receipt/controlはstaleのままとする。
成功報告前に有界かつdurableな復旧intent/resultを記録する。
復旧自体のcrashや配送不明は所有とnative identityを再照合し、自動で再launchしない。
spawn成功だけでなく、記録したnative sessionを実際に再開したことを確認する。

pending prompt、部分input、承認回答、中断tool commandを自動再送しない。
復旧対象はhostが永続化した会話であり、先のshell commandや外部副作用が未実行だったことを保証しない。
以後の入力前に中断と配送不明をoperatorへ表示する。
native履歴消失/破損、identity不明、未対応version、worktree/profile変更、旧process生存不明は対処可能な復旧errorとする。
暗黙の新会話作成、別host/model/課金経路へのfallbackを行わない。
復旧recordと既存historyを保持し、worktree削除や別directoryへの移動で復旧成功を装わない。

復旧対応を認定する各host/versionで、実際の中断→明示resumeを検証する。
同native会話・元worktree・新generation・input replayなしを証明する。
同時resume、旧process生存、PID再利用、履歴/record消失、target/version変更、部分input、復旧中crashも試験する。
fixtureだけ、未実施、resume不能は未認定/unsupportedであり成功としない。
Muse native作業の保留を維持する。
native resumeの制約を明示し、host自身の永続履歴やfilesystemを失った場合まで復旧を保証しない。

## Capture、native witness、投影

historyは既存CLI pipelineが保存する。
任意live配送で永続化を妨げたりhookを二重記録したり判断stdoutを変えたり、全体任意予算を超えてhookを遅延させたりしない。
global/per-run native hookはユーザーhandlerを置換せず合成し、未検証の合成はunknownとする。
global設定上書きやhost trust/auth変更は許可しない。

adapterは正確なversion pinではなく観測した契約に束縛する（後述「契約ベースのhost binding」）。
launch descriptorは相関hintで、adapterが独立したnative session/turn/generation証拠を検証できる場合のみlive観測を受け入れる。
env伝播、callback受信時刻、PID親子関係、cwd一致だけでは足りない。
受信直後でも因果関係が曖昧ならunknownとする。
受信単調時計は投影寿命を制限するだけでsourceからの配送ageを証明しない。
重複はTTLを延長しない。
古いwaitingは時刻付きの最後の観測として保持できるが、現在waitや権限としない。
terminal byteや無音からinteractionを推測しない。

Codex/Claude Code/Antigravity/Grokは#2468配下のhost別leafで独立認定する。
全状態を対応できるという約束ではない。
信頼できるwitnessがないhostは理由付きunbound/unknownのままとする。
Muse native検証・capture追加は保留し、Gemini/Kimiも初期認定対象外とする。
未対応状態はIPC/PTY基盤を止めず、合成fixtureで認定済みにしない。
host auth失敗後にengineや課金経路を暗黙変更しない。

### 契約ベースのhost binding（#2516）

判断（2026-12-11）: hostの対応可否は、検証済みの1 releaseとの等価比較ではなく**観測した契約**で決める。
従来のadapterは登録version行を`2.1.318 (Claude Code)`、`codex-cli 0.166.0`、`1.5.0`と比較し、単一releaseのnative artifact digestも固定していた。
Claude Codeはほぼ毎日releaseされるため、2026-12-11時点の導入済みhost（Claude 2.1.341、Codex 0.175.0、Antigravity 1.5.28）はすべてfail closedになり、releaseごとにコード変更が必要だった。

- `domain/runtime`の`HostContract`はdataである。契約ID、version行の形式（prefix/suffix）、family範囲（同じmajorかつ最初に証跡を取ったrelease以降）、claim fieldの正確な名前、観測種別ごとのboundary event意味、product marker、capability（`hook_claims`、`managed_recovery`、`statusline_metadata`）を持つ。GrokとMuseには契約がなく`unknown`のままとする。
- hook claim decoderはfield名とboundary意味を契約から読む。fieldの欠落・改名・alias・型変更、または期待boundary外のeventではclaimを返さない。誤った成功にはしない。
- host固有の非公開形式を読むrecoveryとstatusline metadataは**形式検出**で制御する。Claude historyの`user`・`assistant`・`system`行は`managed_recovery`を持つ契約familyの素のversionを持つ必要があり、Antigravity statuslineは契約のproductとfamily内versionを持つ必要がある。同じfamily内で更新されたhostの行は引き続き読める。
- native artifact digestは、native実行形式検出（Mach-OまたはELF header、実行せずに読む）に置き換える。direct-native経路ではheaderを登録executable witnessと同じ読み取りで得る。operator wrapper経路では、解決したnative artifactがnative形式であることを要求し、そのwitnessをrecovery sourceに記録する。managed childの起動直前に観測したwitnessはchild終了時にも一致しなければならず、終了時のrecovery bindingは登録済み`--version`の確認も再実行する（#2531）。artifact witnessはowned childが保持するメモリ上の起動から終了までのbindingであり、`RecoveryBinding`には永続化しない。そのため終了後の`Resume`までの間は、登録済み`--version`の確認と、解決したartifactのnative形式確認を含む静的source確認を再実行する`RevalidateRecovery`に依存する。固定operator wrapperのdigest（`claude-print-wif`のentry、router、verifier）はwrapperの完全性確認として残し、host pinとしては扱わない。
- 検証済みversionはprovenanceとしてのみ残す。完全な認定runは`docs/runtime/evidence/`に、伏せ字にしたlive hook payloadは`infrastructure/filesystem/testdata/host_contracts/`の契約fixtureに残す（#2543のversionは後者で記録した）。`traceary runtime profile list`は`version`、`contract`（不一致時は`unknown`）、`contract_verified_versions`を表示する。`traceary doctor`も同じ契約と観測した`--version`行をhostごとに`<client>-host-contract`として表示する（#2531）。
- Codexの0.x familyは範囲を閉じない（minorの上限を設けない）。上限を設けると新しいminorごとにbindingを拒否するためである。代わりに契約はadvisoryなminor距離10を持ち、観測releaseが最新の検証済みreleaseから10 minor以上進むとdoctorがWARNを出す。#2516はschema文書だけで、証跡の0.166.0から9 minor進んだ`codex-cli 0.175.0`を受け入れたため、10はその受け入れ済みの差を初めて超える距離である。新しいlive証跡を契約に追加すると範囲も移動する。#2543でlive hook payloadから`codex-cli 0.175.0`を検証済みにしたため、距離は0.175.0から数え、doctorは0.185.0からWARNを出す。ClaudeとAntigravityにはadvisory上限を設けない。
- `infrastructure/filesystem/testdata/host_contracts/`のfixtureは、各first-class hostについて証跡versionと導入済みversionを扱う。Claude 2.1.345、Codex 0.175.0、Antigravity 1.5.28のfixtureは、使い捨てのdirectoryとstoreで取得したredact済みのlive hook payloadから作成し（#2543）、各versionを契約のverifiedに追加した。fixtureはnative認定の証跡ではない。

Rollback: この変更をrevertする。証跡fileと保存済みregistryは変わらないため、移行なしで従来のexact pinに戻る。
契約が実際に変わったhostには新しい証跡付きの新しい契約entryを追加し、既存の一致範囲を広げない。

## Registry、history、maintenance

#2472が唯一のheadless registry backendを持ち、Desktop #2431は同じserviceを使う。
canonical identity、duplicate/missing/foreign path、明示export/delete、admission上限はRegistryが所有する。
metadata削除でGit worktree/branch/core storeを消さない。
profile登録は別の明示operator操作であり、rendererへ任意shellを公開する機能ではない。
起動ごとにprofile snapshotを固定し、編集で既存runを再bindingしない。

runtime metadataは既存SQLiteから分離したowner-private/version付きenvelopeとし、安全なregistry/run/receipt summaryだけを含める。
不明receiptとorphan recordはoperatorの明示cleanupまで残し、超過時に黙ってevictせず拒否する。
atomic replaceはowner/no-follow/sizeをcommit前に検証し、失敗時に直前の正常fileを残す。
新しいschemaはunsupportedとし旧codeで勝手にmigrationしない。
export/delete cancelでユーザーデータを変更しない。
PTY出力を永続化しない。

core historyは既存query/usecaseとlease対応connectionを使う。
commit後通知はhintであり、欠落時に再snapshotする。
既存日時cursorを永続commit順の証明にしない。
新outbox/sequence/core schemaを追加しない。
readerを有界化し、upgrade/compactionでは解放してbusyを明示しretryするがPTYを維持する。
spool drainerを追加せず既存receipt/idempotency/claim所有を維持する。
新cursor/drainerが必要ならR0の拡張ではなくschema/claim互換性checkpointへ分割する。

## 脅威モデルとerror contract

terminal escape、hook本文、IPC frame、profile参照、filesystem path、保存metadataはuntrustedとする。
rendererを信頼しない。
出力はdataであり実行markupや権限証拠ではない。
OSC clipboard/linkを自動操作しない。
diagnostic codeと安全IDだけを記録し、raw input/argv/secretを含むenv/native payloadをlogに出さない。

| 条件 | 必須の観測可能な結果 |
|---|---|
| unsafe socket/peer/path/version/schema | 拒否/unsupported、mutation・foreign unlinkなし |
| Daemon不在・任意配送timeout | 既存history/判断contract不変、live unavailable |
| stale epoch/generation/foreign target | control拒否、reducer不変またはunknown |
| 部分write・receipt gap | delivery-unknown、自動再送なし |
| queue/connection/metadata超過 | busy/limit error、silent evictionなし |
| 出力cursor gap | 欠落byte区間と新snapshotを明示 |
| 未対応host/witness/順序 | unbound/unknown、waitを捏造しない |
| maintenance | busy/retry明示、store lease解放、PTY維持 |
| client消失 | detach、child重複起動なし |
| Daemon消失 | interrupted/orphan/unknown。所有検証後の同session明示復旧、PID adoptionなし |

同一UID ownerが侵害された場合の隔離を保証しない。
OS peer/path検証ができなければlive配送/controlをunavailableとし、黙って弱めない。
これはinteraction証拠の未対応とは別の失敗である。

## 振る舞いtestとTDD順序

| 条件 | Red test・Green境界 | 段階 |
|---|---|---|
| UI framework未採用 | headless依存graphにUI gateなし | docs/graph |
| foreign/symlink/oversize/slow socket | mutationなしで全体拒否 | 実Unix IPC・fuzz |
| 同cwd、異run/generation | 誤targetへのinput/binding/stopなし | domain・実PTY |
| 重複launch/cancel/起動失敗 | 所有child最大1、正直なreceipt | runtime fixture |
| slow consumer/大量出力 | memory有界、child drain、gap明示 | byte-count統合 |
| detach/reattach/resize storm | 同generation、byte/ack identity一致 | PTY fixture |
| 部分input/crash/duplicate | unknown receipt、再送なし | fault injection |
| expiry後重複/reorder/wake | unknown、wait復活・Attention重複なし | fake monotonic clock |
| 中断session・同時/不明resume | 同native会話・新generation・重複owner/再送なし。不明なら停止 | native・fault |
| Daemon不在・global/per-run hook | history/receipt/stdout不変、二重eventなし | CLI・host/version実機 |
| maintenance・遅延history挿入 | lease解放、再snapshot、PTY維持 | 実SQLite |
| shutdown cancel/run集合変更 | 暗黙stopなし、旧plan拒否 | process fixture |
| native sleep/wake/approval/witness | host/version証拠、未実施は未実施 | native macOS |

順序はpure identity/projection Red/Green→registry永続化→Unix IPC→実PTY/control/fault→既存CLI capture/history→host別native probe→同統合SHA headless QAとする。
unit fixtureでUI/native/manual試験を合格にしない。
external test packageとpublic APIの観測結果を使う。

## Delivery、検証、rollback

| Issue | scope・依存 |
|---|---|
| #2471 | R0設計/文書/review/人間受入。UI前提なし |
| #2472 | R0後の共有registry backend |
| #2460 | R0後のowner限定IPC |
| #2461 | IPCとheadless registry後のPTY起動 |
| #2462 | launch後のstream/detach/reconnect |
| #2463 | stream/launch後の明示target control |
| #2464 | control後の終了/更新/wake |
| #2478 | lifecycleとhost resume adapter後のdurableな明示同session復旧 |
| #2465 | IPC/launch後のhistory/maintenance |
| #2466 | IPC/launch後の任意観測受付 |
| #2467 | launch identity contract後のpure投影 |
| #2468 | intake/reducer後のhost/version leaf認定。Muse保留 |
| #2470 | 適用runtime/adapter後、同SHAのheadless統合 |

#2432/#2433は集約trackingであり、完了を待ち合う循環にしない。
D4は受入済みlaunch基盤#2461を使い、#2470を含むD3全完了を待たない。
UI D0/D1/D2は後続consumerであり、headless runtimeの祖先依存ではない。
実装leafごとにbranch/draft PRを作り、そのleafだけをcloseする。
親は必要なrelease/統合policyまで開いたままとする。

commitは`scripts/test-select-staged.sh`、docsは`make docs/check`と`git diff --check`を使う。
実装ではaffected package/reverse dependency、fresh final-head full CI/lint/security、統合SHAのwave E2Eを実施する。
exact command/input SHA/結果/log hash/未実施gateを残す。
性能はworkload/機材/上限を事前固定し、全process CPU/RSS、byte/gapを測定し、UI event-loop推定で代替しない。
本docs PRはnative成功を主張しない。
製品runtime実装前に独立High-risk design reviewと人間の明示受入を要する。
architecture PRのReady化/mergeは人間操作であり、一般的delivery goalから自動許可を生成しない。

rollbackは新launch/control/live配送を停止し、Daemon shutdown前に影響runとcancelを提示する。
既存CLI/hooks/history/Memoryとユーザーmetadataを維持し、worktree強制削除やorphanの自動kill/resumeを行わない。
live投影の無効化だけで検証済みの明示復旧経路を失わせない。
新core schemaは対象外で、将来migrationは別backup/restore checkpointを要する。
R0不採用なら製品runtimeは未実装のままとし、UI D0を代わりに採用しない。
