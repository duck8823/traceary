import AppKit
import QuartzCore
import SpikeCore
import SwiftTerm

/// Commit probe: runs `body` with `mach_absolute_time` in the completion block
/// of a nested `CATransaction`. A nested transaction's completion runs once the
/// enclosing (implicit) transaction has committed, so the time is the commit
/// of the view change that preceded the call — a commit, not a displayed frame.
/// Using a nested transaction avoids replacing anyone else's completion block.
enum CommitProbe {
    static func afterCommit(_ body: @escaping (_ commitMach: UInt64, _ mediaTime: CFTimeInterval) -> Void) {
        CATransaction.begin()
        CATransaction.setCompletionBlock {
            body(MachTime.now(), CACurrentMediaTime())
        }
        CATransaction.commit()
    }
}

/// Startup instrumentation: root `onAppear`, then the first commit after it.
enum StartupProbe {
    private(set) static var rootAppearMach: UInt64?
    private(set) static var firstCommitMach: UInt64?
    private(set) static var firstCommitMediaTime: CFTimeInterval?

    static func rootAppeared() {
        guard rootAppearMach == nil else { return }
        rootAppearMach = MachTime.now()
        CommitProbe.afterCommit { mach, media in
            firstCommitMach = mach
            firstCommitMediaTime = media
            ControlClient.shared?.send(startupEvent)
        }
    }

    static var startupEvent: [String: Any] {
        var e: [String: Any] = ["type": "startup"]
        if let v = rootAppearMach { e["rootOnAppearMach"] = v }
        if let v = firstCommitMach { e["firstCommitMach"] = v }
        if let v = firstCommitMediaTime { e["firstCommitMediaTime"] = v }
        return e
    }
}

/// Correlates input with the harness by sample id (Amendment 1 item 2). The
/// harness tags each posted `CGEvent` with an id in `eventSourceUserData` and
/// takes the sample start itself, immediately before posting; the app reports
/// only its completion (commit) time for that id. `NSEvent.timestamp` is
/// passed along for diagnosis only. Untagged (human) events carry id 0.
enum InputTap {
    struct KeyStamp { let sampleId: Int64; let eventTimestampSeconds: Double; let receivedMach: UInt64 }
    private(set) static var pendingKey: KeyStamp?
    private static var monitors: [Any] = []

    static func sampleId(of event: NSEvent) -> Int64 {
        event.cgEvent?.getIntegerValueField(.eventSourceUserData) ?? 0
    }

    static func install() {
        let key = NSEvent.addLocalMonitorForEvents(matching: [.keyDown]) { event in
            pendingKey = KeyStamp(sampleId: sampleId(of: event), eventTimestampSeconds: event.timestamp, receivedMach: MachTime.now())
            return event
        }
        let scroll = NSEvent.addLocalMonitorForEvents(matching: [.scrollWheel]) { event in
            DiffScrollProbe.scrollEventReceived(sampleId: sampleId(of: event), eventTimestampSeconds: event.timestamp)
            nonisolated(unsafe) let e = event // local monitors run on the main thread
            let consumed = MainActor.assumeIsolated { routeWindowless(e) }
            return consumed ? nil : event
        }
        monitors = [key as Any, scroll as Any]
    }

    /// A scroll posted to the app's pid while the pointer is not over its
    /// window arrives with no window (`windowNumber` 0) and AppKit delivers it
    /// to no view. Such an event is handed to the view under its location
    /// (screen coordinates, in `locationInWindow` when there is no window) and
    /// consumed (returns true); events that already have a window pass
    /// through unchanged.
    @MainActor
    static func routeWindowless(_ event: NSEvent) -> Bool {
        guard event.window == nil, let w = SpikeModel.shared.window, let content = w.contentView else { return false }
        let inWindow = w.convertPoint(fromScreen: event.locationInWindow)
        guard let target = content.hitTest(content.convert(inWindow, from: nil)) else { return false }
        target.scrollWheel(with: event)
        return true
    }

    /// The key stamp for a send happening now; consumed once.
    static func takeKey() -> KeyStamp? {
        guard let k = pendingKey else { return nil }
        pendingKey = nil
        // A send more than 1 s after its key is not that key's send.
        return MachTime.milliseconds(from: k.receivedMach, to: MachTime.now()) < 1000 ? k : nil
    }
}

/// Diff scroll samples: from the harness's post time (harness side) to the
/// commit that shows the new rows (first visible row changed).
enum DiffScrollProbe {
    private static var pending: [(sampleId: Int64, eventTimestampSeconds: Double)] = []
    static var activeCandidate: String?

    static func scrollEventReceived(sampleId: Int64, eventTimestampSeconds: Double) {
        guard activeCandidate != nil else { return }
        pending.append((sampleId, eventTimestampSeconds))
    }

    static func firstVisibleRowChanged(_ row: Int, candidate: String) {
        guard candidate == activeCandidate, !pending.isEmpty else { return }
        let resolved = pending
        pending.removeAll()
        let changeMach = MachTime.now()
        CommitProbe.afterCommit { commit, _ in
            for p in resolved {
                ControlClient.shared?.send([
                    "type": "scrollSample", "candidate": candidate, "harnessSampleId": p.sampleId,
                    "eventTimestampSeconds": p.eventTimestampSeconds,
                    "firstVisibleRow": row, "rowChangeMach": changeMach, "commitMach": commit,
                ])
            }
        }
    }
}

/// Terminal frame hook. SwiftTerm's Core Graphics renderer calls
/// `TerminalView.onFramePresented` on the main thread at the end of `draw`.
/// The hook is static, so each session compares its own render counter with
/// the value recorded after its echo was fed to decide whether it drew.
enum FrameHook {
    static func install() {
        TerminalView.onFramePresented = {
            if Thread.isMainThread {
                MainActor.assumeIsolated { SpikeModel.shared.framePresented() }
            } else {
                DispatchQueue.main.async { SpikeModel.shared.framePresented() }
            }
        }
    }
}
