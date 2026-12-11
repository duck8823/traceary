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

/// Captures the harness-set timestamp of the key event that causes a send to
/// the PTY. `CGEventPostToPid` events carry the harness's `mach_absolute_time`
/// in their `CGEvent` timestamp; the raw value is passed through unchanged so
/// both sides compare the same clock.
enum InputTap {
    struct KeyStamp { let eventTimestamp: UInt64; let receivedMach: UInt64 }
    private(set) static var pendingKey: KeyStamp?
    private static var monitors: [Any] = []

    static func install() {
        let key = NSEvent.addLocalMonitorForEvents(matching: [.keyDown]) { event in
            pendingKey = KeyStamp(eventTimestamp: event.cgEvent?.timestamp ?? 0, receivedMach: MachTime.now())
            return event
        }
        let scroll = NSEvent.addLocalMonitorForEvents(matching: [.scrollWheel]) { event in
            DiffScrollProbe.scrollEventReceived(timestamp: event.cgEvent?.timestamp ?? 0)
            return event
        }
        monitors = [key as Any, scroll as Any]
    }

    /// The key stamp for a send happening now; consumed once.
    static func takeKey() -> KeyStamp? {
        guard let k = pendingKey else { return nil }
        pendingKey = nil
        // A send more than 1 s after its key is not that key's send.
        return MachTime.milliseconds(from: k.receivedMach, to: MachTime.now()) < 1000 ? k : nil
    }
}

/// Diff scroll samples: from the scroll event's timestamp to the commit that
/// shows the new rows (first visible row changed).
enum DiffScrollProbe {
    private static var pending: [UInt64] = []
    static var activeCandidate: String?

    static func scrollEventReceived(timestamp: UInt64) {
        guard activeCandidate != nil else { return }
        pending.append(timestamp)
    }

    static func firstVisibleRowChanged(_ row: Int, candidate: String) {
        guard candidate == activeCandidate, !pending.isEmpty else { return }
        let resolved = pending
        pending.removeAll()
        let changeMach = MachTime.now()
        CommitProbe.afterCommit { commit, _ in
            for ts in resolved {
                ControlClient.shared?.send([
                    "type": "scrollSample", "candidate": candidate, "eventTimestamp": ts,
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
