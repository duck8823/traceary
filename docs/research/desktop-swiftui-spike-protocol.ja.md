# SwiftUI Desktop spike の計測手順（計測前に固定）

[English](./desktop-swiftui-spike-protocol.md)

- Status: **手順を固定済み。SwiftUI の計測はまだ存在しない**
- 固定日: 2026-12-11
- Issue: [#2540](https://github.com/duck8823/traceary/issues/2540)。D0 [#2424](https://github.com/duck8823/traceary/issues/2424) と [#2414](https://github.com/duck8823/traceary/issues/2414) は open のまま
- 決定記録: [Desktop runtime observations ADR](../adr/2026-10-18-desktop-runtime-observations.ja.md)

この文書は SwiftUI spike の machine、候補、fixture、計測定義、閾値、採用規則を、
**SwiftUI の計測を一度も行う前に**固定する。この文書を merge した commit が**手順の基準**である。

## 変更と再実行の規則

- 採用は基準の記述（fixture、定義、閾値）だけで判定する。後からの記述でこれらを緩めない。
- amendment は日付を付けて末尾に追記する。できるのは、計測前の追加候補の指名と、規則の厳格化・明確化だけである。
  閾値、fixture、標本数、定義を緩めることはない。
- **cohort** は一つの解決済み build（spike の commit と `Package.resolved`）である。
  全 cohort の全 run を、失敗・中断した run も含めて記録する。
- cohort は各 gate の**最初に完了した run** で判定する。最良の run を選ぶことも、合格するまで再実行することもしない。
- run を繰り返してよいのは、harness 自体が計測値を出す前に失敗した場合（例: 起動時に harness が crash した）だけである。
  中断した run とその原因は記録に残す。計測値を出した run は破棄しない。
- 失敗結果を amendment や後の cohort で付け替えない。新しい cohort は自身の最初の完了 run で合格しうるが、以前の失敗は残る。

## 新しい spike が必要な理由

maintainer は 2026-12-11 に、HIG の Liquid Glass を用いるネイティブ macOS SwiftUI アプリを選んだ。
記録済みの Electron / Wails v2 の計測は各 runtime の証跡として残すが、SwiftUI、ネイティブ terminal renderer、
ネイティブ diff view の適格性を示すものではない。framework 判断そのものによって合格になる D0 gate はない。

## 固定環境

| 項目 | 値 |
|---|---|
| Machine | Apple M4、10 core（論理 10）、RAM 16 GiB、内蔵 display 1 枚 |
| OS | macOS 27.2.1（build 26B131）、arm64 |
| Toolchain | Xcode 27.2（27B52）、Swift 6.4.2 |
| Deployment target | macOS 26.0 |
| Build | Release 構成、ad-hoc 署名、hardened runtime 有効、App Sandbox 有効 |
| Spike の置き場所 | merge しない branch `spike/desktop-swiftui`。merge せず、production package から import しない |

候補依存の version は最初の計測**より前に**一度だけ解決して spike branch に commit する
（`Package.resolved` とその SHA-256 を run header に記録）。解決済み version を変える場合は新しい cohort とする。

display は内蔵の 1 枚だけである。2 枚目の display が用意されない限り multi-monitor gate は**未実施**のままとし、
合格扱いにも免除扱いにもしない。

## 候補

| 対象 | 候補 | ここで固定する注記 |
|---|---|---|
| App shell | SwiftUI `NavigationSplitView` + toolbar。Liquid Glass は control layer のみ | terminal と diff の content は不透明。Reduce Transparency と Increase Contrast で描画が変わること |
| Terminal renderer | A: [SwiftTerm](https://github.com/migueldeicaza/SwiftTerm) の `TerminalView`（AppKit `NSView`、MIT license）を `NSViewRepresentable` で包み、spike 所有の raw PTY reader から入力する | upstream README は自身を「modulo Selection/Accessibility」で先進的と述べている。VoiceOver gate で判定する。製品では PTY は daemon が所有するため、SwiftTerm 自身の `LocalProcess` は使わない |
| Diff view | B1: 行分割済みの SwiftUI `List`/`LazyVStack`。B2: 行ごとの属性を持つ AppKit `NSTextView`（TextKit 2） | web view は使わない。syntax highlight は spike の対象外 |

候補 A が correctness gate に失敗した場合は失敗を記録する。別の terminal 候補で続けるには、
その候補を**計測前に**名指しする amendment が必要である。証跡なしに候補を採用しない。

## Fixture

記録済みの Electron / Wails の手順から引き継ぐもの:

- 80x12 の terminal を 3 つ、各 scrollback 1,000 行。各 terminal は **raw** PTY（`ONLCR` などの出力変換なし）とし、
  配送 byte を比較できるようにする
- terminal ごとの in-flight 上限 2 MiB
- 決定的 generator から terminal ごとに 1 MiB/s を 60 秒。送信した全 byte の SHA-256 を記録する
- resize 要求 200 回を固定の 150 ms 間隔で送り、各要求に有界の識別子を付ける。storm を遅くしない
- diff 入力 100,000 行と、明示的な 5,000 行 preview
- 負荷試験は 4 回、この順で行う。各回とも 3 × 1 MiB/s の負荷を 60 秒かける。どの計測窓も、負荷開始の 5 秒後に始まり、
  負荷終了の 5 秒前までに終わる:
  - **T1 前面・terminal 入力**: terminal の操作標本
  - **T2 前面・resize**: resize storm
  - **T3 前面・diff scroll**: diff view の操作標本
  - **T4 背面・resize**: window を最小化して resize storm
  前面とは、app が active で window が key であることで、毎秒標本化する。App Nap と activity の状態は記録する。
  製品が同じことをしない限り、spike で抑止しない

この spike で新たに固定するもの:

- 分解済み Unicode の paste 文字列。以前の全文字列が記録されていないため、ここで固定する:
  `cafe` U+0301、空白、`か` U+3099（UTF-16 長 8、UTF-8 13 byte:
  `63 61 66 65 cc 81 20 e3 81 8b e3 82 99`）。Wails が U+00E9 に合成した U+0065 U+0301 の組を含む
- CJK 全角文字、絵文字 ZWJ 列、結合文字、罫線、alternate screen、256 色と truecolor の SGR を含む TUI fixture

fixture の入力はすべて spike branch 上の script で生成し、最初の計測前に run header へ hash を記録する。

## 計測定義

時刻はすべて `mach_absolute_time` を `mach_timebase_info` で変換して使う。

**起動方法。** harness は LaunchServices（`NSWorkspace.openApplication`、毎回新しい instance）で app を起動し、
app が独自の resource coalition を持つようにする。run header に harness と app の coalition ID を記録し、
両者が等しければその run は harness の失敗とする。

**起動。** harness が起動呼び出しの直前に取得した `mach_absolute_time` から、最初の window の最初の commit まで。
app は root view の最初の `onAppear` に続く `CATransaction` の completion block で `CACurrentMediaTime()` を記録する。
これは commit であり、表示された frame ではない。新規 process で 5 回起動し、各値と nearest-rank p95
（n=5 では最大値）を報告する。cold cache の主張はしない。

**入力の注入。** 自動入力は app の process に送る `CGEvent`（`CGEventPostToPid`）とする。harness は送信直前の
`mach_absolute_time` を event の timestamp に設定し、それを開始時刻とする。paste は fixture 文字列を pasteboard に置いた後の
Command-V の key event、diff の scroll は scroll wheel の `CGEvent` とする。spike は terminal N に focus を移す試験専用の
command を持ち、harness は focus の変化が commit されるのを待ってから送信する。focus の切替は計時しない。
人の入力（IME）は受信した `NSEvent.timestamp` を使う。

**ネイティブ入力遅延。** 入力 event の timestamp から、その入力による view の変化を commit する最初の
`CATransaction` の完了まで。input-to-commit であり、photon latency ではない。echo 入力は raw PTY を通って
fixture process から戻る。

**操作 p95。** 面ごとに計測し、それぞれ単独で判定する。

- terminal（T1）: 全体で 125 ms ごとに 1 標本、3 つの terminal を順に巡回して **400** 標本。負荷の 5 秒目から 55 秒目まで
- diff（T3）: 5,000 行 preview で 125 ms ごとに 1 段、**400** 段の scroll。負荷の 5 秒目から 55 秒目まで。
  scroll event の timestamp から新しい行を表示する commit まで

echo が送信 byte と一致しない標本、または 1 秒以内に commit がない標本は**失敗標本**とし、p95 に +∞ として入れる。
標本数は固定であり、標本を除外しない。

**CPU。** app の resource coalition に属する全 process（app のために起動された XPC service を含む）について、
`proc_pid_rusage` の累積 user+system CPU 時間（Mach 時間単位、timebase で変換）を使う。PTY の fixture の子とその子孫は除く。
spike の PTY reader は app 内で動き、計上する。idle window は起動 10 秒後からの 60 秒で、3 つの terminal を接続し出力なしとする。
論理 CPU 1 個に対する百分率で報告する。

**メモリ。** 同じ process 集合の `proc_pid_rusage` の `ri_phys_footprint` をT1–T4 の間毎秒取得し、合計の最大を報告する。
以前の手順の sampled RSS に代わる指標であり、同じ 1 GiB の閾値で判定する。全期間の peak ではない。

**Package size。** Release の `.app` bundle の通常ファイルの byte 数。報告のみで閾値は置かない。
記録済みの Electron / Wails の bundle は同等の build ではないためである。

**配送。** T1–T4 のそれぞれで、renderer が受け取った byte が送信 byte と一致し（SHA-256 一致）、terminal ごとの
in-flight 量が 2 MiB を一度も超えないこと。

**Resize。** T2 と T4 で、150 ms 間隔の 200 要求を負荷開始の 5 秒後に始め、35 秒目までに終える。各要求は識別子を持つ。app は main thread から、適用した bounds とともに要求を acknowledge し、PTY は
そのサイズの `TIOCSWINSZ` を受け取る。要求、適用 bounds、比較、acknowledge は同じ capture から得る。
acknowledge の欠落・重複・順序逆転、または要求から 1 秒より後の acknowledge は失敗とする。

## 閾値

最初の 4 行は記録済みの手順から変更せず引き継ぐ。最後の 2 行はここで追加したもので、gate を厳しくするだけである。

| 計測 | 閾値 |
|---|---|
| 5 回起動の起動 p95 | ≤ 3 秒 |
| 負荷中の操作 p95（面ごと） | ≤ 100 ms |
| 60 秒の idle CPU 平均 | 論理 CPU 1 個の ≤ 5% |
| agent を除く app の合計メモリ | ≤ 1 GiB（`ri_phys_footprint`） |
| 配送（T1–T4） | 100% byte 一致、上限超過なし |
| Resize（T2 と T4） | resize の定義どおり 200/200 が acknowledge される |

## Correctness gate

各 gate は合格・失敗・未実施のいずれかである。未実施を合格にしない。

| Gate | 合格条件 | 方法 |
|---|---|---|
| 日本語 IME の確定 | 確定した UTF-8 byte がちょうど一度 PTY に届く。marked text は inline 表示され、送信されない | 人（実 IME）。byte log は自動取得 |
| 日本語 IME の取消 | 取消で送信 byte が 0 | 人。byte log |
| 分解済み Unicode の paste | PTY の byte が fixture の byte と一致。正規化しない | 自動 |
| TUI/Unicode の描画 | TUI fixture について terminal buffer の cell が期待 grid と一致 | 自動の buffer 比較。人の目視で確認 |
| Clipboard へのコピー | コピーした選択範囲が期待文字列と一致 | 自動 |
| OSC 52 | PTY からの OSC 52 書き込みで pasteboard が変わらない | 自動 |
| Resize storm | resize の閾値（T2 と T4） | 自動 |
| 大量出力 | 配送の閾値（T1–T4）と terminal の操作閾値（T1） | 自動 |
| Diff view | 5,000 行 preview を描画し、diff の操作閾値を満たす（T3） | 自動 |
| PTY source の crash | 負荷中に PTY reader の source を kill すると切断状態を表示し、app は crash も hang もせず、他の terminal は配送を続ける | 自動 |
| App の crash と再起動 | app を `SIGKILL` した後、再起動が正常に始まり、古い live 状態を表示しない | 自動 |
| VoiceOver | sidebar、toolbar、terminal の focus、diff の行に到達でき、読み上げられる | 人 |
| Reduce Transparency / Increase Contrast | glass 面が不透明 / 高 contrast になる | 人の目視。設定変更を記録 |
| 閉じる・再度開く・menu | window を閉じると detach、再度開くと復元、Quit 後に app process が残らない | 人 + process 確認 |
| Sleep/wake | 物理的な sleep/wake の後、terminal の出力が byte 欠落なく再開する | 人（許可された物理 sleep） |
| Multi-monitor | window を display 間で移動しても描画が続く | 人。2 枚目の display が用意されない限り未実施 |

実際の host agent を伴う daemon の crash 復旧は #2471/#2464 の範囲であり、ここでは主張しない。
上の 2 つの crash gate は UI 側だけを対象とする。

## 証跡

結果は `docs/adr/evidence/desktop-d0-swiftui-<date>.json` に記録する。内容は run 開始 UTC、spike の commit SHA、
`Package.resolved` の SHA-256、fixture の hash、上記の固定環境、全 run（中断した run とその原因を含む）、全ての生標本、
coalition ID、試験ごとの前面/背面と App Nap の状態、gate ごとの合格・失敗・未実施である。人が行う gate は、観測者、日時、
取得した byte log を記録する。合成 fixture 以外の transcript、credential、prompt、terminal 内容は保存しない。

## 採用規則

名指しした terminal 候補と diff 候補を伴う SwiftUI を D1 に採用するのは、一つの cohort の最初の完了 run で、
上の表の全ての閾値と全ての gate が合格した場合だけである。失敗または未実施の gate が一つでもあれば（multi-monitor を含む）
採用せず、結果はそのまま記録する。この手順は例外を設けない。gate を未実施のまま先へ進むかどうかは、
maintainer が日付付きで ADR に記録する別の判断であり、その gate の状態は D0 で未実施のまま変わらない。
採用そのものも maintainer の判断として ADR に記録する。

## Amendment 1（2026-12-11、計測前）

Issue [#2544](https://github.com/duck8823/traceary/issues/2544)。最初の計測より前に追記したもので、基準を明確化または厳格化するだけである。
項目 1〜4 は、最初の spike build（`spike/desktop-swiftui` の commit `5ac2be9b`、計測なし）で判明した点による。

1. **Raw PTY。** Darwin の `cfmakeraw` は `OPOST` を外すが、`ONLCR` の bit は残す。`OPOST` が外れていれば出力変換は起きない。
   「raw PTY（`ONLCR` などの出力変換なし）」とは、PTY の `OPOST`、`ICANON`、`ECHO` が外れていることを指し、負荷開始前に各 terminal で確認する。
   この確認に失敗した terminal があれば、その run は harness の失敗として中断する。
2. **遅延の開始時刻。** 注入した標本の開始時刻は、配送された event の timestamp にかかわらず、harness が `CGEventPostToPid` の直前に
   記録した自身の `mach_absolute_time` とする。app の commit 時刻は同じ時計で読む。これは event の配送時間を含み、基準の定義より短くなることはない。
   app が `NSEvent.timestamp` で観測した値は、診断用に並べて記録するだけである。
3. **Process 集合。** app の resource coalition は、公開 SDK が宣言していない `proc_pidinfo` の flavor で列挙する。run header には、
   各試験の開始時と終了時の coalition ID と、全 member の PID と実行ファイルの path を記録し、process 集合は両者の和集合とする。
   試験開始時に列挙に失敗した場合、その run は harness の失敗とする。他の計測値が出た後の試験終了時に失敗した場合、その run は再実行しない。
   他の結果は有効のままとし、その cohort の CPU とメモリは未実施とする。
4. **Pasteboard。** paste、clipboard、OSC 52 の gate は汎用 pasteboard を上書きする。maintainer が計測の時間帯に同意した場合にだけ実行し、
   その同意を run header に記録する。同意がなければそれらの gate は未実施となり、採用しない。
5. **Diff 候補。** T3 は diff 候補ごとに B1、B2 の順で 1 回ずつ、同じ cohort の別の試験として行う。判定には各候補の最初に完了した T3 run を使う。
   採用する diff 候補は、自身の T3 run で操作 p95、配送、メモリのすべてに合格しなければならない。配送の定義の「T1–T4」は両方の T3 run を含み、どちらの T3 run で配送に失敗しても cohort は不合格とする。メモリと操作については、採用しない候補の T3 run は記録するが、採用候補の判定には使わない。
6. **PTY source の crash gate。** 専用の 5 回目の負荷試験（T5: 前面、60 秒、同じ負荷）で行い、30 秒の時点で terminal 2 の source を kill する。
   T5 は操作、resize、メモリ、配送の閾値には使わない。ただし T5 の terminal 1 と 3 の配送は byte 一致でなければならない。
   「hang しない」とは、kill から T5 の終了まで毎秒、app の main thread が harness の ping に 1 秒以内に応答することをいう。
7. **権限の状態。** run header に、harness の event 送信権限の状態（`CGPreflightPostEventAccess`）と Accessibility の状態を記録する。
   spike はこれらを変更しない。送信が拒否された場合、その run は harness の失敗とする。

## Amendment 2（2026-12-29、計測前）

Issue [#2575](https://github.com/duck8823/traceary/issues/2575)。最初の計測より前に追記したもので、SwiftUI の計測はまだ存在しない。

項目 1 は固定環境の変更である。候補の指名でも、規則の厳格化・明確化でもないため、上の変更規則には想定されていない。
toolchain の行に限った一度だけの例外として、ここに明示して記録する。閾値、fixture、標本数、定義、gate、採用規則は変えない。
項目 2 と 3 は手順を厳格化するだけである。

1. **Toolchain。** 基準の固定後に、計測機の開発ツールが更新された。toolchain の行を Xcode 27.3（27C47）、Swift 6.4.4 とする。
   machine、OS（macOS 27.2.1、build 26B131）、deployment target、build 設定は変えない。
   以前の toolchain では何も計測していないため、置き換える結果も、toolchain をまたいで比較する結果もない。
2. **Toolchain の記録。** build script は、使った toolchain を署名済みの app bundle に書き込み、harness はその値を run header に記録する。
   harness は既定値を持たず、操作者が入力した値も受け付けない。
3. **環境の確認。** harness は何かを起動する前に、bundle の toolchain と、実行中の OS の version と build を、この amendment と照合する。
   値がない場合や異なる場合は、harness の失敗として、計測の前に run を止める。この amendment は、以後の OS や toolchain の変更を認めない。
   そうした変更は再び変更規則の対象外となり、maintainer の個別の判断を必要とする。異なる環境の run を同じ cohort に含めることはなく、
   実施済みの run はすべて、そのまま記録と判定に残る。
