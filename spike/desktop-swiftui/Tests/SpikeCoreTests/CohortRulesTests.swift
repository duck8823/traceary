import Darwin
import Foundation
import Testing
@testable import SpikeCore

// Amendment 1 rules, with synthetic data only. Nothing here launches the app,
// posts an event or takes a measurement.

/// Test clock: one tick is one millisecond.
private func ms(_ a: UInt64, _ b: UInt64) -> Double { Double(Int64(b) - Int64(a)) }

private func rec(_ pid: Int32, _ ppid: Int32, _ name: String, coalition: UInt64 = 7) -> ProcessRecord {
    ProcessRecord(pid: pid, ppid: ppid, coalitionId: coalition, executableName: name, executablePath: "/x/\(name)")
}

@Suite struct InteractionMatchTests {
    @Test("events are matched by harness sample id, not by timestamp")
    func matchById() {
        let events: [[String: Any]] = [
            ["harnessSampleId": NSNumber(value: Int64(4)), "commitMach": NSNumber(value: UInt64(90))],
            ["harnessSampleId": NSNumber(value: Int64(5)), "commitMach": NSNumber(value: UInt64(120))],
        ]
        #expect(InteractionMatch.event(for: 5, in: events)?.u64("commitMach") == 120)
        #expect(InteractionMatch.event(for: 6, in: events) == nil)
    }

    @Test("latency starts at the harness pre-post time; failures enter as +inf")
    func latencyStart() {
        let ok = InteractionMatch.latency(startMach: 1_000, commitMach: 1_040, found: true, echoMatched: true, toMs: ms)
        #expect(ok.latency == .ms(40) && ok.failure == nil)
        #expect(InteractionMatch.latency(startMach: 1_000, commitMach: nil, found: false, echoMatched: nil, toMs: ms).latency == .failed)
        #expect(InteractionMatch.latency(startMach: 1_000, commitMach: 1_010, found: true, echoMatched: false, toMs: ms).failure == "echo mismatch")
        #expect(InteractionMatch.latency(startMach: 1_000, commitMach: 2_001, found: true, echoMatched: true, toMs: ms).failure == "no commit within 1 s")
        #expect(InteractionMatch.latency(startMach: 1_000, commitMach: 999, found: true, echoMatched: true, toMs: ms).latency == .failed)
    }
}

@Suite struct ProcessSnapshotTests {
    @Test("snapshot fails without a coalition ID or when the app is not enumerated")
    func snapshotFailures() {
        let members = [rec(100, 1, "TracearySpike"), rec(101, 100, "spike-fixture")]
        #expect(CoalitionSnapshot.make(phase: .start, mach: 1, coalitionId: nil, appPid: 100, enumerated: members).ok == false)
        #expect(CoalitionSnapshot.make(phase: .start, mach: 1, coalitionId: 7, appPid: 100, enumerated: []).ok == false)
        #expect(CoalitionSnapshot.make(phase: .end, mach: 1, coalitionId: 7, appPid: 999, enumerated: members).ok == false)
        let good = CoalitionSnapshot.make(phase: .start, mach: 1, coalitionId: 7, appPid: 100,
                                          enumerated: members + [rec(300, 1, "other", coalition: 8)])
        #expect(good.ok)
        #expect(good.members.map(\.pid) == [100, 101])
        #expect(good.members.allSatisfy { $0.executablePath != nil })
    }

    @Test("process set is the union of start and end, fixture subtree excluded")
    func union() {
        let start = CoalitionSnapshot.make(phase: .start, mach: 1, coalitionId: 7, appPid: 100, enumerated: [
            rec(100, 1, "TracearySpike"), rec(101, 100, "spike-fixture"), rec(102, 101, "sh"), rec(103, 1, "xpc.early"),
        ])
        let end = CoalitionSnapshot.make(phase: .end, mach: 2, coalitionId: 7, appPid: 100, enumerated: [
            rec(100, 1, "TracearySpike"), rec(104, 1, "xpc.late"),
        ])
        let set = ProcessSetUnion.measured(start: start, end: end, fixtureExecutable: "spike-fixture")
        #expect(set.map(\.pid) == [100, 103, 104])
    }

    @Test("memory sums only the measured union, per second")
    func memorySum() {
        let samples = [
            FootprintSample(offsetSeconds: 1, footprintByPid: [100: 10, 101: 500, 103: 5]),
            FootprintSample(offsetSeconds: 2, footprintByPid: [100: 12, 104: 7, 999: 1_000]),
        ]
        let set = [rec(100, 1, "a"), rec(103, 1, "b"), rec(104, 1, "c")]
        #expect(MemoryAccounting.maxSum(samples, over: set) == 19)
    }

    @Test("end enumeration failure marks CPU and memory unexecuted, keeping every reason")
    func unexecutedMarking() {
        var v = CPUMemoryVerdict()
        #expect(v.state == .executed)
        v.markUnexecuted("T2: end failed")
        v.markUnexecuted("T4: end failed")
        #expect(v.state == .unexecuted)
        #expect(v.reasons == ["T2: end failed", "T4: end failed"])
    }
}

@Suite struct PasteboardPolicyTests {
    @Test("pasteboard gates need a recorded agreed window")
    func agreement() {
        #expect(PasteboardPolicy.mayRun(agreedWindow: nil) == false)
        #expect(PasteboardPolicy.mayRun(agreedWindow: "  ") == false)
        #expect(PasteboardPolicy.mayRun(agreedWindow: "2026-12-12 10:00-11:00 JST, approved by maintainer"))
        #expect(Set(PasteboardPolicy.gates) == ["Decomposed Unicode paste", "Clipboard copy", "OSC 52"])
    }

    @Test("run arguments: agreed window and dry run are parsed; --diff-candidate is removed")
    func arguments() throws {
        let base = ["--app", "A.app", "--fixtures", "f", "--out", "o.json", "--commit", "abc", "--resolved", "P.resolved"]
        let plain = try RunArguments.parse(base)
        #expect(plain.agreedWindow == nil && plain.dryRun == false)
        let full = try RunArguments.parse(base + ["--agreed-window", "window text", "--dry-run"])
        #expect(full.agreedWindow == "window text" && full.dryRun)
        #expect(throws: RunArguments.ParseError.removed("--diff-candidate")) { try RunArguments.parse(base + ["--diff-candidate", "B1"]) }
        #expect(throws: RunArguments.ParseError.missing("--commit")) {
            try RunArguments.parse(["--app", "A", "--fixtures", "f", "--out", "o", "--resolved", "r"])
        }
        #expect(throws: RunArguments.ParseError.noValue("--agreed-window")) { try RunArguments.parse(base + ["--agreed-window"]) }
    }
}

@Suite struct DiffCandidateSplitTests {
    private func delivery(ok: Bool, terminals: [Int] = [0, 1, 2]) -> [Evidence.DeliveryRecord] {
        terminals.map {
            Evidence.DeliveryRecord(terminal: $0, sentBytes: 10, sentSHA256: "s", deliveredBytes: 10,
                                    deliveredSHA256: ok ? "s" : "x", maxInFlight: 1, cap: 2, byteExact: ok, capRespected: true)
        }
    }

    private func trial(_ name: String, p95: Double? = nil, mem: UInt64 = 100, ok: Bool = true) -> Evidence.TrialRecord {
        var t = Evidence.TrialRecord(trial: name, foreground: name != "T4", loadStartMach: 0)
        t.delivery = delivery(ok: ok)
        t.maxFootprintBytes = mem
        if let p95 { t.interactionP95Ms = .ms(p95) }
        return t
    }

    private var cohort: [JudgedTrial] {
        [trial("T1", p95: 20), trial("T2"), trial("T3-B1", p95: 150, mem: 2 << 30), trial("T3-B2", p95: 40), trial("T4")]
            .map { JudgedTrial(complete: true, trial: $0) }
    }

    @Test("each candidate is judged on its own T3; the other T3's memory is not used")
    func split() {
        let v = CohortJudgement.candidates(cohort, cpuMemory: CPUMemoryVerdict())
        #expect(v.map(\.candidate) == ["B1", "B2"])
        #expect(v[0].judgedTrial == "T3-B1" && v[0].otherCandidateT3RecordedOnly == ["T3-B2"])
        #expect(v[0].interactionOK == false && v[0].memoryOK == false && v[0].passesOwnT3 == false)
        // B1's 2 GiB T3 does not count against B2.
        #expect(v[1].interactionOK == true && v[1].memoryOK == true && v[1].maxFootprintBytes == 100 && v[1].passesOwnT3)
    }

    @Test("delivery fails the cohort when either T3 run fails; T5 is not judged")
    func deliveryAcrossBothT3() {
        #expect(CohortJudgement.delivery(cohort).ok)
        var runs = cohort
        runs[2].trial.delivery = delivery(ok: false)
        #expect(CohortJudgement.delivery(runs) == (false, ["T3-B1"]) )
        var withT5 = cohort
        var t5 = trial("T5", ok: false)
        t5.excludedFromThresholds = true
        withT5.append(JudgedTrial(complete: true, trial: t5))
        #expect(CohortJudgement.delivery(withT5).ok)
    }

    @Test("the first complete run of a trial is the one judged")
    func firstComplete() {
        let aborted = JudgedTrial(complete: false, trial: trial("T3-B2", p95: 10))
        let later = JudgedTrial(complete: true, trial: trial("T3-B2", p95: 60))
        let again = JudgedTrial(complete: true, trial: trial("T3-B2", p95: 5))
        #expect(CohortJudgement.firstComplete("T3-B2", in: [aborted, later, again])?.interactionP95Ms == .ms(60))
    }

    @Test("memory is not judged when CPU and memory are unexecuted")
    func memoryUnexecuted() {
        var cm = CPUMemoryVerdict()
        cm.markUnexecuted("T1: end failed")
        let v = CohortJudgement.candidates(cohort, cpuMemory: cm)
        #expect(v.allSatisfy { $0.memoryOK == nil && !$0.passesOwnT3 })
    }
}

@Suite struct PingWindowTests {
    @Test("one ping per second from the kill at 30 s to the end at 60 s")
    func schedule() {
        let s = PingWindow.schedule()
        #expect(s.count == 31 && s.first == 30 && s.last == 60)
    }

    private func pings(_ latencies: [Double?], mainThread: Bool = true) -> [PingResult] {
        zip(PingWindow.schedule(), latencies).map { offset, l in
            let sent = UInt64(offset * 1000)
            return PingResult(offsetSeconds: offset, sentMach: sent, replyMach: l.map { sent + UInt64($0) },
                              mainThread: l == nil ? nil : mainThread)
        }
    }

    @Test("every scheduled ping must be answered on the main thread within 1 s")
    func evaluate() {
        let n = PingWindow.schedule().count
        #expect(PingWindow.evaluate(pings(Array(repeating: 3, count: n)), toMs: ms).ok)
        var late = Array<Double?>(repeating: 3, count: n)
        late[10] = 1_001
        #expect(PingWindow.evaluate(pings(late), toMs: ms).failures == ["40.0 s: reply after 1001.0 ms"])
        var missing = Array<Double?>(repeating: 3, count: n)
        missing[0] = nil
        #expect(PingWindow.evaluate(pings(missing), toMs: ms).failures == ["30.0 s: no reply"])
        #expect(PingWindow.evaluate(Array(pings(Array(repeating: 3, count: n)).dropLast()), toMs: ms).failures == ["60.0 s: not sent"])
        #expect(PingWindow.evaluate(pings(Array(repeating: 3, count: n), mainThread: false), toMs: ms).failures.count == n)
    }

    @Test("crash gate needs terminals 1 and 3 byte-exact; terminal 2 is not judged")
    func crashGate() {
        func d(_ t: Int, _ ok: Bool) -> Evidence.DeliveryRecord {
            Evidence.DeliveryRecord(terminal: t, sentBytes: 1, sentSHA256: "s", deliveredBytes: 1, deliveredSHA256: ok ? "s" : "x",
                                    maxInFlight: 1, cap: 2, byteExact: ok, capRespected: true)
        }
        let pingsOK = (ok: true, failures: [String]())
        #expect(PingWindow.crashGate(delivery: [d(0, true), d(2, true)], disconnectedShown: true, appAlive: true, pings: pingsOK).ok)
        #expect(PingWindow.crashGate(delivery: [d(0, true), d(1, false), d(2, true)], disconnectedShown: true, appAlive: true, pings: pingsOK).ok)
        #expect(!PingWindow.crashGate(delivery: [d(0, true), d(2, false)], disconnectedShown: true, appAlive: true, pings: pingsOK).ok)
        #expect(!PingWindow.crashGate(delivery: [d(0, true), d(2, true)], disconnectedShown: false, appAlive: true, pings: pingsOK).ok)
        #expect(!PingWindow.crashGate(delivery: [d(0, true), d(2, true)], disconnectedShown: true, appAlive: true,
                                      pings: (false, ["31.0 s: no reply"])).ok)
    }
}

@Suite struct RawModeTests {
    @Test("raw means OPOST, ICANON and ECHO clear; ONLCR alone does not matter")
    func rawFlags() {
        #expect(RawPTY.isRaw(oflag: tcflag_t(ONLCR), lflag: 0))
        #expect(!RawPTY.isRaw(oflag: tcflag_t(OPOST | ONLCR), lflag: 0))
        #expect(!RawPTY.isRaw(oflag: 0, lflag: tcflag_t(ICANON)))
        #expect(!RawPTY.isRaw(oflag: 0, lflag: tcflag_t(ECHO)))
    }
}

@Suite struct CorrelationSelfCheckTests {
    private func event(_ terminal: Int, id: Int64, commit: UInt64?) -> [String: Any] {
        var e: [String: Any] = ["type": "inputSample", "terminal": NSNumber(value: terminal),
                                "harnessSampleId": NSNumber(value: id)]
        if let commit { e["commitMach"] = NSNumber(value: commit) }
        return e
    }

    @Test("exact id with a commit within 1 s matches")
    func match() {
        let r = CorrelationSelfCheck.evaluate(terminal: 1, postedId: 7, startMach: 1_000,
                                              events: [event(0, id: 6, commit: 1_010), event(1, id: 7, commit: 1_030)], toMs: ms)
        #expect(r.outcome == .matched && r.latencyMs == 30 && r.ok)
    }

    @Test("an untagged record (id 0) is untagged")
    func untagged() {
        let r = CorrelationSelfCheck.evaluate(terminal: 0, postedId: 7, startMach: 1_000,
                                              events: [event(0, id: 0, commit: 1_010)], toMs: ms)
        #expect(r.outcome == .untagged && r.reportedIds == [0])
    }

    @Test("a different non-zero id is a wrong id; another terminal's match does not count")
    func wrongId() {
        let r = CorrelationSelfCheck.evaluate(terminal: 2, postedId: 7, startMach: 1_000,
                                              events: [event(2, id: 9, commit: 1_010), event(1, id: 7, commit: 1_010)], toMs: ms)
        #expect(r.outcome == .wrongId && r.reportedIds == [9])
    }

    @Test("no record is no reply; a match without a commit in 1 s fails")
    func timeout() {
        #expect(CorrelationSelfCheck.evaluate(terminal: 0, postedId: 7, startMach: 1_000, events: [], toMs: ms).outcome == .noReply)
        #expect(CorrelationSelfCheck.evaluate(terminal: 0, postedId: 7, startMach: 1_000,
                                              events: [event(0, id: 7, commit: 2_001)], toMs: ms).outcome == .noCommitWithin1s)
        #expect(CorrelationSelfCheck.evaluate(terminal: 0, postedId: 7, startMach: 1_000,
                                              events: [event(0, id: 7, commit: nil)], toMs: ms).outcome == .noCommitWithin1s)
    }

    private func scroll(_ candidate: String, id: Int64, commit: UInt64?) -> [String: Any] {
        var e: [String: Any] = ["type": "scrollSample", "candidate": candidate, "harnessSampleId": NSNumber(value: id)]
        if let commit { e["commitMach"] = NSNumber(value: commit) }
        return e
    }

    private var allMatched: [CorrelationSelfCheck.Result] {
        (0..<3).map { t in
            CorrelationSelfCheck.evaluate(terminal: t, postedId: Int64(t + 1), startMach: 0,
                                          events: [event(t, id: Int64(t + 1), commit: 5)], toMs: ms)
        } + ["B1", "B2"].enumerated().map { i, c in
            CorrelationSelfCheck.evaluateScroll(candidate: c, postedId: Int64(10 + i), startMach: 0,
                                                events: [scroll(c, id: Int64(10 + i), commit: 5)], toMs: ms)
        }
    }

    @Test("scroll probes are scoped by candidate: the other candidate's match does not count")
    func scrollScope() {
        let events = [scroll("B1", id: 10, commit: 1_020), scroll("B2", id: 11, commit: 1_020)]
        let b1 = CorrelationSelfCheck.evaluateScroll(candidate: "B1", postedId: 10, startMach: 1_000, events: events, toMs: ms)
        #expect(b1.outcome == .matched && b1.probe == "diff B1" && b1.candidate == "B1" && b1.terminal == nil)
        let b2 = CorrelationSelfCheck.evaluateScroll(candidate: "B2", postedId: 10, startMach: 1_000, events: events, toMs: ms)
        #expect(b2.outcome == .wrongId && b2.reportedIds == [11])
        #expect(CorrelationSelfCheck.evaluateScroll(candidate: "B2", postedId: 12, startMach: 1_000,
                                                    events: [scroll("B2", id: 0, commit: 1_010)], toMs: ms).outcome == .untagged)
        #expect(CorrelationSelfCheck.evaluateScroll(candidate: "B1", postedId: 10, startMach: 1_000,
                                                    events: [scroll("B2", id: 10, commit: 1_010)], toMs: ms).outcome == .noReply)
    }

    @Test("any non-matching probe, or a missing terminal or candidate probe, is a harness failure reason")
    func failure() {
        let ok = allMatched
        #expect(CorrelationSelfCheck.expectedProbes == ["terminal 1", "terminal 2", "terminal 3", "diff B1", "diff B2"])
        #expect(CorrelationSelfCheck.failure(ok) == nil)
        var bad = ok
        bad[1] = CorrelationSelfCheck.evaluate(terminal: 1, postedId: 2, startMach: 0, events: [event(1, id: 0, commit: 5)], toMs: ms)
        bad[4] = CorrelationSelfCheck.evaluateScroll(candidate: "B2", postedId: 11, startMach: 0, events: [], toMs: ms)
        let reason = CorrelationSelfCheck.failure(bad) ?? ""
        #expect(reason.contains("terminal 2 posted id 2: untagged") && reason.contains("diff B2 posted id 11: noReply"))
        #expect(CorrelationSelfCheck.failure(Array(ok.prefix(3))) == "self-check incomplete: missing diff B1, diff B2")
    }
}
