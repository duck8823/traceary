import AppKit
import Combine
import SpikeCore
import SwiftTerm
import SwiftUI

enum Pane: String, CaseIterable, Identifiable {
    case terminals = "Terminals"
    case diff = "Diff"
    var id: String { rawValue }
}

enum DiffCandidate: String, CaseIterable, Identifiable {
    case b1 = "B1"
    case b2 = "B2"
    var id: String { rawValue }
    var title: String { self == .b1 ? "B1 SwiftUI" : "B2 TextKit 2" }
}

@MainActor
final class SpikeModel: ObservableObject {
    static let shared = SpikeModel()

    @Published var pane: Pane? = .terminals
    @Published var diffCandidate: DiffCandidate = .b1
    /// Size of each terminal view in points; resize requests change it.
    @Published var terminalSize = TerminalSession.frameSize(cols: 80, rows: 12)

    let sessions = (0..<3).map { TerminalSession(index: $0) }
    let diff = DiffDocument.load()

    weak var window: NSWindow?
    /// Mounted diff candidate views, by candidate (see `DiffFrameAnchor`).
    var diffAnchors: [String: WeakView] = [:]

    private init() {}

    /// Default launch: terminal 1 shows the TUI fixture, terminal 2 idles,
    /// terminal 3 emits the OSC 52 probe. No load runs without the harness.
    func spawnDefault() {
        let modes = ["tui", "idle", "osc52"]
        for (s, m) in zip(sessions, modes) { _ = s.spawn(mode: m) }
    }

    func framePresented() {
        for s in sessions { s.framePresented() }
    }

    // MARK: Test-only commands (only reachable through the harness channel)

    func handle(command msg: [String: Any], reply: @escaping ([String: Any]) -> Void) {
        let cmd = msg["cmd"] as? String ?? ""
        let receivedMach = MachTime.now()
        switch cmd {
        case "status":
            reply(["ok": true, "pid": Int(getpid()), "terminals": sessions.map { $0.metrics() }])

        case "spawn":
            let mode = msg["mode"] as? String ?? "idle"
            let seconds = msg["seconds"] as? Int
            var starts: [UInt64] = []
            for s in sessions { starts.append(s.spawn(mode: mode, seconds: seconds)) }
            // Amendment 1 item 1: raw mode read back on each terminal before its load runs.
            let raw = sessions.map { $0.pty?.rawModeVerified() ?? false }
            reply(["ok": sessions.allSatisfy(\.connected), "spawnMach": starts, "rawModeVerified": raw,
                   "fixturePids": sessions.compactMap { $0.pty.map { Int($0.pid) } },
                   "errors": sessions.compactMap(\.spawnError)])

        case "show":
            // Control-channel names come from SpikeCore (`ControlPane`), not
            // from the display labels; unknown names are rejected, never
            // acknowledged as if applied.
            switch ShowRequest.parse(pane: msg["pane"] as? String, candidate: msg["candidate"] as? String) {
            case .failure(let rejection):
                reply(["ok": false, "error": rejection.description])
            case .success(let parsed):
                if let p = parsed.pane { pane = p == .diff ? .diff : .terminals }
                if let c = parsed.candidate, let d = DiffCandidate(rawValue: c) { diffCandidate = d }
                DiffScrollProbe.activeCandidate = pane == .diff ? diffCandidate.rawValue : nil
                CommitProbe.afterCommit { [weak self] commit, _ in
                    MainActor.assumeIsolated {
                        reply(["ok": true, "commitMach": commit, "pane": self?.pane == .diff ? "diff" : "terminals",
                               "candidate": self?.diffCandidate.rawValue ?? ""])
                    }
                }
            }

        case "focus":
            let n = msg["terminal"] as? Int ?? 0
            guard sessions.indices.contains(n), let w = window else { reply(["ok": false]); return }
            let ok = w.makeFirstResponder(sessions[n].view)
            CommitProbe.afterCommit { [weak self] commit, _ in
                MainActor.assumeIsolated {
                    reply(["ok": ok && self?.window?.firstResponder === self?.sessions[n].view, "commitMach": commit])
                }
            }

        case "resize":
            resize(msg, receivedMach: receivedMach)
            reply(["ok": true])

        case "minimize":
            window?.miniaturize(nil)
            reply(["ok": true])
        case "restore":
            window?.deminiaturize(nil)
            NSApp.activate()
            window?.makeKeyAndOrderFront(nil)
            reply(["ok": true])

        case "ready":
            // Readiness handshake: answered after the next commit, so the
            // reported state is what the window has committed.
            CommitProbe.afterCommit { [weak self] _, _ in
                MainActor.assumeIsolated { reply(self?.readiness(msg) ?? ["ok": false]) }
            }

        case "ping":
            // Amendment 1 item 6: answered from the main thread.
            reply(["ok": true, "mainThread": Thread.isMainThread, "appMach": MachTime.now()])

        case "windowState":
            reply(windowState())

        case "metrics":
            var m = windowState()
            m["terminals"] = sessions.map { $0.metrics() }
            m["pasteboardChangeCount"] = NSPasteboard.general.changeCount
            m["mach"] = MachTime.now()
            reply(m)

        case "dumpBuffer":
            let n = msg["terminal"] as? Int ?? 0
            reply(sessions.indices.contains(n) ? sessions[n].dumpBuffer() : ["ok": false])

        case "selectAllCopy":
            let n = msg["terminal"] as? Int ?? 0
            guard sessions.indices.contains(n) else { reply(["ok": false]); return }
            sessions[n].view.selectAll(nil)
            sessions[n].view.copy(self)
            reply(["ok": true, "pasteboard": NSPasteboard.general.string(forType: .string) ?? NSNull(),
                   "pasteboardChangeCount": NSPasteboard.general.changeCount])

        default:
            reply(["ok": false, "error": "unknown command \(cmd)"])
        }
    }

    private func readiness(_ msg: [String: Any]) -> [String: Any] {
        var r: [String: Any] = [
            "ok": true, "appActive": NSApp.isActive, "windowKey": window?.isKeyWindow ?? false,
            "miniaturized": window?.isMiniaturized ?? false,
        ]
        let primaryHeight = NSScreen.screens.first?.frame.height ?? 0
        if let w = window {
            r["windowFrameCG"] = Readiness.encode(Readiness.cgRect(fromAppKit: w.frame, primaryScreenHeight: primaryHeight))
        }
        switch msg["target"] as? String {
        case "terminal":
            let n = msg["terminal"] as? Int ?? -1
            guard sessions.indices.contains(n) else { r["ok"] = false; return r }
            let v = sessions[n].view
            r["inWindow"] = v.window != nil && v.window === window
            r["firstResponder"] = window?.firstResponder === v
        case "diff":
            let c = msg["candidate"] as? String ?? ""
            r["candidateShown"] = pane == .diff && diffCandidate.rawValue == c
            r["probeActive"] = DiffScrollProbe.activeCandidate == c
            if let v = diffAnchors[c]?.view, let w = v.window, w === window {
                r["mounted"] = true
                let screen = w.convertToScreen(v.convert(v.bounds, to: nil))
                r["frameCG"] = Readiness.encode(Readiness.cgRect(fromAppKit: screen, primaryScreenHeight: primaryHeight))
            } else {
                r["mounted"] = false
            }
        default:
            r["ok"] = false
        }
        return r
    }

    private func windowState() -> [String: Any] {
        [
            "appActive": NSApp.isActive,
            "windowKey": window?.isKeyWindow ?? false,
            "miniaturized": window?.isMiniaturized ?? false,
            "occlusionVisible": window?.occlusionState.contains(.visible) ?? false,
        ]
    }

    /// Applies a resize request on the main thread and acknowledges it with
    /// the bounds applied and the PTY window size read back (TIOCGWINSZ).
    private func resize(_ msg: [String: Any], receivedMach: UInt64) {
        let id = msg["resizeId"] as? Int ?? -1
        let w = msg["width"] as? Double ?? Double(terminalSize.width)
        let h = msg["height"] as? Double ?? Double(terminalSize.height)
        terminalSize = CGSize(width: w, height: h)
        window?.contentView?.layoutSubtreeIfNeeded()
        let terms: [[String: Any]] = sessions.map { s in
            let t = s.view.terminalDimensions
            let ws = s.pty?.windowSize()
            return ["cols": t.cols, "rows": t.rows, "winsizeCols": ws?.cols ?? -1, "winsizeRows": ws?.rows ?? -1,
                    "boundsWidth": Double(s.view.bounds.width), "boundsHeight": Double(s.view.bounds.height),
                    "inWindow": s.view.window != nil]
        }
        let applied = sessions.first.map { $0.view.bounds.size } ?? .zero
        ControlClient.shared?.send([
            "type": "resizeAck", "resizeId": id, "requestReceivedMach": receivedMach, "ackMach": MachTime.now(),
            "mainThread": Thread.isMainThread, "appliedWidth": Double(applied.width), "appliedHeight": Double(applied.height),
            "terminals": terms,
        ])
    }
}
