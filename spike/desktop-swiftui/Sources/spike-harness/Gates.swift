import AppKit
import SpikeCore

extension Runner {
    /// Automated correctness gates. Human gates stay unexecuted.
    func runGates(_ conn: AppConnection, _ co: Evidence.CoalitionRecord) {
        gate("Decomposed Unicode paste", conn, co) { try self.pasteGate(conn) }
        gate("OSC 52", conn, co) { try self.osc52Gate(conn) }
        gate("TUI/Unicode rendering", conn, co) { try self.tuiGate(conn) }
        gate("Clipboard copy", conn, co) { try self.copyGate(conn) }
        gate("PTY source crash", conn, co) { try self.ptyCrashGate(conn) }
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
        let ts = Injector.paste(pid: conn.pid)
        let ev = try? conn.waitEvent(type: "inputSample", timeout: 3) { $0.u64("eventTimestamp") == ts }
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

    func ptyCrashGate(_ conn: AppConnection) throws -> (Evidence.GateState, String) {
        try conn.request("restore")
        try conn.request("show", ["pane": "terminals"])
        try conn.request("spawn", ["mode": "load", "seconds": 20], timeout: 10)
        Thread.sleep(forTimeInterval: 5)
        let m0 = try conn.request("metrics")
        let terms0 = m0["terminals"] as? [[String: Any]] ?? []
        guard let pid = terms0.first?.int("fixturePid") else { return (.fail, "no fixture pid") }
        kill(pid_t(pid), SIGKILL)
        Thread.sleep(forTimeInterval: 2)
        let t = Date()
        let m1 = try conn.request("metrics", timeout: 1) // app not hung
        let responsive = Date().timeIntervalSince(t) < 1
        Thread.sleep(forTimeInterval: 2)
        let m2 = try conn.request("metrics")
        let terms1 = m1["terminals"] as? [[String: Any]] ?? []
        let terms2 = m2["terminals"] as? [[String: Any]] ?? []
        let disconnected = terms1.first?.bool("connected") == false
        let othersDelivering = (1..<3).allSatisfy { i in
            (terms2[safe: i]?.int("deliveredBytes") ?? 0) > (terms1[safe: i]?.int("deliveredBytes") ?? 0)
        }
        let alive = kill(conn.pid, 0) == 0
        let ok = disconnected && othersDelivering && responsive && alive
        return (ok ? .pass : .fail, "disconnectedShown=\(disconnected) reason=\(terms1.first?.str("disconnectReason") ?? "nil") othersDelivering=\(othersDelivering) responsive=\(responsive) appAlive=\(alive)")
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

    /// Gates derived from the trial runs.
    func summarizeTrialGates() {
        let trials = evidence.runs.compactMap(\.trial)
        func trial(_ n: String) -> Evidence.TrialRecord? { trials.first { $0.trial == n } }
        let deliveryOK = ["T1", "T2", "T3", "T4"].allSatisfy { n in
            guard let t = trial(n), t.delivery.count == 3 else { return false }
            return t.delivery.allSatisfy { $0.byteExact && $0.capRespected }
        }
        let t1p95 = trial("T1")?.interactionP95Ms
        let t3p95 = trial("T3")?.interactionP95Ms
        let resizeOK = ["T2", "T4"].allSatisfy { trial($0)?.resizeAcknowledged == TrialSchedule.resizeCount }
        setGate("Resize storm", resizeOK ? .pass : .fail,
                "T2=\(trial("T2")?.resizeAcknowledged.map(String.init) ?? "n/a")/200 T4=\(trial("T4")?.resizeAcknowledged.map(String.init) ?? "n/a")/200")
        let t1OK = (t1p95?.numeric ?? .infinity) <= 100
        setGate("Large output", deliveryOK && t1OK ? .pass : .fail, "delivery T1-T4 byteExact+cap=\(deliveryOK) T1 p95=\(t1p95.map { "\($0)" } ?? "n/a")")
        let t3OK = (t3p95?.numeric ?? .infinity) <= 100
        setGate("Diff view", t3OK ? .pass : .fail, "candidate=\(diffCandidate) preview 5,000 lines; T3 p95=\(t3p95.map { "\($0)" } ?? "n/a")")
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
