import AppKit
import SpikeCore

extension Runner {
    /// T1 foreground terminal input, T2 foreground resize, T3 foreground diff
    /// scroll (once per candidate, B1 then B2: Amendment 1 item 5), T4
    /// background (minimized) resize. Each is 60 s of the full 3 x 1 MiB/s
    /// load; windows start 5 s after the load starts and end no later than 5 s
    /// before it ends. Harness failures abort the whole run.
    func runTrial(_ base: String, candidate: String?, _ conn: AppConnection, _ co: Evidence.CoalitionRecord) throws {
        let name = candidate.map(CohortJudgement.t3Name) ?? base
        var run = Evidence.Run(name: name, startedUTC: Self.utcNow(), status: .complete)
        run.coalition = co
        run.appPid = conn.pid
        let foreground = base != "T4"
        do {
            try conn.request("restore")
            var show: [String: Any] = ["pane": base == "T3" ? "diff" : "terminals"]
            if let candidate { show["candidate"] = candidate }
            try conn.request("show", show)
            if base == "T4" { try conn.request("minimize") }
            // Readiness before the sample stream, before the load starts and
            // outside every measurement window.
            var readiness: Readiness.Report?
            switch base {
            case "T1":
                let first = TrialSchedule.terminal(forSample: 0)
                try conn.request("focus", ["terminal": first], timeout: 2)
                readiness = try awaitReady(conn, .terminal(first))
            case "T3":
                readiness = try awaitReady(conn, .diff(candidate ?? ""))
                guard readiness?.eventLocation != nil else {
                    throw HarnessError.harnessFailure("readiness for diff \(candidate ?? "") gave no event location")
                }
            default: break
            }
            let startSnap = try startSnapshot(&run, appPid: conn.pid)
            conn.clearEvents()
            let loadStart = try spawnLoad(conn, &run)
            var trial = Evidence.TrialRecord(trial: name, foreground: foreground, loadStartMach: loadStart)
            trial.diffCandidate = candidate
            trial.readiness = readiness

            let sampler = Sampler(conn: conn, coalition: startSnap.coalitionId, startPids: startSnap.members.map(\.pid),
                                  loadStart: loadStart, appPid: conn.pid)
            sampler.start()

            switch base {
            case "T1": trial.interactionSamples = runTerminalSamples(conn, loadStart: loadStart)
            case "T3":
                // Checked non-nil before the load started.
                trial.interactionSamples = runScrollSamples(conn, loadStart: loadStart, at: readiness?.eventLocation ?? .zero)
            default:
                let (reqs, acks) = runResizeStorm(conn, loadStart: loadStart)
                trial.resizeRequests = reqs
                trial.resizeAcks = acks
                trial.resizeVerdicts = ResizeValidator.validate(requests: reqs, acks: acks)
                trial.resizeAcknowledged = trial.resizeVerdicts.filter(\.ok).count
            }
            if !trial.interactionSamples.isEmpty {
                trial.interactionP95Ms = Stats.nearestRank(trial.interactionSamples.map(\.latencyMs), percentile: 95)
            }
            // Memory and window state keep sampling until the load ends.
            sleepUntil(loadStart + offsetTicks(TrialSchedule.loadSeconds))
            sampler.stop()
            trial.memorySamples = sampler.memory
            trial.windowState = sampler.windowStates
            if let union = endSnapshot(&run, start: startSnap, appPid: conn.pid) {
                trial.processSet = union
                if evidence.cpuAndMemory.state == .executed {
                    trial.maxFootprintBytes = MemoryAccounting.maxSum(sampler.memory, over: union)
                }
            } else {
                trial.processSet = ProcessSet.measured(all: startSnap.members, appCoalition: startSnap.coalitionId,
                                                       fixtureExecutable: TerminalFixture.executable)
            }
            trial.delivery = try collectDelivery(conn)
            run.trial = trial
            if base == "T4" { try conn.request("restore") }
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

    /// Records the run as a harness failure unless a callee already did.
    func recordHarnessFailure(_ run: inout Evidence.Run, _ reason: String) {
        guard run.status != .harnessFailure else { return }
        run.status = .harnessFailure
        run.abortCause = reason
        record(run)
    }

    /// Spawns the load on all three terminals and checks raw mode on each
    /// (Amendment 1 item 1); a terminal that is not raw is a harness failure.
    func spawnLoad(_ conn: AppConnection, _ run: inout Evidence.Run) throws -> UInt64 {
        let spawn = try conn.request("spawn", ["mode": "load", "seconds": Int(TrialSchedule.loadSeconds)], timeout: 10)
        let raw = (spawn["rawModeVerified"] as? [NSNumber])?.map(\.boolValue) ?? []
        if raw.count != 3 || raw.contains(false) {
            run.status = .harnessFailure
            run.abortCause = "raw PTY check failed before load: rawModeVerified=\(raw) errors=\(spawn["errors"] ?? "")"
            record(run)
            throw HarnessError.harnessFailure(run.abortCause!)
        }
        guard spawn.bool("ok") == true, let starts = spawn["spawnMach"] as? [NSNumber], let first = starts.first else {
            throw HarnessError.aborted("load spawn failed: \(spawn["errors"] ?? "")")
        }
        return first.uint64Value
    }

    // MARK: T5 (Amendment 1 item 6)

    /// PTY source crash run: foreground, 60 s, same load; terminal 2's source
    /// is killed at 30 s. The main thread must answer a ping within 1 s at every
    /// second from the kill to the end; terminals 1 and 3 stay byte-exact. T5
    /// is excluded from interaction, resize, memory and delivery thresholds,
    /// so no memory is sampled.
    func runT5(_ conn: AppConnection, _ co: Evidence.CoalitionRecord) throws {
        var run = Evidence.Run(name: "T5", startedUTC: Self.utcNow(), status: .complete)
        run.coalition = co
        run.appPid = conn.pid
        do {
            try conn.request("restore")
            try conn.request("show", ["pane": "terminals"])
            try conn.request("focus", ["terminal": 0], timeout: 2)
            let readiness = try awaitReady(conn, .terminal(0)) // before the load, outside the ping window
            let startSnap = try startSnapshot(&run, appPid: conn.pid)
            conn.clearEvents()
            let loadStart = try spawnLoad(conn, &run)
            var trial = Evidence.TrialRecord(trial: "T5", foreground: true, loadStartMach: loadStart)
            trial.readiness = readiness
            trial.excludedFromThresholds = true
            trial.killedTerminal = PingWindow.killedTerminal
            trial.killOffsetSeconds = PingWindow.killOffset
            let metrics = try conn.request("metrics")
            let terms = metrics["terminals"] as? [[String: Any]] ?? []
            guard let victim = terms[safe: PingWindow.killedTerminal]?.int("fixturePid") else {
                throw HarnessError.aborted("no fixture pid for terminal \(PingWindow.killedTerminal + 1)")
            }
            sleepUntil(loadStart + offsetTicks(PingWindow.killOffset))
            trial.killMach = MachTime.now()
            kill(pid_t(victim), SIGKILL)
            for offset in PingWindow.schedule() {
                sleepUntil(loadStart + offsetTicks(offset))
                let sent = MachTime.now()
                let reply = try? conn.request("ping", timeout: PingWindow.deadlineMs / 1000)
                trial.pings.append(PingResult(offsetSeconds: offset, sentMach: sent,
                                              replyMach: reply == nil ? nil : MachTime.now(),
                                              mainThread: reply?.bool("mainThread")))
            }
            let after = try conn.request("metrics")
            let victimState = (after["terminals"] as? [[String: Any]])?[safe: PingWindow.killedTerminal]
            let disconnected = victimState?.bool("connected") == false
            let alive = kill(conn.pid, 0) == 0
            let survivors = Set([0, 1, 2]).subtracting([PingWindow.killedTerminal])
            trial.delivery = try collectDelivery(conn, terminals: survivors)
            if let union = endSnapshot(&run, start: startSnap, appPid: conn.pid) { trial.processSet = union }
            let verdict = PingWindow.crashGate(delivery: trial.delivery, disconnectedShown: disconnected, appAlive: alive,
                                               pings: PingWindow.evaluate(trial.pings))
            run.notes = ["disconnectReason=\(victimState?.str("disconnectReason") ?? "nil")", verdict.detail]
            run.trial = trial
            setGate("PTY source crash", verdict.ok ? .pass : .fail, "T5: " + verdict.detail)
        } catch let e as HarnessError {
            if case .harnessFailure(let reason) = e {
                recordHarnessFailure(&run, reason)
                throw e
            }
            run.status = .aborted
            run.abortCause = "\(e)"
            setGate("PTY source crash", .fail, "T5 aborted: \(e)")
        } catch {
            run.status = .aborted
            run.abortCause = "\(error)"
            setGate("PTY source crash", .fail, "T5 aborted: \(error)")
        }
        record(run)
    }

    // MARK: T1

    func runTerminalSamples(_ conn: AppConnection, loadStart: UInt64) -> [Evidence.InteractionSample] {
        var posted: [(Int, Int, Double, Injector.Posted)] = [] // index, terminal, offset, post
        for (i, offset) in TrialSchedule.interactionOffsets.enumerated() {
            let terminal = TrialSchedule.terminal(forSample: i)
            // Focus is set before the sample time and its commit awaited; it is not timed.
            sleepUntil(loadStart + offsetTicks(max(0, offset - 0.06)))
            _ = try? conn.request("focus", ["terminal": terminal], timeout: 1)
            sleepUntil(loadStart + offsetTicks(offset))
            let (code, text) = Injector.letterKeys[i % Injector.letterKeys.count]
            posted.append((i, terminal, offset, Injector.key(code, text: text, pid: conn.pid)))
        }
        Thread.sleep(forTimeInterval: TrialSchedule.failedSampleDeadlineMs / 1000 + 0.5)
        let events = conn.eventsSnapshot(type: "inputSample")
        return posted.map { i, terminal, offset, p in
            sample(i, terminal: terminal, offset: offset, posted: p, event: InteractionMatch.event(for: p.sampleId, in: events),
                   requireEcho: true)
        }
    }

    // MARK: T3

    func runScrollSamples(_ conn: AppConnection, loadStart: UInt64, at location: CGPoint) -> [Evidence.InteractionSample] {
        var posted: [(Int, Double, Injector.Posted)] = []
        for (i, offset) in TrialSchedule.interactionOffsets.enumerated() {
            sleepUntil(loadStart + offsetTicks(offset))
            let lines: Int32 = i < TrialSchedule.interactionSampleCount / 2 ? -3 : 3
            posted.append((i, offset, Injector.scroll(lines: lines, pid: conn.pid, at: location)))
        }
        Thread.sleep(forTimeInterval: TrialSchedule.failedSampleDeadlineMs / 1000 + 0.5)
        let events = conn.eventsSnapshot(type: "scrollSample")
        return posted.map { i, offset, p in
            sample(i, terminal: nil, offset: offset, posted: p, event: InteractionMatch.event(for: p.sampleId, in: events),
                   requireEcho: false)
        }
    }

    /// Latency is from the harness's pre-post mach time to the app's commit
    /// (Amendment 1 item 2); the app's `NSEvent.timestamp` is kept for diagnosis.
    func sample(_ i: Int, terminal: Int?, offset: Double, posted: Injector.Posted, event: [String: Any]?,
                requireEcho: Bool) -> Evidence.InteractionSample {
        let r = InteractionMatch.latency(startMach: posted.startMach, commitMach: event?.u64("commitMach"),
                                         found: event != nil, echoMatched: requireEcho ? event?.bool("echoMatched") : true)
        return Evidence.InteractionSample(index: i, terminal: terminal, scheduledOffset: offset, harnessSampleId: posted.sampleId,
                                          startMach: posted.startMach, commitMach: event?.u64("commitMach"),
                                          appEventTimestampSeconds: event?.double("eventTimestampSeconds"),
                                          echoMatched: event?.bool("echoMatched"), latencyMs: r.latency, failure: r.failure)
    }

    // MARK: T2 / T4

    func runResizeStorm(_ conn: AppConnection, loadStart: UInt64) -> ([ResizeRequest], [ResizeAck]) {
        var reqs: [ResizeRequest] = []
        for (i, offset) in TrialSchedule.resizeOffsets.enumerated() {
            sleepUntil(loadStart + offsetTicks(offset))
            let size = TrialSchedule.resizeSize(index: i)
            let sent = MachTime.now()
            conn.post("resize", ["resizeId": i + 1, "width": size.width, "height": size.height])
            reqs.append(ResizeRequest(resizeId: i + 1, sentMach: sent, width: size.width, height: size.height))
        }
        Thread.sleep(forTimeInterval: TrialSchedule.resizeAckDeadlineMs / 1000 + 0.5)
        let acks = conn.eventsSnapshot(type: "resizeAck").map { e in
            ResizeAck(resizeId: e.int("resizeId") ?? -1, ackMach: e.u64("ackMach") ?? 0, mainThread: e.bool("mainThread") ?? false,
                      appliedWidth: e.double("appliedWidth") ?? -1, appliedHeight: e.double("appliedHeight") ?? -1,
                      terminals: (e["terminals"] as? [[String: Any]] ?? []).map {
                          TerminalSizeAck(cols: $0.int("cols") ?? -1, rows: $0.int("rows") ?? -1,
                                          winsizeCols: $0.int("winsizeCols") ?? -2, winsizeRows: $0.int("winsizeRows") ?? -2)
                      })
        }
        return (reqs, acks)
    }

    // MARK: Delivery

    /// Waits for every fixture to report the end of its load and the reader to
    /// drain, then compares sent and delivered SHA-256 and the in-flight cap.
    func collectDelivery(_ conn: AppConnection, terminals: Set<Int> = [0, 1, 2]) throws -> [Evidence.DeliveryRecord] {
        let deadline = Date().addingTimeInterval(60)
        var metrics: [String: Any] = [:]
        while Date() < deadline {
            metrics = try conn.request("metrics")
            let terms = (metrics["terminals"] as? [[String: Any]] ?? []).filter { terminals.contains($0.int("terminal") ?? -1) }
            let done = terms.allSatisfy { t in
                let st = t["fixtureStatus"] as? [String: Any]
                return st?.str("event") == "loadComplete" && t.int("inFlight") == 0
                    && t.int("deliveredBytes") == st?.int("sentBytes")
            }
            if done { break }
            Thread.sleep(forTimeInterval: 0.5)
        }
        let terms = (metrics["terminals"] as? [[String: Any]] ?? []).filter { terminals.contains($0.int("terminal") ?? -1) }
        return terms.map { t in
            let st = t["fixtureStatus"] as? [String: Any]
            let sentSHA = st?.str("sentSHA256")
            let delivered = t.str("deliveredSHA256") ?? ""
            let maxInFlight = t.int("maxInFlight") ?? Int.max
            let cap = t.int("inFlightCap") ?? InFlightGate.defaultCap
            return Evidence.DeliveryRecord(terminal: t.int("terminal") ?? -1, sentBytes: st?.int("sentBytes"), sentSHA256: sentSHA,
                                           deliveredBytes: t.int("deliveredBytes") ?? 0, deliveredSHA256: delivered,
                                           maxInFlight: maxInFlight, cap: cap,
                                           byteExact: sentSHA != nil && sentSHA == delivered, capRespected: maxInFlight <= cap)
        }
    }
}

/// Once-per-second sampler: `ri_phys_footprint` by pid for the start
/// snapshot's members plus the coalition's current members, and the
/// foreground/background state. Sums are taken after the end snapshot, over
/// the union (Amendment 1 item 3).
final class Sampler: @unchecked Sendable {
    let conn: AppConnection
    let coalition: UInt64
    let startPids: [pid_t]
    let loadStart: UInt64
    let appPid: pid_t
    private(set) var memory: [FootprintSample] = []
    private(set) var windowStates: [Evidence.WindowStateSample] = []
    private var running = true
    private let done = DispatchSemaphore(value: 0)

    init(conn: AppConnection, coalition: UInt64, startPids: [pid_t], loadStart: UInt64, appPid: pid_t) {
        self.conn = conn; self.coalition = coalition; self.startPids = startPids; self.loadStart = loadStart; self.appPid = appPid
    }

    func start() {
        Thread.detachNewThread { [self] in
            var next = MachTime.now()
            while running {
                let pids = Set(startPids).union(ProcessProbe.members(coalition: coalition).map(\.pid))
                var byPid: [Int32: UInt64] = [:]
                for pid in pids { if let u = ProcessProbe.usage(pid: pid) { byPid[pid] = u.footprint } }
                let offset = MachTime.milliseconds(from: loadStart, to: MachTime.now()) / 1000
                memory.append(FootprintSample(offsetSeconds: offset, footprintByPid: byPid))
                if let ws = try? conn.request("windowState", timeout: 0.9) {
                    let front = NSWorkspace.shared.frontmostApplication?.processIdentifier == appPid
                    windowStates.append(Evidence.WindowStateSample(
                        offsetSeconds: offset, appActive: ws.bool("appActive") ?? false, windowKey: ws.bool("windowKey") ?? false,
                        miniaturized: ws.bool("miniaturized") ?? false, occlusionVisible: ws.bool("occlusionVisible") ?? false,
                        frontmostIsApp: front))
                }
                next += MachTime.ticks(fromNanoseconds: 1_000_000_000)
                while running && MachTime.now() < next { usleep(10_000) }
            }
            done.signal()
        }
    }

    func stop() {
        running = false
        done.wait()
    }
}
