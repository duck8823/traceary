# SwiftUI Desktop spike の計測手順（計測前に固定）

[English](./desktop-swiftui-spike-protocol.md)

- Status: **手順を固定済み。SwiftUI の計測はまだ存在しない**
- 固定日: 2026-12-11
- Issue: [#2540](https://github.com/duck8823/traceary/issues/2540)。D0 [#2424](https://github.com/duck8823/traceary/issues/2424) と [#2414](https://github.com/duck8823/traceary/issues/2414) は open のまま
- 決定記録: [Desktop runtime observations ADR](../adr/2026-10-18-desktop-runtime-observations.ja.md)

この文書は SwiftUI spike の machine、候補、fixture、計測定義、閾値、採用規則を、
**SwiftUI の計測を一度も行う前に**固定する。この文書を merge した commit が手順の基準である。
最初の計測後は閾値・fixture・定義を変更しない。後からの変更は末尾に日付付き amendment として追記し、
以前の記述で計測した結果はその記述の下に残す。amendment で失敗結果を付け替えない。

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

候補依存の version は最初の計測より前に一度だけ解決し、source hash とともに run header へ記録する
（`Package.resolved` の内容と SHA-256）。解決済み version を変える場合は新しい cohort とし、以前の cohort を置き換えない。

display は内蔵の 1 枚だけである。2 枚目の display が用意されない限り multi-monitor gate は**未実施**のままとし、
合格扱いにも免除扱いにもしない。

## 候補

| 対象 | 候補 | ここで固定する注記 |
|---|---|---|
| App shell | SwiftUI `NavigationSplitView` + toolbar。Liquid Glass は control layer のみ | terminal と diff の content は不透明。Reduce Transparency と Increase Contrast で描画が変わること |
| Terminal renderer | A: [SwiftTerm](https://github.com/migueldeicaza/SwiftTerm) の `TerminalView`（AppKit `NSView`、MIT）を `NSViewRepresentable` で包み、Traceary 所有の PTY reader から入力する | upstream README は accessibility を既知の弱点としている。VoiceOver gate で判定する。PTY は daemon が所有するため、SwiftTerm 自身の `LocalProcess` は使わない |
| Diff view | B1: 行分割済みの SwiftUI `List`/`LazyVStack`。B2: 行ごとの属性を持つ AppKit `NSTextView`（TextKit 2） | web view は使わない。syntax highlight は spike の対象外 |

候補 A が correctness gate に失敗した場合は失敗を記録する。別の terminal 候補で続けるには、
その候補を**計測前に**名指しする日付付き amendment が必要である。証跡なしに候補を採用しない。

## Fixture（変更せず引き継ぐ）

各面を比較できるよう、記録済みの Electron / Wails の手順と揃える。

- 80x12 の terminal を 3 つ、各 scrollback 1,000 行
- terminal ごとの in-flight 上限 2 MiB
- 決定的 generator から terminal ごとに 1 MiB/s を 60 秒。送信した全 byte の SHA-256 を記録する
- resize 要求 200 回
- diff 入力 100,000 行と、明示的な 5,000 行 preview
- 分解済み Unicode の paste 文字列。以前の全文字列が記録されていないため、ここで固定する:
  `cafe` U+0301、空白、`か` U+3099（UTF-16 長 8、UTF-8 13 byte:
  `63 61 66 65 cc 81 20 e3 81 8b e3 82 99`）。Wails が U+00E9 に合成した U+0065 U+0301 の組を含む
- CJK 全角文字、絵文字 ZWJ 列、結合文字、罫線、alternate screen、256 色と truecolor の SGR を含む TUI fixture

fixture の入力はすべて spike branch 上の script で生成し、最初の計測前に run header へ hash を記録する。

## 計測定義

**起動。** harness による app 実行ファイルの `posix_spawn` から、最初の window の最初の frame が commit されるまで。
app は root view の最初の `onAppear` に続く `CATransaction` の completion block で `CACurrentMediaTime()` を記録し、
harness は両者を同じ `mach_absolute_time` 時間軸に変換する。新規 process で 5 回起動し、各値と nearest-rank p95
（n=5 では最大値）を報告する。cold cache の主張はしない。

**ネイティブ入力遅延。** key または paste event の `NSEvent.timestamp` から、その入力による view の変化を commit する
最初の `CATransaction` の完了まで（同じ時間軸）。input-to-commit であり、photon latency ではない。echo 入力は実 PTY を
通って fixture process から戻る。送った byte と echo された byte が一致した標本だけを数える。

**操作 p95。** 3 × 1 MiB/s の負荷中に取ったネイティブ入力遅延の標本と、diff view のスクロール 1 段ごとの標本
（scroll event の timestamp から新しい行を表示する commit まで）。面ごとに 200 標本以上。

**CPU。** app process と、それが起動する全 process（PTY の子とその子孫を除く）について、`proc_pid_rusage` の
累積 user+system CPU 時間を、起動 10 秒後に始まる 60 秒の idle window の開始時と終了時に取得する。
論理 CPU 1 個に対する百分率で報告する。

**RSS。** 同じ process 集合の `proc_pid_rusage` の `ri_phys_footprint` を、負荷実行中に毎秒取得する。
取得値の最大を報告する。これは全期間の peak ではなく、process を合算すると共有 page を二重に数えうる。

**Package size。** Release の `.app` bundle の通常ファイルの byte 数。報告のみで閾値は置かない。
記録済みの Electron / Wails の bundle は同等の build ではないためである。

**配送。** 負荷実行で、renderer が受け取った byte が送信 byte と一致し（SHA-256 一致）、terminal ごとの
in-flight 量が 2 MiB を一度も超えないこと。

## 閾値（変更せず引き継ぐ）

| 計測 | 閾値 |
|---|---|
| 5 回起動の起動 p95 | ≤ 3 秒 |
| 負荷中の操作 p95 | ≤ 100 ms |
| 60 秒の idle CPU 平均 | 論理 CPU 1 個の ≤ 5% |
| agent を除く app の合計 RSS | ≤ 1 GiB |
| 配送 | 100% byte 一致、上限超過なし |
| Resize | 200/200 の要求が `TIOCSWINSZ` として PTY に届き、fixture の子 process が最終サイズを観測する |

## Correctness gate

各 gate は合格・失敗・未実施のいずれかである。未実施を合格にしない。

| Gate | 合格条件 | 方法 |
|---|---|---|
| 日本語 IME の確定 | 確定した UTF-8 byte がちょうど一度 PTY に届く。marked text は inline 表示され、送信されない | 人（実 IME）。byte log は自動取得 |
| 日本語 IME の取消 | 取消で送信 byte が 0 | 人。byte log |
| 分解済み Unicode の paste | PTY の byte が fixture の byte と一致。正規化しない | 自動（pasteboard + paste 操作） |
| TUI/Unicode の描画 | TUI fixture について terminal buffer の cell が期待 grid と一致 | 自動の buffer 比較。人の目視で確認 |
| Clipboard へのコピー | コピーした選択範囲が期待文字列と一致 | 自動 |
| OSC 52 | PTY からの OSC 52 書き込みで pasteboard が変わらない | 自動 |
| Resize storm | 上の閾値行 | 自動 |
| 大量出力 | 上の配送と操作の閾値 | 自動 |
| Diff view | 5,000 行 preview を描画し、操作の閾値を満たす | 自動 |
| VoiceOver | sidebar、toolbar、terminal の focus、diff の行に到達でき、読み上げられる | 人 |
| Reduce Transparency / Increase Contrast | glass 面が不透明 / 高 contrast になる | 人の目視。設定変更を記録 |
| 閉じる・再度開く・menu | window を閉じると detach、再度開くと復元、Quit 後に app process が残らない | 人 + process 確認 |
| Sleep/wake | 物理的な sleep/wake の後、terminal の出力が byte 欠落なく再開する | 人（許可された物理 sleep） |
| Multi-monitor | window を display 間で移動しても描画が続く | 2 枚目の display が用意されない限り未実施 |

## 証跡

結果は `docs/adr/evidence/desktop-d0-swiftui-<date>.json` に記録する。内容は run 開始 UTC、spike の commit SHA、
`Package.resolved` の SHA-256、fixture の hash、上記の固定環境、全ての生標本、gate ごとの合格・失敗・未実施である。
人が行う gate は、観測者、日時、取得した byte log を記録する。合成 fixture 以外の transcript、credential、prompt、
terminal 内容は保存しない。

## 採用規則

名指しした terminal 候補と diff 候補を伴う SwiftUI を D1 に採用するのは、全ての自動 gate と全ての閾値が合格し、
人が行う gate がすべて合格した場合だけである。ただし multi-monitor は未実施のまま、その状態を記録してよい。
失敗またはそれ以外の未実施が一つでもあれば採用しない。結果はそのまま記録する。採用そのものは maintainer の判断として ADR に記録する。
