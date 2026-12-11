import Foundation

// Pure rules added by protocol Amendment 1 (docs/research/desktop-swiftui-spike-protocol.md).

// MARK: Item 2 — sample correlation and latency start

public enum InteractionMatch {
    /// The app's record for a harness sample id (first match wins).
    public static func event(for sampleId: Int64, in events: [[String: Any]]) -> [String: Any]? {
        events.first { $0.i64("harnessSampleId") == sampleId }
    }

    /// Latency from the harness's pre-post mach time to the app's commit.
    /// No record, an echo mismatch, no commit, or more than 1 s is a failed sample.
    public static func latency(startMach: UInt64, commitMach: UInt64?, found: Bool, echoMatched: Bool?,
                               deadlineMs: Double = TrialSchedule.failedSampleDeadlineMs,
                               toMs: (UInt64, UInt64) -> Double = MachTime.milliseconds) -> (latency: LatencyValue, failure: String?) {
        guard found else { return (.failed, "no app record for harness sample id") }
        guard echoMatched == true else { return (.failed, "echo mismatch") }
        guard let commit = commitMach else { return (.failed, "no commit") }
        let ms = toMs(startMach, commit)
        if ms > deadlineMs || ms < 0 { return (.failed, "no commit within 1 s") }
        return (.ms(ms), nil)
    }
}

// MARK: Item 3 — process set snapshots

/// The app's resource coalition enumerated at one point of a trial.
public struct CoalitionSnapshot: Codable, Sendable, Equatable {
    public enum Phase: String, Codable, Sendable { case start, end }
    public var phase: Phase
    public var mach: UInt64
    public var coalitionId: UInt64
    /// Every member of the coalition, fixture children included, with its path.
    public var members: [ProcessRecord]
    /// Set when enumeration failed; the snapshot is then not usable.
    public var failure: String?

    public var ok: Bool { failure == nil }

    /// Builds a snapshot and decides whether enumeration succeeded: the
    /// coalition ID must be known, and the app itself must be among the members.
    public static func make(phase: Phase, mach: UInt64, coalitionId: UInt64?, appPid: Int32,
                            enumerated: [ProcessRecord]) -> CoalitionSnapshot {
        guard let id = coalitionId, id != 0 else {
            return CoalitionSnapshot(phase: phase, mach: mach, coalitionId: 0, members: [],
                                     failure: "app resource coalition ID unavailable")
        }
        let members = enumerated.filter { $0.coalitionId == id }.sorted { $0.pid < $1.pid }
        var failure: String?
        if members.isEmpty {
            failure = "no process enumerated in coalition \(id)"
        } else if !members.contains(where: { $0.pid == appPid }) {
            failure = "app pid \(appPid) not enumerated in coalition \(id)"
        }
        return CoalitionSnapshot(phase: phase, mach: mach, coalitionId: id, members: members, failure: failure)
    }
}

public enum ProcessSetUnion {
    /// The measured process set: the union of the start and end members, minus
    /// PTY fixture children and their descendants. A pid in both keeps its
    /// start record.
    public static func measured(start: CoalitionSnapshot, end: CoalitionSnapshot,
                                fixtureExecutable: String) -> [ProcessRecord] {
        var byPid: [Int32: ProcessRecord] = [:]
        for p in end.members { byPid[p.pid] = p }
        for p in start.members { byPid[p.pid] = p }
        return ProcessSet.measured(all: Array(byPid.values), appCoalition: start.coalitionId,
                                   fixtureExecutable: fixtureExecutable)
    }
}

// MARK: Item 3 — CPU and memory state for the cohort

public enum MeasureState: String, Codable, Sendable { case executed, unexecuted }

/// CPU and memory for the cohort. They become unexecuted, never rerun, when
/// enumeration fails at a trial's end.
public struct CPUMemoryVerdict: Codable, Sendable, Equatable {
    public var state: MeasureState = .executed
    public var reasons: [String] = []
    public init() {}

    public mutating func markUnexecuted(_ reason: String) {
        state = .unexecuted
        reasons.append(reason)
    }
}

/// Per-second footprint readings by pid; the sum is taken over the measured
/// set only after the trial's end snapshot is known.
public struct FootprintSample: Codable, Sendable, Equatable {
    public var offsetSeconds: Double
    public var footprintByPid: [Int32: UInt64]
    public init(offsetSeconds: Double, footprintByPid: [Int32: UInt64]) {
        self.offsetSeconds = offsetSeconds; self.footprintByPid = footprintByPid
    }

    public func sum(over pids: Set<Int32>) -> UInt64 {
        footprintByPid.filter { pids.contains($0.key) }.values.reduce(0, +)
    }
}

public enum MemoryAccounting {
    public static let thresholdBytes: UInt64 = 1 << 30

    public static func maxSum(_ samples: [FootprintSample], over set: [ProcessRecord]) -> UInt64? {
        let pids = Set(set.map(\.pid))
        return samples.map { $0.sum(over: pids) }.max()
    }
}

// MARK: Item 4 — pasteboard gates

public enum PasteboardPolicy {
    /// Gates that overwrite the general pasteboard.
    public static let gates = ["Decomposed Unicode paste", "Clipboard copy", "OSC 52"]

    /// A run may execute the pasteboard gates only when the run header records
    /// a maintainer-agreed measurement window.
    public static func mayRun(agreedWindow: String?) -> Bool {
        !(agreedWindow?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
    }

    public static let unexecutedDetail = "no maintainer-agreed pasteboard window in the run header (Amendment 1 item 4)"
}

// MARK: Item 5 — diff candidates and delivery across T1–T4

/// A recorded trial run, as the judgement sees it.
public struct JudgedTrial: Sendable {
    public var complete: Bool
    public var trial: Evidence.TrialRecord
    public init(complete: Bool, trial: Evidence.TrialRecord) { self.complete = complete; self.trial = trial }
}

public enum CohortJudgement {
    public static let diffCandidates = ["B1", "B2"]
    public static let interactionThresholdMs: Double = 100

    /// Name of the T3 run for a candidate.
    public static func t3Name(_ candidate: String) -> String { "T3-\(candidate)" }

    /// Trials judged for delivery: T1, T2, both T3 runs, T4 (T5 is excluded).
    public static var deliveryTrials: [String] { ["T1", "T2"] + diffCandidates.map(t3Name) + ["T4"] }

    /// The first complete run of a trial is the one judged.
    public static func firstComplete(_ name: String, in runs: [JudgedTrial]) -> Evidence.TrialRecord? {
        runs.first { $0.complete && $0.trial.trial == name }?.trial
    }

    public static func deliveryOK(_ t: Evidence.TrialRecord?, terminals: Set<Int> = [0, 1, 2]) -> Bool {
        guard let t else { return false }
        let judged = t.delivery.filter { terminals.contains($0.terminal) }
        return judged.count == terminals.count && judged.allSatisfy { $0.byteExact && $0.capRespected }
    }

    /// Delivery for the cohort: a failure in any of T1, T2, T3-B1, T3-B2 or T4 fails it.
    public static func delivery(_ runs: [JudgedTrial]) -> (ok: Bool, failing: [String]) {
        let failing = deliveryTrials.filter { !deliveryOK(firstComplete($0, in: runs)) }
        return (failing.isEmpty, failing)
    }

    /// Each candidate judged on its own T3 run. Memory for a candidate uses T1,
    /// T2, T4 and its own T3 only; the other candidate's T3 is recorded, not used.
    public static func candidates(_ runs: [JudgedTrial], cpuMemory: CPUMemoryVerdict) -> [Evidence.DiffCandidateVerdict] {
        diffCandidates.map { c in
            let name = t3Name(c)
            let t3 = firstComplete(name, in: runs)
            var v = Evidence.DiffCandidateVerdict(candidate: c, judgedTrial: name)
            v.otherCandidateT3RecordedOnly = diffCandidates.filter { $0 != c }.map(t3Name)
            guard let t3 else { v.notes.append("no complete \(name) run"); return v }
            v.interactionP95Ms = t3.interactionP95Ms
            v.interactionOK = (t3.interactionP95Ms?.numeric ?? .infinity) <= interactionThresholdMs
            v.deliveryOK = deliveryOK(t3)
            if cpuMemory.state == .executed {
                let used = ["T1", "T2", "T4"].compactMap { firstComplete($0, in: runs) } + [t3]
                let peaks = used.map(\.maxFootprintBytes)
                if peaks.contains(where: { $0 == nil }) || used.count != 4 {
                    v.notes.append("memory incomplete for \(c)")
                } else {
                    let peak = peaks.compactMap { $0 }.max() ?? 0
                    v.maxFootprintBytes = peak
                    v.memoryOK = peak <= MemoryAccounting.thresholdBytes
                }
            } else {
                v.notes.append("memory unexecuted for the cohort")
            }
            v.passesOwnT3 = v.interactionOK == true && v.deliveryOK == true && v.memoryOK == true
            return v
        }
    }
}

// MARK: Item 6 — T5 PTY source crash run

public struct PingResult: Codable, Sendable, Equatable {
    public var offsetSeconds: Double
    public var sentMach: UInt64
    public var replyMach: UInt64?
    public var mainThread: Bool?
    public init(offsetSeconds: Double, sentMach: UInt64, replyMach: UInt64?, mainThread: Bool?) {
        self.offsetSeconds = offsetSeconds; self.sentMach = sentMach; self.replyMach = replyMach; self.mainThread = mainThread
    }
}

public enum PingWindow {
    public static let killOffset: Double = 30
    public static let killedTerminal = 1 // terminal 2, zero-based
    public static let deadlineMs: Double = 1000

    /// One ping at every whole second from the kill to the end of the load, both included.
    public static func schedule(killOffset: Double = killOffset, loadEnd: Double = TrialSchedule.loadSeconds) -> [Double] {
        stride(from: killOffset, through: loadEnd, by: 1).map { $0 }
    }

    /// Every scheduled ping must be answered by the main thread within 1 s.
    public static func evaluate(_ pings: [PingResult], schedule: [Double] = schedule(),
                                deadlineMs: Double = deadlineMs,
                                toMs: (UInt64, UInt64) -> Double = MachTime.milliseconds) -> (ok: Bool, failures: [String]) {
        var failures: [String] = []
        for offset in schedule {
            guard let p = pings.first(where: { abs($0.offsetSeconds - offset) < 1e-6 }) else {
                failures.append("\(offset) s: not sent"); continue
            }
            guard let reply = p.replyMach else { failures.append("\(offset) s: no reply"); continue }
            let ms = toMs(p.sentMach, reply)
            if ms > deadlineMs || ms < 0 { failures.append("\(offset) s: reply after \(ms) ms") }
            if p.mainThread != true { failures.append("\(offset) s: not answered on the main thread") }
        }
        return (failures.isEmpty, failures)
    }

    /// T5 verdict: terminal 2 shown disconnected, app alive, pings within 1 s,
    /// terminals 1 and 3 byte-exact with the cap respected.
    public static func crashGate(delivery: [Evidence.DeliveryRecord], disconnectedShown: Bool, appAlive: Bool,
                                 pings: (ok: Bool, failures: [String])) -> (ok: Bool, detail: String) {
        let survivors = Set([0, 1, 2]).subtracting([killedTerminal])
        var t = Evidence.TrialRecord(trial: "T5", foreground: true, loadStartMach: 0)
        t.delivery = delivery
        let deliveryOK = CohortJudgement.deliveryOK(t, terminals: survivors)
        let ok = disconnectedShown && appAlive && pings.ok && deliveryOK
        let detail = "disconnectedShown=\(disconnectedShown) appAlive=\(appAlive) survivorsByteExact=\(deliveryOK) "
            + "pingFailures=\(pings.failures.count)\(pings.failures.isEmpty ? "" : " " + pings.failures.prefix(5).joined(separator: "; "))"
        return (ok, detail)
    }
}

// MARK: Harness arguments

/// `spike-harness run` arguments. `--agreed-window` records the maintainer's
/// pasteboard agreement verbatim (Amendment 1 item 4); `--dry-run` parses and
/// prints the run header without launching the app or posting events.
public struct RunArguments: Equatable, Sendable {
    public var app: String
    public var fixtures: String
    public var out: String
    public var commit: String
    public var resolved: String
    public var agreedWindow: String?
    public var toolchain: String?
    public var dryRun = false

    public enum ParseError: Error, Equatable {
        case missing(String), unknown(String), noValue(String), removed(String)
    }

    public static func parse(_ args: [String]) throws -> RunArguments {
        var values: [String: String] = [:]
        var dryRun = false
        let valued: Set<String> = ["--app", "--fixtures", "--out", "--commit", "--resolved", "--agreed-window", "--toolchain"]
        var i = 0
        while i < args.count {
            let a = args[i]
            if a == "--dry-run" { dryRun = true; i += 1; continue }
            // Amendment 1 item 5: both candidates run in every cohort.
            if a == "--diff-candidate" { throw ParseError.removed(a) }
            guard valued.contains(a) else { throw ParseError.unknown(a) }
            guard i + 1 < args.count, !args[i + 1].hasPrefix("--") else { throw ParseError.noValue(a) }
            values[a] = args[i + 1]
            i += 2
        }
        func need(_ k: String) throws -> String {
            guard let v = values[k] else { throw ParseError.missing(k) }
            return v
        }
        return RunArguments(app: try need("--app"), fixtures: try need("--fixtures"), out: try need("--out"),
                            commit: try need("--commit"), resolved: try need("--resolved"),
                            agreedWindow: values["--agreed-window"], toolchain: values["--toolchain"], dryRun: dryRun)
    }
}

// MARK: Pre-load correlation self-check

/// Before idle CPU and every trial window, one tagged probe key is posted to
/// each terminal (outside every measurement window, never a sample). The app
/// must report that exact id with a commit within 1 s. Anything else is an
/// instrument defect and aborts the run as a harness failure, so it can never
/// surface as a gate failure in the judged first complete run. Unmatched
/// samples inside trials are not affected: they stay +inf.
public enum CorrelationSelfCheck {
    public enum Outcome: String, Codable, Sendable { case matched, untagged, wrongId, noReply, noCommitWithin1s }

    public struct Result: Codable, Sendable, Equatable {
        /// "terminal N" for a key probe, "diff B1" / "diff B2" for a scroll probe.
        public var probe: String
        public var terminal: Int?
        public var candidate: String?
        public var postedId: Int64
        public var startMach: UInt64
        public var reportedIds: [Int64]
        public var commitMach: UInt64?
        public var latencyMs: Double?
        public var outcome: Outcome
        public var ok: Bool { outcome == .matched }
    }

    /// Recorded in the run header; `planned` is written before anything runs.
    public struct Record: Codable, Sendable, Equatable {
        public var planned = "one tagged probe key per terminal (idle fixtures) after spawn and raw-mode readback, then one tagged scroll event on the diff pane per candidate (B1, then B2), before idle CPU and any trial window; each probe is posted only after the app confirms readiness (window key and frontmost, target first responder or diff candidate mounted with the event location at its centre) within 3 s, else harness failure; exact id with a commit within 1 s required; otherwise harness failure"
        public var results: [Result] = []
        /// Readiness handshake answer before each probe was posted.
        public var readiness: [Readiness.Report] = []
        public var passed: Bool?
        public var failure: String?
        public init() {}
    }

    public static let deadlineMs: Double = 1000

    /// Evaluates one key probe against the app's `inputSample` records.
    public static func evaluate(terminal: Int, postedId: Int64, startMach: UInt64, events: [[String: Any]],
                                deadlineMs: Double = deadlineMs,
                                toMs: (UInt64, UInt64) -> Double = MachTime.milliseconds) -> Result {
        var r = evaluate(probe: "terminal \(terminal + 1)", postedId: postedId, startMach: startMach,
                         events: events.filter { $0.int("terminal") == terminal }, deadlineMs: deadlineMs, toMs: toMs)
        r.terminal = terminal
        return r
    }

    /// Evaluates one scroll probe against the app's `scrollSample` records
    /// for a diff candidate. Same rule as the key probe.
    public static func evaluateScroll(candidate: String, postedId: Int64, startMach: UInt64, events: [[String: Any]],
                                      deadlineMs: Double = deadlineMs,
                                      toMs: (UInt64, UInt64) -> Double = MachTime.milliseconds) -> Result {
        var r = evaluate(probe: "diff \(candidate)", postedId: postedId, startMach: startMach,
                         events: events.filter { $0.str("candidate") == candidate }, deadlineMs: deadlineMs, toMs: toMs)
        r.candidate = candidate
        return r
    }

    private static func evaluate(probe: String, postedId: Int64, startMach: UInt64, events mine: [[String: Any]],
                                 deadlineMs: Double, toMs: (UInt64, UInt64) -> Double) -> Result {
        let ids = mine.map { $0.i64("harnessSampleId") ?? 0 }
        var r = Result(probe: probe, terminal: nil, candidate: nil, postedId: postedId, startMach: startMach,
                       reportedIds: ids, commitMach: nil, latencyMs: nil, outcome: .noReply)
        if let e = mine.first(where: { $0.i64("harnessSampleId") == postedId }) {
            r.commitMach = e.u64("commitMach")
            if let c = r.commitMach {
                let ms = toMs(startMach, c)
                r.latencyMs = ms
                r.outcome = ms >= 0 && ms <= deadlineMs ? .matched : .noCommitWithin1s
            } else {
                r.outcome = .noCommitWithin1s
            }
        } else if ids.contains(0) {
            r.outcome = .untagged
        } else if !ids.isEmpty {
            r.outcome = .wrongId
        }
        return r
    }

    /// Probes a complete self-check must contain, in order.
    public static var expectedProbes: [String] {
        (1...3).map { "terminal \($0)" } + CohortJudgement.diffCandidates.map { "diff \($0)" }
    }

    /// The harness-failure reason, or nil when every expected probe matched.
    public static func failure(_ results: [Result], expected: [String] = expectedProbes) -> String? {
        let missing = expected.filter { p in !results.contains { $0.probe == p } }
        if !missing.isEmpty { return "self-check incomplete: missing \(missing.joined(separator: ", "))" }
        let bad = results.filter { !$0.ok }
        guard !bad.isEmpty else { return nil }
        return "input correlation self-check failed: " + bad.map {
            "\($0.probe) posted id \($0.postedId): \($0.outcome.rawValue) (reported ids \($0.reportedIds))"
        }.joined(separator: "; ")
    }
}
