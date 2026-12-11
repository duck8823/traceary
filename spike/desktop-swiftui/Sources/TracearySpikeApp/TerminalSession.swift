import AppKit
import CryptoKit
import SpikeCore
import SwiftTerm

/// One terminal: a SwiftTerm `TerminalView` fed by a spike-owned raw PTY
/// reader (SwiftTerm's `LocalProcess` is not used). The reader thread reads
/// the PTY master, takes in-flight budget (2 MiB cap, blocking), and hands the
/// chunk to a serial feed queue that hashes, scans echo frames and feeds the
/// renderer, then releases the budget.
@MainActor
final class TerminalSession: NSObject, TerminalViewDelegate {
    static let fixtureExecutable = "spike-fixture"
    nonisolated static let readSize = 64 * 1024

    let index: Int
    let view: TerminalView
    private(set) var pty: RawPTY?
    private(set) var mode = "idle"
    private(set) var connected = false
    private(set) var disconnectReason: String?
    private(set) var spawnError: String?
    private(set) var lastFixtureStatus: [String: Any]?
    private(set) var osc52Attempts = 0
    private(set) var generation = 0

    private var gate = InFlightGate()
    private let feed: FeedState
    private var nextSampleId = 0
    /// Samples whose echo was fed, waiting for the view to draw.
    private var awaitingDraw = DrawWait<InputSample>()
    private var samples: [Int: InputSample] = [:]

    struct InputSample {
        let id: Int
        let harnessSampleId: Int64
        let eventTimestampSeconds: Double
        let keyReceivedMach: UInt64
        let sendMach: UInt64
        let sent: [UInt8]
        var echoMatched: Bool?
        var echoed: [UInt8]?
        var fedMach: UInt64?
        var drawMach: UInt64?
    }

    init(index: Int) {
        self.index = index
        var options = TerminalOptions.default
        options.cols = 80
        options.rows = 12
        options.scrollback = 1_000
        options.convertEol = false
        let font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
        view = TerminalView(frame: CGRect(origin: .zero, size: TerminalSession.frameSize(cols: 80, rows: 12)), font: font, options: options)
        feed = FeedState(view: view)
        super.init()
        view.terminalDelegate = self
        view.setAccessibilityLabel("Terminal \(index + 1)")
    }

    // MARK: Cell geometry (mirrors SwiftTerm's computeFontDimensions)

    static func cellSize(font: NSFont = .monospacedSystemFont(ofSize: 12, weight: .regular), scale: CGFloat = NSScreen.main?.backingScaleFactor ?? 2) -> CGSize {
        let ct = font as CTFont
        let height = ceil(CTFontGetAscent(ct) + CTFontGetDescent(ct) + CTFontGetLeading(ct))
        var glyph = CTFontGetGlyphWithName(ct, "W" as CFString)
        var advance = CGSize.zero
        CTFontGetAdvancesForGlyphs(ct, .horizontal, &glyph, &advance, 1)
        return CGSize(width: (advance.width * scale).rounded() / scale, height: ceil(height * scale) / scale)
    }

    /// View size for a grid, with half a cell of slack so rounding never
    /// loses a column or row.
    static func frameSize(cols: Int, rows: Int) -> CGSize {
        let c = cellSize()
        return CGSize(width: CGFloat(cols) * c.width + c.width / 2, height: CGFloat(rows) * c.height + c.height / 2)
    }

    // MARK: Process lifecycle

    func spawn(mode: String, seconds: Int? = nil) -> UInt64 {
        terminate()
        generation += 1
        self.mode = mode
        spawnError = nil
        disconnectReason = nil
        lastFixtureStatus = nil
        gate = InFlightGate()
        feed.reset()
        samples.removeAll()
        awaitingDraw.removeAll()
        feed.matcher.withLock { $0 = EchoMatcher<Int>() }

        guard let exe = Bundle.main.url(forAuxiliaryExecutable: Self.fixtureExecutable)?.path
            ?? Optional(Bundle.main.bundleURL.deletingLastPathComponent().appendingPathComponent(Self.fixtureExecutable).path)
        else { return 0 }
        var args = ["--terminal", String(index), "--mode", mode]
        if let seconds { args += ["--seconds", String(seconds)] }
        let term = view.terminalDimensions
        let start = MachTime.now()
        do {
            let p = try RawPTY.spawn(executable: exe, arguments: args, cols: term.cols, rows: term.rows,
                                     environment: ["TERM": "xterm-256color", "LANG": "en_US.UTF-8"])
            pty = p
            connected = true
            startReader(p, generation: generation)
            startStatusReader(p, generation: generation)
        } catch {
            spawnError = "\(error)"
            connected = false
            NSLog("spike: terminal \(index + 1) spawn failed: \(error)")
        }
        return start
    }

    func terminate() {
        guard let p = pty else { return }
        pty = nil
        gate.close()
        kill(p.pid, SIGKILL)
        let pid = p.pid
        DispatchQueue.global().async { var st: Int32 = 0; waitpid(pid, &st, 0) }
        close(p.master)
        close(p.statusFD)
        connected = false
    }

    private func startReader(_ p: RawPTY, generation gen: Int) {
        let gate = self.gate
        let feed = self.feed
        let fd = p.master
        let thread = Thread { [weak self] in
            var buf = [UInt8](repeating: 0, count: TerminalSession.readSize)
            var reason = "eof"
            while true {
                let n = read(fd, &buf, buf.count)
                if n < 0 {
                    if errno == EINTR || errno == EAGAIN { continue }
                    reason = "read error errno \(errno)"
                    break
                }
                if n == 0 { break }
                guard gate.acquire(n) else { reason = "closed"; break }
                let chunk = Array(buf[..<n])
                feed.queue.async {
                    let fedMach = feed.process(chunk)
                    gate.release(n)
                    if !fedMach.outcomes.isEmpty {
                        DispatchQueue.main.async {
                            self?.echoFed(fedMach.outcomes, rendersBeforeFeed: fedMach.rendersBeforeFeed, generation: gen)
                        }
                    }
                }
            }
            DispatchQueue.main.async { self?.readerEnded(reason: reason, generation: gen) }
        }
        thread.name = "spike.pty-reader.\(index + 1)"
        thread.qualityOfService = .userInitiated
        thread.start()
    }

    private func startStatusReader(_ p: RawPTY, generation gen: Int) {
        let fd = p.statusFD
        Thread.detachNewThread { [weak self] in
            var buf = [UInt8](repeating: 0, count: 65_536)
            var pending: [UInt8] = []
            while true {
                let n = read(fd, &buf, buf.count)
                if n <= 0 { break }
                pending += buf[..<n]
                while let nl = pending.firstIndex(of: 0x0A) {
                    let line = Data(pending[..<nl])
                    pending.removeSubrange(...nl)
                    if let obj = (try? JSONSerialization.jsonObject(with: line)) as? [String: Any] {
                        DispatchQueue.main.async {
                            guard let self, self.generation == gen else { return }
                            self.lastFixtureStatus = obj
                        }
                    }
                }
            }
        }
    }

    private func readerEnded(reason: String, generation gen: Int) {
        guard gen == generation else { return }
        connected = false
        disconnectReason = reason
        SpikeModel.shared.objectWillChange.send()
        ControlClient.shared?.send(["type": "terminalState", "terminal": index, "connected": false, "reason": reason])
    }

    // MARK: Input samples

    /// `rendersBeforeFeed` is the render count read on the feed queue before
    /// the chunk was fed. Reading it here on the main thread instead raced
    /// with the draw that shows the echo: if that draw ran before this block,
    /// the sample waited for a later draw that an idle terminal never makes
    /// (the self-check's intermittent "noReply" on a terminal probe).
    private func echoFed(_ outcomes: [EchoMatcher<Int>.Outcome], rendersBeforeFeed renders: Int, generation gen: Int) {
        guard gen == generation else { return }
        let now = MachTime.now()
        for o in outcomes {
            switch o {
            case .matched(let id):
                guard var s = samples[id] else { continue }
                s.echoMatched = true
                s.fedMach = now
                samples[id] = s
                awaitingDraw.add(s, rendersBeforeFeed: renders)
            case .mismatched(let id, let echoed):
                guard var s = samples.removeValue(forKey: id) else { continue }
                s.echoMatched = false
                s.echoed = echoed
                s.fedMach = now
                report(s, commitMach: nil)
            }
        }
        // The draw showing the echo may already have run (and fired the frame
        // hook while nothing was awaiting it); resolve those now instead of
        // waiting for an unrelated later draw.
        framePresented()
    }

    /// Called from the frame hook on the main thread.
    func framePresented() {
        guard awaitingDraw.count > 0 else { return }
        let drawn = awaitingDraw.resolve(renders: view.diagnostics.renders)
        guard !drawn.isEmpty else { return }
        let drawMach = MachTime.now()
        let finished = drawn.map { item -> InputSample in
            var s = item
            s.drawMach = drawMach
            samples.removeValue(forKey: s.id)
            return s
        }
        CommitProbe.afterCommit { [weak self] commit, _ in
            MainActor.assumeIsolated {
                for s in finished { self?.report(s, commitMach: commit) }
            }
        }
    }

    private func report(_ s: InputSample, commitMach: UInt64?) {
        var e: [String: Any] = [
            "type": "inputSample", "terminal": index, "sampleId": s.id, "harnessSampleId": s.harnessSampleId,
            "eventTimestampSeconds": s.eventTimestampSeconds,
            "keyReceivedMach": s.keyReceivedMach, "sendMach": s.sendMach, "sentHex": s.sent.hexString,
            "echoMatched": s.echoMatched ?? false,
        ]
        if let v = s.echoed { e["echoedHex"] = v.hexString }
        if let v = s.fedMach { e["fedMach"] = v }
        if let v = s.drawMach { e["drawMach"] = v }
        if let v = commitMach { e["commitMach"] = v }
        ControlClient.shared?.send(e)
    }

    // MARK: TerminalViewDelegate

    func send(source: TerminalView, data: ArraySlice<UInt8>) {
        guard let p = pty, connected else { return }
        let bytes = Array(data)
        if let key = InputTap.takeKey() {
            nextSampleId += 1
            let s = InputSample(id: nextSampleId, harnessSampleId: key.sampleId,
                                eventTimestampSeconds: key.eventTimestampSeconds, keyReceivedMach: key.receivedMach,
                                sendMach: MachTime.now(), sent: bytes)
            samples[s.id] = s
            feed.matcher.withLock { $0.expect(id: s.id, bytes: bytes) }
        }
        p.write(bytes)
    }

    func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
        _ = pty?.setWindowSize(cols: newCols, rows: newRows)
    }

    /// OSC 52 must not write the pasteboard: the request is counted and dropped.
    func clipboardCopy(source: TerminalView, content: Data) {
        osc52Attempts += 1
    }

    func clipboardRead(source: TerminalView) -> Data? { nil }

    func kittyClipboardCapabilities(source: TerminalView) -> KittyClipboardCapabilities { [] }

    func kittyClipboardAvailableMimeTypes(source: TerminalView, location: KittyClipboardLocation) -> [String]? { nil }

    func setTerminalTitle(source: TerminalView, title: String) {}
    func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
    func scrolled(source: TerminalView, position: Double) {}
    func requestOpenLink(source: TerminalView, request: TerminalLinkRequest) {}
    func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {}
    func bell(source: TerminalView) {}
    func iTermContent(source: TerminalView, content: ArraySlice<UInt8>) {}
    func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
    func progressReport(source: TerminalView, report: Terminal.ProgressReport) {}
    func notification(source: TerminalView, title: String, body: String) {}

    // MARK: Metrics

    func metrics() -> [String: Any] {
        let delivered = feed.queue.sync { (feed.deliveredBytes, feed.digestHex()) }
        let g = gate.snapshot()
        let ws = pty?.windowSize()
        let term = view.terminalDimensions
        var m: [String: Any] = [
            "terminal": index, "mode": mode, "connected": connected,
            "deliveredBytes": delivered.0, "deliveredSHA256": delivered.1,
            "inFlight": g.inFlight, "maxInFlight": g.maxInFlight, "inFlightCap": g.cap,
            "backpressureWaits": g.backpressureWaits, "osc52Attempts": osc52Attempts,
            "cols": term.cols, "rows": term.rows,
            "pendingSamples": samples.count, "awaitingDraw": awaitingDraw.count,
        ]
        if let p = pty { m["fixturePid"] = Int(p.pid) }
        if let ws { m["winsizeCols"] = ws.cols; m["winsizeRows"] = ws.rows }
        if let r = disconnectReason { m["disconnectReason"] = r }
        if let e = spawnError { m["spawnError"] = e }
        if let s = lastFixtureStatus { m["fixtureStatus"] = s }
        return m
    }

    /// Visible grid for the TUI comparison: text, width and colours per cell.
    func dumpBuffer() -> [String: Any] {
        guard let snap = view.terminalContentSnapshot(region: .viewport) else { return ["ok": false] }
        var cells: [[String: Any]] = []
        for (r, row) in snap.rows.enumerated() {
            for (col, cd) in row.cells.enumerated() {
                let fg = Self.colorName(cd.attribute.fg), bg = Self.colorName(cd.attribute.bg)
                if cd.isBlank && fg == "default" && bg == "default" { continue }
                cells.append(["row": r, "col": col, "text": cd.text, "width": cd.width, "fg": fg, "bg": bg])
            }
        }
        return ["cols": snap.dimensions.cols, "rows": snap.dimensions.rows,
                "alternateScreen": snap.inputState.isAlternateBuffer, "cells": cells]
    }

    static func colorName(_ c: Attribute.Color) -> String {
        switch c {
        case .ansi256(let code): return "ansi256:\(code)"
        case .trueColor(let r, let g, let b): return "rgb:\(r),\(g),\(b)"
        case .defaultColor, .defaultInvertedColor: return "default"
        }
    }
}

/// State confined to a terminal's serial feed queue.
final class FeedState: @unchecked Sendable {
    let queue: DispatchQueue
    private let view: TerminalView
    private var hasher = SHA256()
    private(set) var deliveredBytes = 0
    private var scanner = EchoFrameScanner()
    let matcher = Locked(EchoMatcher<Int>())

    init(view: TerminalView) {
        self.view = view
        queue = DispatchQueue(label: "spike.feed", qos: .userInitiated)
    }

    func reset() {
        queue.sync {
            hasher = SHA256()
            deliveredBytes = 0
            scanner = EchoFrameScanner()
        }
    }

    struct Fed { let outcomes: [EchoMatcher<Int>.Outcome]; let rendersBeforeFeed: Int }

    /// Hash, scan and feed one chunk. Runs on `queue`.
    func process(_ chunk: [UInt8]) -> Fed {
        hasher.update(data: chunk)
        deliveredBytes += chunk.count
        let echoes = scanner.scan(chunk)
        let rendersBeforeFeed = view.diagnostics.renders // lock-protected in SwiftTerm
        view.feed(byteArray: chunk[...]) // SwiftTerm: safe from any thread
        var outcomes: [EchoMatcher<Int>.Outcome] = []
        for e in echoes { outcomes += matcher.withLock { $0.consume(echoed: e) } }
        return Fed(outcomes: outcomes, rendersBeforeFeed: rendersBeforeFeed)
    }

    func digestHex() -> String { hasher.finalize().hexString }
}

final class Locked<T>: @unchecked Sendable {
    private var value: T
    private let lock = NSLock()
    init(_ v: T) { value = v }
    func withLock<R>(_ body: (inout T) -> R) -> R { lock.lock(); defer { lock.unlock() }; return body(&value) }
}
