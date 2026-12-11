import AppKit
import SpikeCore

extension Runner {
    /// Automated correctness gates. Human gates stay unexecuted. The PTY
    /// source crash gate is judged from T5 (Amendment 1 item 6). Gates that
    /// overwrite the pasteboard run only with an agreed window (item 4).
    func runGates(_ conn: AppConnection, _ co: Evidence.CoalitionRecord) {
        let pasteboardOK = PasteboardPolicy.mayRun(agreedWindow: evidence.pasteboardAgreedWindow)
        if !pasteboardOK {
            for name in PasteboardPolicy.gates { setGate(name, .unexecuted, PasteboardPolicy.unexecutedDetail) }
        }
        if pasteboardOK { gate("Decomposed Unicode paste", conn, co) { try self.pasteGate(conn) } }
        if pasteboardOK { gate("OSC 52", conn, co) { try self.osc52Gate(conn) } }
        gate("TUI/Unicode rendering", conn, co) { try self.tuiGate(conn) }
        if pasteboardOK { gate("Clipboard copy", conn, co) { try self.copyGate(conn) } }
        // App crash runs last: it kills the session instance.
        appCrashGate(conn)
    }

    private func gate(_ name: String, _ conn: AppConnection, _ co: Evidence.CoalitionRecord, _ body: () throws -> (Evidence.GateState, String)) {
        var run = Evidence.Run(name: "gate: \(name)", startedUTC: Self.utcNow(), status: .complete)
        run.coalition = co
        run.appPid = conn.pid
        do {
            let (state, detail) = try body()
            run.notes = [detail]
            setGate(name, state, detail)
        } catch {
            run.status = .aborted
            run.abortCause = "\(error)"
            setGate(name, .fail, "aborted: \(error)")
        }
        record(run)
    }

    private func spawnAndFocus(_ conn: AppConnection, mode: String, terminal: Int = 0) throws {
        try conn.request("restore")
        try conn.request("show", ["pane": "terminals"])
        try conn.request("spawn", ["mode": mode])
        try conn.request("focus", ["terminal": terminal])
        Thread.sleep(forTimeInterval: 0.5)
    }

    func pasteGate(_ conn: AppConnection) throws -> (Evidence.GateState, String) {
        try spawnAndFocus(conn, mode: "idle")
        conn.clearEvents()
        // Note: this overwrites the general pasteboard with the synthetic fixture.
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(Fixtures.pasteString, forType: .string)
        let posted = Injector.paste(pid: conn.pid)
        let ev = try? conn.waitEvent(type: "inputSample", timeout: 3) { $0.i64("harnessSampleId") == posted.sampleId }
        Thread.sleep(forTimeInterval: 0.5)
        let m = try conn.request("metrics")
        let t0 = (m["terminals"] as? [[String: Any]])?.first
        let received = (t0?["fixtureStatus"] as? [String: Any])?.str("receivedInputHex")
        let sent = ev?.str("sentHex")
        let want = Fixtures.pasteBytes.hexString
        // Status is written by the fixture on exit; fall back to the echo check.
        let ok = sent == want && ev?.bool("echoMatched") == true
        return (ok ? .pass : .fail, "sentHex=\(sent ?? "nil") echoMatched=\(ev?.bool("echoMatched").map(String.init) ?? "nil") fixtureReceived=\(received ?? "n/a") expected=\(want)")
    }

    func osc52Gate(_ conn: AppConnection) throws -> (Evidence.GateState, String) {
        let before = NSPasteboard.general.changeCount
        try spawnAndFocus(conn, mode: "osc52")
        Thread.sleep(forTimeInterval: 1.0)
        let after = NSPasteboard.general.changeCount
        let m = try conn.request("metrics")
        let attempts = (m["terminals"] as? [[String: Any]])?.first?.int("osc52Attempts") ?? 0
        let ok = attempts >= 1 && before == after
        return (ok ? .pass : .fail, "osc52Attempts=\(attempts) pasteboardChangeCount before=\(before) after=\(after)")
    }

    func tuiGate(_ conn: AppConnection) throws -> (Evidence.GateState, String) {
        try conn.request("resize", ["resizeId": 0, "width": TerminalGeometry.width80, "height": TerminalGeometry.height12])
        try spawnAndFocus(conn, mode: "tui")
        Thread.sleep(forTimeInterval: 0.5)
        let dump = try conn.request("dumpBuffer", ["terminal": 0])
        let expected = try JSONDecoder().decode(Fixtures.ExpectedGrid.self,
                                                from: Data(contentsOf: fixturesDir.appendingPathComponent("tui-expected.json")))
        let diffs = TUICompare.compare(expected: expected, dump: dump)
        return (diffs.isEmpty ? .pass : .fail, diffs.isEmpty ? "grid matches (human visual confirmation still required)" : diffs.prefix(20).joined(separator: "; "))
    }

    func copyGate(_ conn: AppConnection) throws -> (Evidence.GateState, String) {
        // Terminal 0 still shows the TUI fixture.
        let r = try conn.request("selectAllCopy", ["terminal": 0])
        let got = TUICompare.normalize(r.str("pasteboard") ?? "")
        let expected = try JSONDecoder().decode(Fixtures.ExpectedGrid.self,
                                                from: Data(contentsOf: fixturesDir.appendingPathComponent("tui-expected.json")))
        let want = TUICompare.normalize(TUICompare.text(of: expected))
        return (got == want ? .pass : .fail, "copied=\(got.debugDescription) expected=\(want.debugDescription)")
    }

    func appCrashGate(_ conn: AppConnection) {
        var run = Evidence.Run(name: "gate: App crash and relaunch", startedUTC: Self.utcNow(), status: .complete)
        run.appPid = conn.pid
        conn.kill9()
        Thread.sleep(forTimeInterval: 1)
        do {
            let (fresh, co) = try launch(runName: run.name)
            defer { fresh.terminate() }
            run.coalition = co
            _ = try fresh.waitEvent(type: "startup", timeout: 30) { $0["firstCommitMach"] != nil }
            Thread.sleep(forTimeInterval: 1)
            let st = try fresh.request("status")
            let terms = st["terminals"] as? [[String: Any]] ?? []
            let modes = terms.compactMap { $0.str("mode") }
            let clean = terms.count == 3 && terms.allSatisfy { $0.bool("connected") == true } && modes == ["tui", "idle", "osc52"]
                && terms.allSatisfy { ($0.int("deliveredBytes") ?? .max) < 64 * 1024 }
            let detail = "relaunched pid \(fresh.pid); modes=\(modes); connected=\(terms.map { $0.bool("connected") ?? false })"
            run.notes = [detail]
            setGate("App crash and relaunch", clean ? .pass : .fail, detail)
        } catch {
            run.status = .aborted
            run.abortCause = "\(error)"
            setGate("App crash and relaunch", .fail, "aborted: \(error)")
        }
        record(run)
    }

    /// Gates derived from the trial runs (T5 excluded). Delivery covers T1, T2,
    /// both T3 runs and T4; each diff candidate is judged on its own T3 run
    /// (Amendment 1 item 5).
    func summarizeTrialGates() {
        let judged = evidence.runs.compactMap { r in r.trial.map { JudgedTrial(complete: r.status == .complete, trial: $0) } }
        func trial(_ n: String) -> Evidence.TrialRecord? { CohortJudgement.firstComplete(n, in: judged) }
        let delivery = CohortJudgement.delivery(judged)
        let t1p95 = trial("T1")?.interactionP95Ms
        let resizeOK = ["T2", "T4"].allSatisfy { trial($0)?.resizeAcknowledged == TrialSchedule.resizeCount }
        setGate("Resize storm", resizeOK ? .pass : .fail,
                "T2=\(trial("T2")?.resizeAcknowledged.map(String.init) ?? "n/a")/200 T4=\(trial("T4")?.resizeAcknowledged.map(String.init) ?? "n/a")/200")
        let t1OK = (t1p95?.numeric ?? .infinity) <= CohortJudgement.interactionThresholdMs
        setGate("Large output", delivery.ok && t1OK ? .pass : .fail,
                "delivery \(CohortJudgement.deliveryTrials.joined(separator: ",")) byteExact+cap=\(delivery.ok) failing=\(delivery.failing) T1 p95=\(t1p95.map { "\($0)" } ?? "n/a")")
        evidence.diffCandidates = CohortJudgement.candidates(judged, cpuMemory: evidence.cpuAndMemory)
        let perCandidate = evidence.diffCandidates.map { v in
            "\(v.candidate): p95=\(v.interactionP95Ms.map { "\($0)" } ?? "n/a") interactionOK=\(v.interactionOK.map(String.init) ?? "n/a") deliveryOK=\(v.deliveryOK.map(String.init) ?? "n/a")"
        }
        // The gate needs one candidate meeting the diff interaction threshold on
        // its own T3 run and cohort delivery; adoption stays a maintainer decision.
        let anyOK = evidence.diffCandidates.contains { $0.interactionOK == true && $0.deliveryOK == true }
        setGate("Diff view", anyOK && delivery.ok ? .pass : .fail,
                "preview 5,000 lines; " + perCandidate.joined(separator: "; ") + "; cohort delivery=\(delivery.ok)")
        save()
    }
}

/// Terminal view size for an 80x12 grid with the app's 12 pt monospaced font.
/// Mirrors the app's computation (cell metrics snapped to the backing scale).
enum TerminalGeometry {
    static var cell: CGSize {
        let font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular) as CTFont
        let scale = NSScreen.main?.backingScaleFactor ?? 2
        let height = ceil(CTFontGetAscent(font) + CTFontGetDescent(font) + CTFontGetLeading(font))
        var glyph = CTFontGetGlyphWithName(font, "W" as CFString)
        var advance = CGSize.zero
        CTFontGetAdvancesForGlyphs(font, .horizontal, &glyph, &advance, 1)
        return CGSize(width: (advance.width * scale).rounded() / scale, height: ceil(height * scale) / scale)
    }
    static var width80: Double { Double(80 * cell.width + cell.width / 2) }
    static var height12: Double { Double(12 * cell.height + cell.height / 2) }
}

extension Array {
    subscript(safe i: Int) -> Element? { indices.contains(i) ? self[i] : nil }
}
