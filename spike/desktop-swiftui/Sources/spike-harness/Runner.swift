import AppKit
import SpikeCore

/// Orchestrates one cohort run per the fixed protocol: five startup launches,
/// idle CPU, T1-T4 in order, then the automated correctness gates. Every run,
/// including aborted ones, is appended to the evidence and the file is
/// rewritten after each run.
final class Runner {
    let appURL: URL
    let outURL: URL
    let fixturesDir: URL
    var evidence: Evidence
    let harnessCoalition: UInt64
    init(appURL: URL, outURL: URL, fixturesDir: URL, evidence: Evidence) {
        self.appURL = appURL
        self.outURL = outURL
        self.fixturesDir = fixturesDir
        self.evidence = evidence
        harnessCoalition = ProcessProbe.resourceCoalition(pid: getpid()) ?? 0
    }

    static func utcNow() -> String { ISO8601DateFormatter().string(from: Date()) }

    func save() {
        do { try evidence.encoded().write(to: outURL, options: .atomic) } catch { log("evidence write failed: \(error)") }
    }

    func log(_ s: String) { FileHandle.standardError.write(Data("[harness] \(s)\n".utf8)) }

    func record(_ run: Evidence.Run) {
        evidence.runs.append(run)
        save()
    }

    func setGate(_ name: String, _ state: Evidence.GateState, _ detail: String) {
        evidence.gates.removeAll { $0.gate == name }
        evidence.gates.append(Evidence.GateResult(gate: name, state: state, detail: detail))
        save()
    }

    /// Launch with coalition check. Equal coalitions are a harness failure.
    func launch(runName: String) throws -> (AppConnection, Evidence.CoalitionRecord) {
        let conn = try AppConnection.launch(appURL: appURL)
        let appCoalition = ProcessProbe.resourceCoalition(pid: conn.pid) ?? 0
        let co = Evidence.CoalitionRecord(harness: harnessCoalition, app: appCoalition)
        if co.equal || appCoalition == 0 {
            var run = Evidence.Run(name: runName, startedUTC: Self.utcNow(), status: .harnessFailure)
            run.coalition = co
            run.appPid = conn.pid
            run.abortCause = appCoalition == 0 ? "app coalition ID unavailable" : "harness and app share a resource coalition"
            record(run)
            conn.kill9()
            throw HarnessError.coalition(run.abortCause!)
        }
        return (conn, co)
    }

    enum HarnessError: Error {
        case coalition(String), noAccess, aborted(String)
        /// Aborts the whole run (Amendment 1 items 1, 3 and 7).
        case harnessFailure(String)
    }

    /// Trial order: T1, T2, T3 per diff candidate (B1 then B2), T4; T5 follows.
    static let trialOrder: [(name: String, candidate: String?)] =
        [("T1", nil), ("T2", nil)] + CohortJudgement.diffCandidates.map { ("T3", $0) } + [("T4", nil)]

    // MARK: Full run

    func runAll() {
        for name in Evidence.protocolGates { setGate(name, .unexecuted, "not run") }
        // Item 7: permission state in the run header, read only.
        evidence.postEventAccess = Injector.hasPostEventAccess
        evidence.accessibilityTrusted = Injector.accessibilityTrusted
        save()
        guard evidence.postEventAccess == true else {
            var run = Evidence.Run(name: "preflight", startedUTC: Self.utcNow(), status: .harnessFailure)
            run.abortCause = "CGPreflightPostEventAccess() is false: posting is denied for the process running the harness. A human must grant it; the harness does not request or change it."
            record(run)
            log(run.abortCause!)
            return
        }
        do {
            runStartup()
            let (conn, co) = try launch(runName: "session")
            defer { conn.terminate() }
            try runCorrelationSelfCheck(conn, co)
            try runIdleCPU(conn, co)
            for t in Self.trialOrder { try runTrial(t.name, candidate: t.candidate, conn, co) }
            try runT5(conn, co)
            runGates(conn, co)
            summarizeTrialGates()
        } catch {
            log("run stopped: \(error)")
        }
    }

    // MARK: Startup

    func runStartup() {
        for i in 1...TrialSchedule.startupLaunches {
            var run = Evidence.Run(name: "startup-\(i)", startedUTC: Self.utcNow(), status: .complete)
            do {
                let (conn, co) = try launch(runName: run.name)
                run.coalition = co
                run.appPid = conn.pid
                let ev = try conn.waitEvent(type: "startup", timeout: 30) { $0["firstCommitMach"] != nil }
                let commit = ev.u64("firstCommitMach")!
                run.startup = Evidence.StartupRecord(
                    launchMach: conn.launchMach, rootOnAppearMach: ev.u64("rootOnAppearMach"), firstCommitMach: commit,
                    firstCommitMediaTime: ev.double("firstCommitMediaTime"),
                    startupMs: .ms(MachTime.milliseconds(from: conn.launchMach, to: commit)))
                conn.terminate()
            } catch HarnessError.coalition {
                continue // already recorded as a harness failure
            } catch {
                run.status = .aborted
                run.abortCause = "\(error)"
            }
            record(run)
        }
    }

    // MARK: Process set (item 3)

    /// Start snapshot; a failure is a harness failure that aborts the run.
    func startSnapshot(_ run: inout Evidence.Run, appPid: pid_t) throws -> CoalitionSnapshot {
        let snap = ProcessProbe.snapshot(.start, appPid: appPid)
        run.processStart = snap
        if let f = snap.failure {
            run.status = .harnessFailure
            run.abortCause = "process enumeration failed at \(run.name) start: \(f)"
            record(run)
            throw HarnessError.harnessFailure(run.abortCause!)
        }
        return snap
    }

    /// End snapshot; a failure keeps the other results and makes CPU and
    /// memory unexecuted for the cohort. Returns the measured union, or nil.
    func endSnapshot(_ run: inout Evidence.Run, start: CoalitionSnapshot, appPid: pid_t) -> [ProcessRecord]? {
        let snap = ProcessProbe.snapshot(.end, appPid: appPid)
        run.processEnd = snap
        if let f = snap.failure {
            evidence.cpuAndMemory.markUnexecuted("\(run.name): enumeration failed at end: \(f)")
            run.notes.append("end enumeration failed; CPU and memory unexecuted for the cohort; not rerun")
            return nil
        }
        return ProcessSetUnion.measured(start: start, end: snap, fixtureExecutable: TerminalFixture.executable)
    }

    // MARK: Pane switching

    /// Sends `show` with the shared control vocabulary and requires the app to
    /// confirm it applied the switch; otherwise a harness failure.
    func show(_ conn: AppConnection, _ pane: ControlPane, candidate: String? = nil) throws {
        let reply = try conn.request("show", ShowRequest.arguments(pane, candidate: candidate))
        let applied = reply.bool("ok") == true && reply.str("pane") == pane.rawValue
            && (candidate == nil || reply.str("candidate") == candidate)
        guard applied else {
            throw HarnessError.harnessFailure(
                "show \(pane.rawValue)\(candidate.map { " " + $0 } ?? "") was not applied: \(reply.str("error") ?? "pane \(reply.str("pane") ?? "nil"), candidate \(reply.str("candidate") ?? "nil")")")
        }
    }

    // MARK: Readiness handshake

    /// Asks the app over the control channel whether `target` is ready for
    /// input and returns the affirmative report; if no affirmative answer
    /// arrives within `Readiness.waitSeconds`, throws a harness failure with
    /// the last missing conditions. Never called inside a measurement window.
    func awaitReady(_ conn: AppConnection, _ target: Readiness.Target) throws -> Readiness.Report {
        let deadline = Date().addingTimeInterval(Readiness.waitSeconds)
        var last: [String] = ["no reply to ready"]
        repeat {
            if let reply = try? conn.request("ready", target.arguments, timeout: 1), reply.bool("ok") == true {
                let frontmost = NSWorkspace.shared.frontmostApplication?.processIdentifier == conn.pid
                let report = Readiness.evaluate(target, reply: reply, frontmostIsApp: frontmost)
                if report.ready { return report }
                last = report.missing
            }
            Thread.sleep(forTimeInterval: 0.1)
        } while Date() < deadline
        throw HarnessError.harnessFailure(
            "readiness not reached for \(target) within \(Int(Readiness.waitSeconds)) s: \(last.joined(separator: ", "))")
    }

    // MARK: Correlation self-check

    /// After spawn and raw-mode readback, before idle CPU and every trial
    /// window: one tagged probe key per terminal, not a sample. A missing,
    /// untagged or wrong id, or no commit within 1 s, aborts the run as a
    /// harness failure (an instrument defect, not a gate result).
    func runCorrelationSelfCheck(_ conn: AppConnection, _ co: Evidence.CoalitionRecord) throws {
        var run = Evidence.Run(name: "correlationSelfCheck", startedUTC: Self.utcNow(), status: .complete)
        run.coalition = co
        run.appPid = conn.pid
        // Probe results are written to the header as they are taken, so a
        // later abort (readiness, show, missing probe) keeps them.
        var results: [CorrelationSelfCheck.Result] = [] {
            didSet { evidence.correlationSelfCheck.results = results }
        }
        func fail(_ reason: String) throws -> Never {
            evidence.correlationSelfCheck.passed = false
            evidence.correlationSelfCheck.failure = reason
            run.status = .harnessFailure
            run.abortCause = reason
            record(run)
            throw HarnessError.harnessFailure(reason)
        }
        func ready(_ target: Readiness.Target) throws -> Readiness.Report {
            do { return try awaitReady(conn, target) } catch HarnessError.harnessFailure(let reason) { try fail(reason) }
        }
        func showChecked(_ pane: ControlPane, candidate: String? = nil) throws {
            do { try show(conn, pane, candidate: candidate) } catch HarnessError.harnessFailure(let reason) { try fail(reason) }
        }
        do {
            _ = try conn.waitEvent(type: "startup", timeout: 30) { $0["firstCommitMach"] != nil }
            try conn.request("restore")
            try showChecked(.terminals)
            let spawn = try conn.request("spawn", ["mode": "idle"], timeout: 10)
            let raw = (spawn["rawModeVerified"] as? [NSNumber])?.map(\.boolValue) ?? []
            if raw.count != 3 || raw.contains(false) {
                try fail("raw PTY check failed before the self-check: rawModeVerified=\(raw) errors=\(spawn["errors"] ?? "")")
            }
            for terminal in 0..<3 {
                let focus = try conn.request("focus", ["terminal": terminal], timeout: 2)
                guard focus.bool("ok") == true else { try fail("could not focus terminal \(terminal + 1) for the self-check") }
                evidence.correlationSelfCheck.readiness.append(try ready(.terminal(terminal)))
                conn.clearEvents(type: "inputSample")
                let posted = Injector.key(Injector.letterKeys[terminal].0, text: Injector.letterKeys[terminal].1, pid: conn.pid)
                _ = try? conn.waitEvent(type: "inputSample", timeout: CorrelationSelfCheck.deadlineMs / 1000 + 0.5) {
                    $0.int("terminal") == terminal
                }
                Thread.sleep(forTimeInterval: 0.2) // let a stray second record arrive
                results.append(CorrelationSelfCheck.evaluate(terminal: terminal, postedId: posted.sampleId,
                                                             startMach: posted.startMach,
                                                             events: conn.eventsSnapshot(type: "inputSample")))
            }
            // One tagged scroll event on the diff pane per candidate, B1 then B2.
            for candidate in CohortJudgement.diffCandidates {
                try showChecked(.diff, candidate: candidate)
                let report = try ready(.diff(candidate))
                evidence.correlationSelfCheck.readiness.append(report)
                guard let location = report.eventLocation else { try fail("readiness for diff \(candidate) gave no event location") }
                conn.clearEvents(type: "scrollSample")
                let posted = Injector.scroll(lines: -3, pid: conn.pid, at: location)
                _ = try? conn.waitEvent(type: "scrollSample", timeout: CorrelationSelfCheck.deadlineMs / 1000 + 0.5) {
                    $0.str("candidate") == candidate
                }
                Thread.sleep(forTimeInterval: 0.2) // let a stray second record arrive
                results.append(CorrelationSelfCheck.evaluateScroll(candidate: candidate, postedId: posted.sampleId,
                                                                   startMach: posted.startMach,
                                                                   events: conn.eventsSnapshot(type: "scrollSample")))
            }
            try showChecked(.terminals)
            if let reason = CorrelationSelfCheck.failure(results) { try fail(reason) }
            evidence.correlationSelfCheck.passed = true
            run.notes = results.map { "\($0.probe): id \($0.postedId) matched in \($0.latencyMs ?? -1) ms (not a sample)" }
        } catch let e as HarnessError {
            throw e
        } catch {
            try fail("self-check could not complete: \(error)")
        }
        record(run)
    }

    // MARK: Idle CPU

    func runIdleCPU(_ conn: AppConnection, _ co: Evidence.CoalitionRecord) throws {
        var run = Evidence.Run(name: "idleCPU", startedUTC: Self.utcNow(), status: .complete)
        run.coalition = co
        run.appPid = conn.pid
        do {
            let ev = try conn.waitEvent(type: "startup", timeout: 30) { $0["firstCommitMach"] != nil }
            try show(conn, .terminals)
            try conn.request("spawn", ["mode": "idle"])
            let startAt = ev.u64("firstCommitMach")! + MachTime.ticks(fromNanoseconds: UInt64(TrialSchedule.idleCPUDelayAfterStartup * 1e9))
            sleepUntil(startAt)
            let startSnap = try startSnapshot(&run, appPid: conn.pid)
            let startSet = ProcessSet.measured(all: startSnap.members, appCoalition: startSnap.coalitionId,
                                               fixtureExecutable: TerminalFixture.executable)
            let s0 = MachTime.now()
            let start = Dictionary(uniqueKeysWithValues: startSet.compactMap { p in ProcessProbe.usage(pid: p.pid).map { (p.pid, $0.cpuTicks) } })
            sleepUntil(s0 + MachTime.ticks(fromNanoseconds: UInt64(TrialSchedule.idleCPUWindow * 1e9)))
            let s1 = MachTime.now()
            let union = endSnapshot(&run, start: startSnap, appPid: conn.pid)
            let set = union ?? startSet
            let end = Dictionary(uniqueKeysWithValues: set.compactMap { p in ProcessProbe.usage(pid: p.pid).map { (p.pid, $0.cpuTicks) } })
            let pct = union != nil && evidence.cpuAndMemory.state == .executed
                ? CPUAccounting.percentOfOneCPU(start: start, end: end, windowNs: MachTime.nanoseconds(fromTicks: s1 - s0)) : nil
            run.idleCPU = Evidence.IdleCPURecord(windowStartMach: s0, windowEndMach: s1, pids: set, percentOfOneCPU: pct)
        } catch let e as HarnessError {
            if case .harnessFailure(let reason) = e {
                recordHarnessFailure(&run, reason)
                throw e
            }
            run.status = .aborted
            run.abortCause = "\(e)"
        } catch {
            run.status = .aborted
            run.abortCause = "\(error)"
        }
        record(run)
    }

    func sleepUntil(_ mach: UInt64) {
        while true {
            let now = MachTime.now()
            if now >= mach { return }
            let ns = MachTime.nanoseconds(fromTicks: mach - now)
            if ns > 2_000_000 { usleep(useconds_t(min(ns - 1_000_000, 50_000_000) / 1000)) }
        }
    }

    func offsetTicks(_ seconds: Double) -> UInt64 { MachTime.ticks(fromNanoseconds: UInt64(seconds * 1e9)) }
}

enum TerminalFixture {
    static let executable = "spike-fixture"
}
