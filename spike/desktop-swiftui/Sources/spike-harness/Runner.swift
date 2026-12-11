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
    /// Diff candidate shown in T3 (B1 or B2); one per run, recorded in the run notes.
    var diffCandidateName = "B1"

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

    enum HarnessError: Error { case coalition(String), noAccess, aborted(String) }

    // MARK: Full run

    func runAll() {
        for name in Evidence.protocolGates { setGate(name, .unexecuted, "not run") }
        guard Injector.hasPostEventAccess else {
            var run = Evidence.Run(name: "preflight", startedUTC: Self.utcNow(), status: .harnessFailure)
            run.abortCause = "CGPreflightPostEventAccess() is false: the process running the harness lacks the Accessibility/PostEvent privacy grant. A human must grant it; the harness does not request or change it."
            record(run)
            log(run.abortCause!)
            return
        }
        runStartup()
        guard let (conn, co) = try? launch(runName: "session") else { return }
        defer { conn.terminate() }
        runIdleCPU(conn, co)
        for trial in ["T1", "T2", "T3", "T4"] { runTrial(trial, conn, co) }
        runGates(conn, co)
        summarizeTrialGates()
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

    // MARK: Idle CPU

    func runIdleCPU(_ conn: AppConnection, _ co: Evidence.CoalitionRecord) {
        var run = Evidence.Run(name: "idleCPU", startedUTC: Self.utcNow(), status: .complete)
        run.coalition = co
        run.appPid = conn.pid
        do {
            let ev = try conn.waitEvent(type: "startup", timeout: 30) { $0["firstCommitMach"] != nil }
            try conn.request("show", ["pane": "terminals"])
            try conn.request("spawn", ["mode": "idle"])
            let startAt = ev.u64("firstCommitMach")! + MachTime.ticks(fromNanoseconds: UInt64(TrialSchedule.idleCPUDelayAfterStartup * 1e9))
            sleepUntil(startAt)
            let startSet = ProcessProbe.measuredSet(appCoalition: co.app)
            let s0 = MachTime.now()
            let start = Dictionary(uniqueKeysWithValues: startSet.compactMap { p in ProcessProbe.usage(pid: p.pid).map { (p.pid, $0.cpuTicks) } })
            sleepUntil(s0 + MachTime.ticks(fromNanoseconds: UInt64(TrialSchedule.idleCPUWindow * 1e9)))
            let endSet = ProcessProbe.measuredSet(appCoalition: co.app)
            let s1 = MachTime.now()
            let end = Dictionary(uniqueKeysWithValues: endSet.compactMap { p in ProcessProbe.usage(pid: p.pid).map { (p.pid, $0.cpuTicks) } })
            let pct = CPUAccounting.percentOfOneCPU(start: start, end: end, windowNs: MachTime.nanoseconds(fromTicks: s1 - s0))
            var pids = startSet
            for p in endSet where !pids.contains(p) { pids.append(p) }
            run.idleCPU = Evidence.IdleCPURecord(windowStartMach: s0, windowEndMach: s1, pids: pids, percentOfOneCPU: pct)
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
