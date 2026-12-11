import AppKit
import SpikeCore

extension Runner {
    /// T1 foreground terminal input, T2 foreground resize, T3 foreground diff
    /// scroll, T4 background (minimized) resize. Each is 60 s of the full
    /// 3 x 1 MiB/s load; windows start 5 s after the load starts and end no
    /// later than 5 s before it ends.
    func runTrial(_ name: String, _ conn: AppConnection, _ co: Evidence.CoalitionRecord) {
        var run = Evidence.Run(name: name, startedUTC: Self.utcNow(), status: .complete)
        run.coalition = co
        run.appPid = conn.pid
        let foreground = name != "T4"
        do {
            try conn.request("restore")
            try conn.request("show", ["pane": name == "T3" ? "diff" : "terminals", "candidate": diffCandidate])
            if name == "T4" { try conn.request("minimize") }
            conn.clearEvents()
            let spawn = try conn.request("spawn", ["mode": "load", "seconds": Int(TrialSchedule.loadSeconds)], timeout: 10)
            guard spawn.bool("ok") == true, let starts = spawn["spawnMach"] as? [NSNumber], let first = starts.first else {
                throw HarnessError.aborted("load spawn failed: \(spawn["errors"] ?? "")")
            }
            let loadStart = first.uint64Value
            var trial = Evidence.TrialRecord(trial: name, foreground: foreground, loadStartMach: loadStart)

            let sampler = Sampler(conn: conn, appCoalition: co.app, loadStart: loadStart, appPid: conn.pid)
            sampler.start()

            switch name {
            case "T1": trial.interactionSamples = runTerminalSamples(conn, loadStart: loadStart)
            case "T3": trial.interactionSamples = runScrollSamples(conn, loadStart: loadStart)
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
            trial.maxFootprintBytes = sampler.memory.map(\.footprintBytes).max()
            trial.windowState = sampler.windowStates
            trial.delivery = try collectDelivery(conn)
            run.trial = trial
            if name == "T4" { try conn.request("restore") }
        } catch {
            run.status = .aborted
            run.abortCause = "\(error)"
        }
        record(run)
    }

    var diffCandidate: String { diffCandidateName }

    // MARK: T1

    func runTerminalSamples(_ conn: AppConnection, loadStart: UInt64) -> [Evidence.InteractionSample] {
        var posted: [(Int, Int, Double, UInt64)] = [] // index, terminal, offset, ts
        for (i, offset) in TrialSchedule.interactionOffsets.enumerated() {
            let terminal = TrialSchedule.terminal(forSample: i)
            // Focus is set before the sample time and its commit awaited; it is not timed.
            sleepUntil(loadStart + offsetTicks(max(0, offset - 0.06)))
            _ = try? conn.request("focus", ["terminal": terminal], timeout: 1)
            sleepUntil(loadStart + offsetTicks(offset))
            let (code, text) = Injector.letterKeys[i % Injector.letterKeys.count]
            let ts = Injector.key(code, text: text, pid: conn.pid)
            posted.append((i, terminal, offset, ts))
        }
        Thread.sleep(forTimeInterval: TrialSchedule.failedSampleDeadlineMs / 1000 + 0.5)
        let events = conn.eventsSnapshot(type: "inputSample")
        return posted.map { i, terminal, offset, ts in
            let e = events.first { $0.u64("eventTimestamp") == ts }
            return sample(i, terminal: terminal, offset: offset, ts: ts, event: e, requireEcho: true)
        }
    }

    // MARK: T3

    func runScrollSamples(_ conn: AppConnection, loadStart: UInt64) -> [Evidence.InteractionSample] {
        var posted: [(Int, Double, UInt64)] = []
        for (i, offset) in TrialSchedule.interactionOffsets.enumerated() {
            sleepUntil(loadStart + offsetTicks(offset))
            let lines: Int32 = i < TrialSchedule.interactionSampleCount / 2 ? -3 : 3
            posted.append((i, offset, Injector.scroll(lines: lines, pid: conn.pid)))
        }
        Thread.sleep(forTimeInterval: TrialSchedule.failedSampleDeadlineMs / 1000 + 0.5)
        let events = conn.eventsSnapshot(type: "scrollSample")
        return posted.map { i, offset, ts in
            let e = events.first { $0.u64("eventTimestamp") == ts }
            return sample(i, terminal: nil, offset: offset, ts: ts, event: e, requireEcho: false)
        }
    }

    func sample(_ i: Int, terminal: Int?, offset: Double, ts: UInt64, event: [String: Any]?, requireEcho: Bool) -> Evidence.InteractionSample {
        var s = Evidence.InteractionSample(index: i, terminal: terminal, scheduledOffset: offset, eventTimestamp: ts,
                                           commitMach: event?.u64("commitMach"), echoMatched: event?.bool("echoMatched"),
                                           latencyMs: .failed, failure: nil)
        guard let e = event else { s.failure = "no app record for event timestamp"; return s }
        if requireEcho && e.bool("echoMatched") != true { s.failure = "echo mismatch"; return s }
        guard let commit = e.u64("commitMach") else { s.failure = "no commit"; return s }
        let ms = MachTime.milliseconds(from: ts, to: commit)
        if ms > TrialSchedule.failedSampleDeadlineMs || ms < 0 { s.failure = "no commit within 1 s"; return s }
        s.latencyMs = .ms(ms)
        return s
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
    func collectDelivery(_ conn: AppConnection) throws -> [Evidence.DeliveryRecord] {
        let deadline = Date().addingTimeInterval(60)
        var metrics: [String: Any] = [:]
        while Date() < deadline {
            metrics = try conn.request("metrics")
            let terms = metrics["terminals"] as? [[String: Any]] ?? []
            let done = terms.allSatisfy { t in
                let st = t["fixtureStatus"] as? [String: Any]
                return st?.str("event") == "loadComplete" && t.int("inFlight") == 0
                    && t.int("deliveredBytes") == st?.int("sentBytes")
            }
            if done { break }
            Thread.sleep(forTimeInterval: 0.5)
        }
        let terms = metrics["terminals"] as? [[String: Any]] ?? []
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

/// Once-per-second sampler: `ri_phys_footprint` summed over the process set,
/// plus foreground/background state.
final class Sampler: @unchecked Sendable {
    let conn: AppConnection
    let appCoalition: UInt64
    let loadStart: UInt64
    let appPid: pid_t
    private(set) var memory: [Evidence.MemorySample] = []
    private(set) var windowStates: [Evidence.WindowStateSample] = []
    private var running = true
    private let done = DispatchSemaphore(value: 0)

    init(conn: AppConnection, appCoalition: UInt64, loadStart: UInt64, appPid: pid_t) {
        self.conn = conn; self.appCoalition = appCoalition; self.loadStart = loadStart; self.appPid = appPid
    }

    func start() {
        Thread.detachNewThread { [self] in
            var next = MachTime.now()
            while running {
                let set = ProcessProbe.measuredSet(appCoalition: appCoalition)
                let footprint = set.compactMap { ProcessProbe.usage(pid: $0.pid)?.footprint }.reduce(0, +)
                let offset = MachTime.milliseconds(from: loadStart, to: MachTime.now()) / 1000
                memory.append(Evidence.MemorySample(offsetSeconds: offset, footprintBytes: footprint, pids: set.map(\.pid)))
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
