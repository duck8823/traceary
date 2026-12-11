import Foundation
import Testing
@testable import SpikeCore

// Unit tests of harness and app logic with synthetic data only. Nothing here
// launches the app or takes a startup/latency/CPU/memory measurement.

@Suite struct StatsTests {
    @Test("nearest-rank p95 at n=5 is the maximum")
    func p95OfFive() {
        #expect(Stats.nearestRank([0.9, 1.2, 0.7, 2.1, 1.0], percentile: 95) == 2.1)
    }

    @Test("nearest-rank p95 at n=400 is rank 380")
    func p95OfFourHundred() {
        let values = (1...400).map(Double.init).shuffled()
        #expect(Stats.nearestRank(values, percentile: 95) == 380)
    }

    @Test("failed samples enter the p95 as +inf")
    func failedSamples() {
        var samples = (1...400).map { LatencyValue.ms(Double($0)) }
        #expect(Stats.nearestRank(samples, percentile: 95) == .ms(380))
        for i in 0..<20 { samples[i] = .failed } // 20 failures: rank 380 is still finite
        #expect(Stats.nearestRank(samples, percentile: 95) == .ms(400))
        samples[20] = .failed // 21 failures push +inf into rank 380
        #expect(Stats.nearestRank(samples, percentile: 95) == .failed)
        #expect(Stats.nearestRank(samples, percentile: 95)?.numeric == .infinity)
    }

    @Test("LatencyValue encodes failure as +inf string")
    func latencyCoding() throws {
        let data = try JSONEncoder().encode([LatencyValue.ms(12.5), .failed])
        #expect(String(decoding: data, as: UTF8.self) == "[12.5,\"+inf\"]")
        let decoded = try JSONDecoder().decode([LatencyValue].self, from: data)
        #expect(decoded == [.ms(12.5), .failed])
    }
}

@Suite struct ScheduleTests {
    @Test("interaction samples: 400 at 125 ms inside 5-55 s")
    func interaction() {
        let o = TrialSchedule.interactionOffsets
        #expect(o.count == 400)
        #expect(o.first == 5)
        #expect(o.last! < 55 && abs(o.last! - 54.875) < 1e-9)
        #expect(TrialSchedule.terminal(forSample: 0) == 0)
        #expect(TrialSchedule.terminal(forSample: 4) == 1)
    }

    @Test("resize storm: 200 at 150 ms ending by 35 s, consecutive sizes differ")
    func resize() {
        let o = TrialSchedule.resizeOffsets
        #expect(o.count == 200)
        #expect(o.first == 5)
        #expect(o.last! <= 35 && abs(o.last! - 34.85) < 1e-9)
        for i in 1..<200 {
            let a = TrialSchedule.resizeSize(index: i - 1), b = TrialSchedule.resizeSize(index: i)
            #expect(a.width != b.width || a.height != b.height)
        }
    }
}

@Suite struct ResizeValidatorTests {
    let ms: (UInt64, UInt64) -> Double = { Double(Int64($1) - Int64($0)) } // 1 tick = 1 ms

    func req(_ id: Int, _ t: UInt64) -> ResizeRequest { ResizeRequest(resizeId: id, sentMach: t, width: 100, height: 50) }
    func ack(_ id: Int, _ t: UInt64, main: Bool = true, cols: Int = 80, winsize: Int = 80) -> ResizeAck {
        ResizeAck(resizeId: id, ackMach: t, mainThread: main, appliedWidth: 100, appliedHeight: 50,
                  terminals: [TerminalSizeAck(cols: cols, rows: 12, winsizeCols: winsize, winsizeRows: 12)])
    }

    @Test("all acknowledged in order and in time")
    func pass() {
        let v = ResizeValidator.validate(requests: [req(1, 0), req(2, 150)], acks: [ack(1, 10), ack(2, 160)], toMs: ms)
        #expect(v.allSatisfy { $0.ok })
    }

    @Test("missing, duplicate, out-of-order, late, off-main and winsize mismatch are failures")
    func failures() {
        let v = ResizeValidator.validate(
            requests: [req(1, 0), req(2, 150), req(3, 300), req(4, 450), req(5, 600)],
            acks: [ack(2, 160), ack(1, 170), ack(2, 165), ack(3, 1400), ack(4, 460, main: false), ack(5, 610, winsize: 81)],
            toMs: ms)
        #expect(v[0].ok)
        #expect(v[1].failures == [.duplicate, .outOfOrder]) // 2's first ack arrived before 1's
        #expect(v[2].failures == [.late])
        #expect(v[3].failures == [.notMainThread])
        #expect(v[4].failures == [.winsizeMismatch])
        let missing = ResizeValidator.validate(requests: [req(9, 0)], acks: [], toMs: ms)
        #expect(missing[0].failures == [.missing])
    }

    @Test("an acknowledgement arriving before an earlier request's ack is out of order")
    func outOfOrder() {
        let v = ResizeValidator.validate(requests: [req(1, 0), req(2, 150)], acks: [ack(2, 160), ack(1, 170)], toMs: ms)
        #expect(v[0].ok)
        #expect(v[1].failures == [.outOfOrder])
    }
}

@Suite struct ProcessSetTests {
    @Test("fixture children and their descendants are excluded, other coalition members kept")
    func exclusion() {
        let all = [
            ProcessRecord(pid: 100, ppid: 1, coalitionId: 7, executableName: "TracearySpike"),
            ProcessRecord(pid: 101, ppid: 100, coalitionId: 7, executableName: "spike-fixture"),
            ProcessRecord(pid: 102, ppid: 101, coalitionId: 7, executableName: "sh"),
            ProcessRecord(pid: 103, ppid: 1, coalitionId: 7, executableName: "com.apple.WebKit.Networking"),
            ProcessRecord(pid: 200, ppid: 1, coalitionId: 8, executableName: "spike-harness"),
        ]
        let set = ProcessSet.measured(all: all, appCoalition: 7, fixtureExecutable: "spike-fixture")
        #expect(set.map(\.pid) == [100, 103])
    }

    @Test("CPU percent of one logical CPU from cumulative ticks")
    func cpu() {
        let pct = CPUAccounting.percentOfOneCPU(start: [1: 100, 2: 0], end: [1: 600, 2: 500, 3: 1000],
                                                windowNs: 100_000, ticksToNs: { $0 })
        #expect(pct == 2) // (500 + 500 + 1000) / 100_000 * 100
    }
}

@Suite struct EchoTests {
    @Test("echo frame round trip across arbitrary splits")
    func scanSplit() {
        let frame = EchoFrame.encode(Fixtures.pasteBytes)
        let stream = Array("noise\u{1B}]7770;".utf8) + frame + Array("tail".utf8) + EchoFrame.encode([0x61])
        for split in 1..<stream.count {
            var s = EchoFrameScanner()
            let found = s.scan(stream[..<split]) + s.scan(stream[split...])
            #expect(found == [Fixtures.pasteBytes, [0x61]])
        }
    }

    @Test("matcher pairs coalesced echoes with samples in FIFO order")
    func matcher() {
        var m = EchoMatcher<Int>()
        m.expect(id: 1, bytes: [0x61])
        m.expect(id: 2, bytes: [0x62, 0x63])
        #expect(m.consume(echoed: [0x61, 0x62]) == [.matched(1)])
        #expect(m.consume(echoed: [0x64]) == [.mismatched(2, echoed: [0x62, 0x64])])
        #expect(m.pendingCount == 0)
    }
}

@Suite struct GeneratorTests {
    @Test("load stream is deterministic, printable, CR LF terminated, distinct per terminal")
    func load() {
        var a = LoadGenerator(terminal: 0), b = LoadGenerator(terminal: 0), c = LoadGenerator(terminal: 1)
        let x = a.next(10_000), y = b.next(4_000) + b.next(6_000), z = c.next(10_000)
        #expect(x == y)
        #expect(x != z)
        #expect(x.allSatisfy { (0x21...0x7E).contains($0) || $0 == 0x20 || $0 == 0x0D || $0 == 0x0A })
        #expect(x[78] == 0x0D && x[79] == 0x0A)
        #expect(LoadGenerator.totalBytes == 62_914_560)
    }

    @Test("paste fixture is the protocol's 13 bytes and UTF-16 length 8, not normalized")
    func paste() {
        #expect(Fixtures.pasteBytes.count == 13)
        #expect(Fixtures.pasteString.utf16.count == 8)
        #expect(Array(Fixtures.pasteString.utf8) == Fixtures.pasteBytes)
    }

    @Test("diff input has 100,000 lines")
    func diff() {
        let lines = Fixtures.diffInput().split(separator: 0x0A, omittingEmptySubsequences: false).dropLast()
        #expect(lines.count == 100_000)
    }

    @Test("in-flight gate never exceeds the cap and blocks the producer")
    func gate() async {
        let gate = InFlightGate(cap: 1000)
        #expect(gate.acquire(600))
        let released = Task.detached { () -> Bool in
            let ok = gate.acquire(600) // blocks until the first 600 are released
            return ok
        }
        try? await Task.sleep(for: .milliseconds(50))
        #expect(gate.snapshot().inFlight == 600)
        gate.release(600)
        #expect(await released.value)
        let snap = gate.snapshot()
        #expect(snap.maxInFlight <= 1000)
        #expect(snap.backpressureWaits == 1)
    }
}

@Suite struct TUICompareTests {
    func dump(from grid: Fixtures.ExpectedGrid) -> [String: Any] {
        ["cols": grid.cols, "rows": grid.rows, "alternateScreen": grid.alternateScreen,
         "cells": grid.cells.map { c -> [String: Any] in
             ["row": c.row, "col": c.col, "text": c.text, "width": c.width, "fg": c.fg ?? "default", "bg": c.bg ?? "default"]
         }]
    }

    @Test("a dump equal to the expected grid has no differences")
    func equal() {
        #expect(TUICompare.compare(expected: Fixtures.tuiExpected, dump: dump(from: Fixtures.tuiExpected)).isEmpty)
    }

    @Test("a split ZWJ sequence, a wrong colour and a stray cell are reported")
    func differences() {
        var g = Fixtures.tuiExpected
        let zwj = g.cells.firstIndex { $0.row == 3 && $0.col == 0 }!
        g.cells[zwj].text = "\u{1F469}"
        let red = g.cells.firstIndex { $0.row == 4 && $0.col == 0 }!
        g.cells[red].fg = "ansi256:1"
        g.cells.append(Fixtures.ExpectedCell(row: 2, col: 40, text: "x", width: 1, fg: nil, bg: nil))
        #expect(TUICompare.compare(expected: Fixtures.tuiExpected, dump: dump(from: g)).count == 3)
    }

    @Test("expected copy text and normalization")
    func text() {
        let t = TUICompare.normalize(TUICompare.text(of: Fixtures.tuiExpected))
        #expect(t.split(separator: "\n", omittingEmptySubsequences: false).count == 7)
        #expect(t.hasPrefix("┌──────────┐\n│ 日本語 │\n"))
        #expect(TUICompare.normalize("a  \r\nb\n\n") == "a\nb")
    }

    @Test("evidence encodes failed samples as +inf and lists every protocol gate")
    func evidence() throws {
        var e = Evidence(runStartUTC: "2026-12-11T00:00:00Z", spikeCommit: "abc", packageResolvedSHA256: "def",
                         fixtureHashes: ["paste.bin": sha256Hex(Fixtures.pasteBytes)],
                         environment: .init(machine: "synthetic", cpuCores: 1, memoryBytes: 1, displays: 1, osVersion: "0", osBuild: "0", arch: "arm64", toolchain: "t"))
        var run = Evidence.Run(name: "T1", startedUTC: "x", status: .aborted)
        var trial = Evidence.TrialRecord(trial: "T1", foreground: true, loadStartMach: 1)
        trial.interactionSamples = [.init(index: 0, terminal: 0, scheduledOffset: 5, harnessSampleId: 1, startMach: 2, commitMach: nil, appEventTimestampSeconds: nil, echoMatched: nil, latencyMs: .failed, failure: "synthetic")]
        run.trial = trial
        run.abortCause = "synthetic"
        e.runs = [run]
        e.gates = Evidence.protocolGates.map { .init(gate: $0, state: .unexecuted, detail: "") }
        let json = String(decoding: try e.encoded(), as: UTF8.self)
        #expect(json.contains("\"latencyMs\" : \"+inf\""))
        #expect(json.contains("\"Multi-monitor\""))
        #expect(json.contains("\"protocolAmendments\""))
        #expect(json.contains("\"cpuAndMemory\""))
        #expect(Evidence.protocolGates.count == 16)
    }
}
