# SwiftUI Desktop spike protocol (fixed before measurement)

[日本語](./desktop-swiftui-spike-protocol.ja.md)

- Status: **Fixed protocol; no SwiftUI measurement exists yet**
- Date fixed: 2026-12-11
- Issue: [#2540](https://github.com/duck8823/traceary/issues/2540); D0 [#2424](https://github.com/duck8823/traceary/issues/2424) and [#2414](https://github.com/duck8823/traceary/issues/2414) stay open
- Decision record: [Desktop runtime observations ADR](../adr/2026-10-18-desktop-runtime-observations.md)

This document fixes the machine, candidates, fixtures, measurement definitions,
thresholds and adoption rule for the SwiftUI spike **before any SwiftUI
measurement**. The commit that merges this document is the **protocol baseline**.

## Change and rerun rules

- Adoption is judged only against the baseline text: its fixtures, definitions
  and thresholds. No later text relaxes them.
- An amendment is dated and appended at the end. It may only name an additional
  candidate before that candidate is measured, or tighten or clarify a rule. It
  never loosens a threshold, a fixture, a sample count or a definition.
- A **cohort** is one resolved build: spike commit plus `Package.resolved`.
  Every run of every cohort is recorded, including failed and aborted runs.
- A cohort is judged by its **first complete run** of each gate. There is no
  best-of selection and no rerun until a gate passes.
- A run may be repeated only when the harness itself failed before producing a
  measurement (for example the harness crashed at launch). The aborted run and
  its cause stay recorded. A run that produced a measurement is never discarded.
- A failed result is never re-labelled by an amendment or a later cohort. A new
  cohort can pass on its own first complete runs; the earlier failure stays.

## Why a new spike

The maintainer chose a native macOS SwiftUI app with HIG Liquid Glass on
2026-12-11. The recorded Electron and Wails v2 measurements stay as evidence for
those runtimes; they do not qualify SwiftUI, a native terminal renderer or a
native diff view. No D0 gate is passed by the framework decision itself.

## Fixed environment

| Item | Value |
|---|---|
| Machine | Apple M4, 10 cores (10 logical), 16 GiB RAM, one built-in display |
| OS | macOS 27.2.1 (build 26B131), arm64 |
| Toolchain | Xcode 27.2 (27B52), Swift 6.4.2 |
| Deployment target | macOS 26.0 |
| Build | Release configuration, ad-hoc signed, hardened runtime on, App Sandbox on |
| Spike location | An unmerged branch `spike/desktop-swiftui`; never merged and never imported by production packages |

Candidate dependency versions are resolved once and committed to the spike
branch (`Package.resolved` and its SHA-256 in the run header) **before** the
first measurement. Changing a resolved version starts a new cohort.

Only one built-in display exists. The multi-monitor gate stays **unexecuted**
unless a second display is supplied; it is never marked passed or waived.

## Candidates

| Surface | Candidate | Notes fixed now |
|---|---|---|
| App shell | SwiftUI `NavigationSplitView` + toolbar, Liquid Glass on the control layer only | Terminal and diff content are opaque. Reduce Transparency and Increase Contrast must change the rendering. |
| Terminal renderer | A: [SwiftTerm](https://github.com/migueldeicaza/SwiftTerm) `TerminalView` (AppKit `NSView`, MIT licence) in `NSViewRepresentable`, fed by a spike-owned raw PTY reader | Its upstream README describes it as advanced "modulo Selection/Accessibility"; the VoiceOver gate decides. Its own `LocalProcess` is not used, because the daemon owns PTYs in the product. |
| Diff view | B1: SwiftUI `List`/`LazyVStack` of pre-split lines; B2: AppKit `NSTextView` (TextKit 2) with per-line attributes | No web view. Syntax highlighting is not part of the spike. |

If candidate A fails a correctness gate, the failure is recorded. The spike may
continue with a further terminal candidate only through an amendment that names
it **before** it is measured. Candidates are never adopted without evidence.

## Fixtures

Carried over from the recorded Electron/Wails protocol:

- three terminals at 80x12, 1,000-line scrollback each, each on a **raw** PTY
  (no `ONLCR` or other output translation), so delivered bytes are comparable
- a 2 MiB in-flight cap per terminal
- a load of 1 MiB/s per terminal for 60 seconds from a deterministic generator,
  with the SHA-256 of every byte sent recorded
- 200 resize requests at a fixed 150 ms cadence, each with a bounded request
  identity; the storm is never slowed
- 100,000 generated diff input lines with an explicit 5,000-line preview
- four load trials, each 60 s of the full 3 × 1 MiB/s load, run in this order;
  every measurement window starts 5 s after the load starts and ends no later
  than 5 s before it ends:
  - **T1 foreground terminal input**: interaction samples for the terminal
  - **T2 foreground resize**: the resize storm
  - **T3 foreground diff scroll**: interaction samples for the diff view
  - **T4 background resize**: the window minimized, the resize storm
  Foreground means the app is active and its window is key, sampled every
  second. App Nap and activity state are recorded, not suppressed by the spike
  unless the product would do the same

New for this spike, fixed now:

- a decomposed Unicode paste string, because the earlier full string was not
  recorded: `cafe` U+0301, a space, `か` U+3099 (UTF-16 length 8, UTF-8
  13 bytes: `63 61 66 65 cc 81 20 e3 81 8b e3 82 99`). It contains the same
  U+0065 U+0301 pair that Wails composed to U+00E9
- a TUI fixture with CJK wide characters, an emoji ZWJ sequence, combining marks,
  box drawing, the alternate screen, 256-colour and truecolor SGR

All fixture inputs are generated by a script on the spike branch and hashed in
the run header before the first measurement.

## Measurement definitions

All times use `mach_absolute_time` converted with `mach_timebase_info`.

**Launch.** The harness launches the app through LaunchServices
(`NSWorkspace.openApplication`, a new instance each time) so the app gets its
own resource coalition. The run header records the coalition IDs of the harness
and the app; if they are equal, the run is a harness failure.

**Startup.** From the harness's `mach_absolute_time` immediately before the
launch call to the
first window's first commit: the app records `CACurrentMediaTime()` in the
completion block of the `CATransaction` that follows the root view's first
`onAppear`. This is a commit, not a displayed frame. Five fresh-process launches;
report each value and the nearest-rank p95 (at n=5, the maximum). No cold-cache
claim.

**Input injection.** Automated input is a `CGEvent` posted to the app's process
(`CGEventPostToPid`); the harness sets the event timestamp to its
`mach_absolute_time` immediately before posting, and that is the start time.
Paste is the Command-V key event after the fixture string is placed on the
pasteboard; diff scrolling is a scroll-wheel `CGEvent`. The spike exposes a
test-only command to focus terminal N; the harness waits for the focus change to
commit before posting and does not time it. Human input (IME) uses the received
`NSEvent.timestamp`.

**Native input latency.** From the input event's timestamp to the completion of
the first `CATransaction` that commits the view change caused by that input.
This is input-to-commit, not photon latency. Echo input goes through a raw PTY
to a fixture process and back.

**Interaction p95.** Measured per surface, each judged on its own:

- terminal (T1): **400** input samples, one every 125 ms overall, rotating over
  the three terminals in order, from 5 s to 55 s of the load
- diff (T3): **400** scroll steps in the 5,000-line preview, one every 125 ms,
  from 5 s to 55 s of the load, from the scroll event timestamp to the commit
  that shows the new rows

A sample whose echo does not match the sent bytes, or that has no commit within
1 s, is a **failed sample** and enters the p95 as +∞. The sample count is fixed;
no sample is dropped.

**CPU.** Cumulative user+system CPU time from `proc_pid_rusage` (Mach time units,
converted with the timebase) for every process in the app's resource coalition,
which includes XPC services launched for it. PTY fixture children and their
descendants are excluded. The spike's PTY reader runs inside the app and is
counted. The idle window is 60 s, starting 10 s after startup, with the three
terminals attached and no output. Reported as percent of one logical CPU.

**Memory.** `ri_phys_footprint` from `proc_pid_rusage` for the same process set,
sampled every second during T1–T4; report the maximum sampled sum.
This replaces the sampled RSS the earlier protocol used and is judged against
the same 1 GiB threshold. It is not an all-time peak.

**Package size.** Regular-file bytes of the Release `.app` bundle. Reported only;
no threshold, because the recorded Electron/Wails bundles are not equivalent
builds.

**Delivery.** For each of T1–T4: bytes received by the renderer equal bytes
sent (SHA-256 match), and the in-flight count per terminal never exceeds 2 MiB.

**Resize.** In T2 and T4, 200 requests at 150 ms start 5 s after the load
starts and end by 35 s. Each request carries its identity; the app acknowledges it from the
main thread with the bounds it applied, and the PTY receives `TIOCSWINSZ` with
that size. Request, applied bounds, comparison and acknowledgement come from the
same capture. A missing, duplicate or out-of-order acknowledgement, or one later
than 1 s after its request, is a failure.

## Thresholds

The first four rows are carried over unchanged from the recorded protocol. The
last two are added here and only make the gate stricter.

| Measure | Threshold |
|---|---|
| Startup p95 over five launches | ≤ 3 s |
| Interaction p95 under load, per surface | ≤ 100 ms |
| Idle CPU mean over 60 s | ≤ 5% of one logical CPU |
| Total app memory, agents excluded | ≤ 1 GiB (`ri_phys_footprint`) |
| Delivery, T1–T4 | 100% byte-exact, cap never exceeded |
| Resize, T2 and T4 | 200/200 acknowledged per the resize definition |

## Correctness gates

Each gate is pass, fail, or unexecuted. Unexecuted is never pass.

| Gate | Pass condition | How |
|---|---|---|
| Japanese IME commit | The PTY receives exactly the committed UTF-8 bytes once; marked text is shown inline and never sent | Human (real IME), byte log captured automatically |
| Japanese IME cancel | Cancel sends zero bytes | Human, byte log |
| Decomposed Unicode paste | PTY bytes equal the fixture bytes; no normalization | Automated |
| TUI/Unicode rendering | Terminal buffer cells equal the expected grid for the TUI fixture | Automated buffer comparison; human visual confirmation |
| Clipboard copy | Copied selection equals the expected text | Automated |
| OSC 52 | An OSC 52 write from the PTY does not change the pasteboard | Automated |
| Resize storm | Resize threshold, T2 and T4 | Automated |
| Large output | Delivery threshold T1–T4; terminal interaction threshold (T1) | Automated |
| Diff view | 5,000-line preview renders; diff interaction threshold met (T3) | Automated |
| PTY source crash | Killing the PTY reader's source mid-load shows a disconnected state; the app does not crash or hang; other terminals keep delivering | Automated |
| App crash and relaunch | After `SIGKILL` of the app, relaunch starts cleanly and shows no stale live state | Automated |
| VoiceOver | Sidebar, toolbar, terminal focus and diff rows are reachable and announced | Human |
| Reduce Transparency / Increase Contrast | Glass surfaces become opaque / high contrast | Human visual, settings change recorded |
| Close/reopen and menus | Window close detaches; reopen restores; Quit leaves no app process | Human + process check |
| Sleep/wake | After a physical sleep/wake, terminals resume output with no lost bytes | Human (authorized physical sleep) |
| Multi-monitor | Window moves between displays and keeps rendering | Human; unexecuted unless a second display is supplied |

Daemon crash recovery with real host agents belongs to #2471/#2464 and is not
claimed here; the two crash gates above cover only the UI side.

## Evidence

Results go to `docs/adr/evidence/desktop-d0-swiftui-<date>.json` with: run start
UTC, spike commit SHA, `Package.resolved` SHA-256, fixture hashes, the fixed
environment above, every run (including aborted ones and their causes), every
raw sample, coalition IDs, foreground/background and App Nap state per trial, and pass, fail or
unexecuted per gate. Human gates record who observed, when, and the captured
byte log. No transcript, credential, prompt or terminal content beyond the
synthetic fixtures is stored.

## Adoption rule

SwiftUI with a named terminal and diff candidate is adopted for D1 only when, in
one cohort's first complete runs, every threshold and every gate in the table
above passes. Any fail or unexecuted gate, including multi-monitor, means no
adoption, and the result is recorded as is. This protocol grants no exception.
Proceeding with a gate unexecuted is a separate maintainer decision recorded,
dated, in the ADR; it does not change the gate's state, which stays unexecuted
in D0. The adoption itself is also a maintainer decision recorded in the ADR.

## Amendment 1 (2026-12-11, before any measurement)

Issue [#2544](https://github.com/duck8823/traceary/issues/2544). Appended
before the first measurement; it only clarifies or tightens the baseline. The
first spike build (commit `5ac2be9b` on `spike/desktop-swiftui`, no measurement
taken) prompted items 1–4.

1. **Raw PTY.** On Darwin `cfmakeraw` clears `OPOST` but leaves the `ONLCR` bit
   set; with `OPOST` off no output translation happens. "Raw PTY (no `ONLCR`
   or other output translation)" means `OPOST`, `ICANON` and `ECHO` are clear on
   the PTY, verified on each terminal before the load starts. A terminal that
   fails this check aborts the run as a harness failure.
2. **Latency start time.** The start of every injected sample is the harness's
   own `mach_absolute_time` recorded immediately before `CGEventPostToPid`,
   whatever timestamp the delivered event carries. The app's commit time is
   read on the same clock. This includes event delivery time and is never
   shorter than the baseline definition. The value the app observes in
   `NSEvent.timestamp` is recorded beside it for diagnosis only.
3. **Process set.** The app's resource coalition is enumerated with a
   `proc_pidinfo` flavor that the public SDK does not declare. The run header
   records the coalition ID and every member PID with its executable path at
   the start and end of each trial; the process set is the union of both. If
   enumeration fails at a trial's start, the run is a harness failure. If it
   fails at a trial's end, after other measurements exist, the run is not
   repeated: its other results stand, and CPU and memory are unexecuted for that
   cohort.
4. **Pasteboard.** The paste, clipboard and OSC 52 gates overwrite the general
   pasteboard. They run only when the maintainer has agreed to a measurement
   window, and the run header records that agreement. Without that agreement
   those gates are unexecuted, which means no adoption.
5. **Diff candidates.** T3 runs once per diff candidate, B1 then B2, each a
   separate trial in the same cohort; the first complete T3 run of each
   candidate is the one judged. The adopted diff candidate must pass on its own
   T3 run: interaction p95, delivery and memory. "T1–T4" in the delivery
   definition includes both T3 runs, so a delivery failure in either T3 run
   fails the cohort. For memory and interaction, the T3 run of the candidate not
   adopted is recorded but not used to judge the adopted candidate.
6. **PTY source crash gate.** It runs in its own fifth load run (T5: foreground,
   60 s, same load), with the source of terminal 2 killed at 30 s. T5 is not
   used for interaction, resize, memory or delivery thresholds; delivery for
   terminals 1 and 3 in T5 must still be byte-exact. "Does not hang" means the
   app's main thread answers a harness ping within 1 s at every second from the
   kill to the end of T5.
7. **Permission state.** The run header records the harness's post-event
   permission state (`CGPreflightPostEventAccess`) and Accessibility state. The
   spike never changes them; if posting is denied, the run is a harness failure.

## Amendment 2 (2026-12-29, before any measurement)

Issue [#2575](https://github.com/duck8823/traceary/issues/2575). Appended
before the first measurement; no SwiftUI measurement exists yet.

Item 1 is a change of the fixed environment. It names no candidate and it is
not a tightening or a clarification, so the change rules above do not provide
for it; it is recorded here openly as a one-time exception for the toolchain row
only. Thresholds, fixtures, sample counts, definitions, gates and the adoption
rule are unchanged. Items 2 and 3 only tighten the protocol.

1. **Toolchain.** The measurement machine's developer tools were updated after
   the baseline. The toolchain row is now Xcode 27.3 (27C47), Swift 6.4.4. The
   machine, OS (macOS 27.2.1, build 26B131), deployment target and build
   settings are unchanged. Nothing was measured with the earlier toolchain, so
   no result is replaced or compared across toolchains.
2. **Recorded toolchain.** The build script writes the toolchain it used into
   the signed app bundle, and the harness records that value in the run header.
   The harness has no default and accepts no value typed by the operator.
3. **Environment check.** Before launching anything, the harness compares the
   bundle's toolchain and the running OS version and build with this amendment.
   A missing or different value stops the run before any measurement, as a
   harness failure. This amendment permits no later OS or toolchain change:
   such a change is again outside the change rules and needs its own maintainer
   decision. Runs from different environments never share a cohort, and every
   run already taken stays recorded and judged as it is.
