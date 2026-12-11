import CoreGraphics
import Foundation
import Testing
@testable import SpikeCore

// Readiness handshake evaluation, with synthetic replies only. Nothing here
// launches the app or posts an event.

private let windowCG: [Double] = [100, 50, 800, 600] // x 100...900, y 50...650

private func base(_ extra: [String: Any]) -> [String: Any] {
    var r: [String: Any] = ["ok": true, "appActive": true, "windowKey": true, "miniaturized": false,
                            "windowFrameCG": windowCG]
    r.merge(extra) { _, new in new }
    return r
}

private var readyTerminal: [String: Any] { base(["inWindow": true, "firstResponder": true]) }
private var readyDiff: [String: Any] { base(["candidateShown": true, "probeActive": true, "mounted": true,
                              "frameCG": [300.0, 200.0, 400.0, 300.0]]) }

@Suite("Readiness")
struct ReadinessTests {
    @Test("terminal is ready when key, frontmost and first responder")
    func terminalReady() {
        let r = Readiness.evaluate(.terminal(0), reply: readyTerminal, frontmostIsApp: true)
        #expect(r.ready)
        #expect(r.missing.isEmpty)
        #expect(r.target == "terminal 1")
        #expect(r.eventLocation == nil)
    }

    @Test("each missing terminal condition is reported", arguments: [
        ("appActive", false, "app not active"),
        ("windowKey", false, "window not key"),
        ("miniaturized", true, "window minimized"),
        ("inWindow", false, "terminal 2 not in the window"),
        ("firstResponder", false, "terminal 2 not first responder"),
    ])
    func terminalMissing(key: String, value: Bool, reason: String) {
        var reply = readyTerminal
        reply[key] = value
        let r = Readiness.evaluate(.terminal(1), reply: reply, frontmostIsApp: true)
        #expect(!r.ready)
        #expect(r.missing == [reason])
    }

    @Test("absent fields count as not ready")
    func absentFields() {
        let r = Readiness.evaluate(.terminal(0), reply: ["ok": true], frontmostIsApp: true)
        #expect(!r.ready)
        #expect(r.missing == ["app not active", "window not key", "terminal 1 not in the window",
                              "terminal 1 not first responder"])
    }

    @Test("not frontmost is not ready even if the app says key")
    func notFrontmost() {
        let r = Readiness.evaluate(.terminal(0), reply: readyTerminal, frontmostIsApp: false)
        #expect(!r.ready)
        #expect(r.missing == ["app not frontmost"])
    }

    @Test("diff is ready with the event location at the centre of its frame")
    func diffReady() {
        let r = Readiness.evaluate(.diff("B2"), reply: readyDiff, frontmostIsApp: true)
        #expect(r.ready)
        #expect(r.target == "diff B2")
        #expect(r.eventLocation == CGPoint(x: 500, y: 350))
    }

    @Test("each missing diff condition is reported", arguments: [
        ("candidateShown", false, "diff B1 not shown"),
        ("probeActive", false, "diff B1 scroll probe not active"),
        ("mounted", false, "diff B1 view not mounted in the window"),
    ])
    func diffMissing(key: String, value: Bool, reason: String) {
        var reply = readyDiff
        reply[key] = value
        let r = Readiness.evaluate(.diff("B1"), reply: reply, frontmostIsApp: true)
        #expect(!r.ready)
        #expect(r.missing == [reason])
        #expect(r.eventLocation == nil)
    }

    @Test("diff frame missing, malformed or empty is not ready")
    func diffFrameUnavailable() {
        for frame: Any? in [nil, [1.0, 2.0, 3.0], [300.0, 200.0, 0.0, 300.0]] {
            var reply = readyDiff
            reply["frameCG"] = frame
            let r = Readiness.evaluate(.diff("B1"), reply: reply, frontmostIsApp: true)
            #expect(!r.ready)
            #expect(r.missing == ["diff B1 frame unavailable or empty"])
            #expect(r.eventLocation == nil)
        }
    }

    @Test("diff centre outside the window, or window frame missing, is not ready")
    func diffCentreOutside() {
        var outside = readyDiff
        outside["frameCG"] = [1000.0, 200.0, 100.0, 100.0]
        var noWindow = readyDiff
        noWindow["windowFrameCG"] = nil
        for reply in [outside, noWindow] {
            let r = Readiness.evaluate(.diff("B1"), reply: reply, frontmostIsApp: true)
            #expect(!r.ready)
            #expect(r.missing == ["diff B1 centre outside the window"])
            #expect(r.eventLocation == nil)
        }
    }

    @Test("AppKit screen rect flips to CG global coordinates")
    func cgFlip() {
        // Primary display 1000 pt tall; a view 100 pt above the bottom, 200 pt tall.
        let cg = Readiness.cgRect(fromAppKit: CGRect(x: 10, y: 100, width: 300, height: 200), primaryScreenHeight: 1000)
        #expect(cg == CGRect(x: 10, y: 700, width: 300, height: 200))
        #expect(Readiness.rect(Readiness.encode(cg)) == cg)
    }

    @Test("ready command arguments name the target")
    func arguments() {
        #expect(Readiness.Target.terminal(2).arguments as NSDictionary == ["target": "terminal", "terminal": 2] as NSDictionary)
        #expect(Readiness.Target.diff("B1").arguments as NSDictionary == ["target": "diff", "candidate": "B1"] as NSDictionary)
    }
}

@Suite("ShowRequest")
struct ShowRequestTests {
    @Test("the harness's own arguments parse to the pane and candidate it asked for", arguments: [
        (ControlPane.terminals, nil as String?), (.diff, "B1"), (.diff, "B2"),
    ])
    func harnessVocabularyRoundTrip(pane: ControlPane, candidate: String?) {
        let a = ShowRequest.arguments(pane, candidate: candidate)
        let r = ShowRequest.parse(pane: a["pane"] as? String, candidate: a["candidate"] as? String)
        #expect(r == .success(.init(pane: pane, candidate: candidate)))
    }

    @Test("pane and candidate match case-insensitively (the run-2 defect sent \"diff\" to an app matching \"Diff\")",
          arguments: ["diff", "Diff", "DIFF", " diff "])
    func caseInsensitive(pane: String) {
        #expect(ShowRequest.parse(pane: pane, candidate: "b2") == .success(.init(pane: .diff, candidate: "B2")))
    }

    @Test("unknown names are rejected, never silently ignored")
    func rejections() {
        #expect(ShowRequest.parse(pane: "diffs", candidate: nil) == .failure(.unknownPane("diffs")))
        #expect(ShowRequest.parse(pane: "diff", candidate: "B3") == .failure(.unknownCandidate("B3")))
        #expect(ShowRequest.parse(pane: nil, candidate: nil) == .failure(.empty))
    }

    @Test("a candidate alone keeps the current pane")
    func candidateOnly() {
        #expect(ShowRequest.parse(pane: nil, candidate: "B1") == .success(.init(pane: nil, candidate: "B1")))
    }
}
