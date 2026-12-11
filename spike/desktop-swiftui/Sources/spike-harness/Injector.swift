import AppKit
import ApplicationServices
import Carbon.HIToolbox
import CoreGraphics
import SpikeCore

/// Input injection with `CGEventPostToPid` (Amendment 1 item 2). Each posted
/// event carries a harness sample id in `eventSourceUserData`; the sample
/// start is the harness's `mach_absolute_time` taken immediately before the
/// post, whatever timestamp the delivered event carries. The app reports only
/// its completion time for that id. Posting requires the PostEvent /
/// Accessibility privacy grant for the process running the harness; the
/// harness only reads that state and never requests or changes it.
enum Injector {
    static var hasPostEventAccess: Bool { CGPreflightPostEventAccess() }
    /// `AXIsProcessTrusted()` does not prompt.
    static var accessibilityTrusted: Bool { AXIsProcessTrusted() }

    struct Posted { let sampleId: Int64; let startMach: UInt64 }

    nonisolated(unsafe) private static var lastId: Int64 = 0
    private static func nextId() -> Int64 { lastId += 1; return lastId }

    static let letterKeys: [(CGKeyCode, String)] = [
        (CGKeyCode(kVK_ANSI_A), "a"), (CGKeyCode(kVK_ANSI_S), "s"), (CGKeyCode(kVK_ANSI_D), "d"),
        (CGKeyCode(kVK_ANSI_F), "f"), (CGKeyCode(kVK_ANSI_J), "j"), (CGKeyCode(kVK_ANSI_K), "k"),
        (CGKeyCode(kVK_ANSI_L), "l"),
    ]

    /// Posts key down/up tagged with a new sample id.
    @discardableResult
    static func key(_ code: CGKeyCode, text: String?, flags: CGEventFlags = [], pid: pid_t) -> Posted {
        let id = nextId()
        let down = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: true)!
        let up = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: false)!
        for e in [down, up] {
            e.flags = flags
            e.setIntegerValueField(.eventSourceUserData, value: id)
            if let text {
                let units = Array(text.utf16)
                e.keyboardSetUnicodeString(stringLength: units.count, unicodeString: units)
            }
        }
        let start = MachTime.now()
        down.postToPid(pid)
        up.postToPid(pid)
        return Posted(sampleId: id, startMach: start)
    }

    static func paste(pid: pid_t) -> Posted {
        key(CGKeyCode(kVK_ANSI_V), text: "v", flags: .maskCommand, pid: pid)
    }

    /// Line-unit scroll wheel event; negative lines scroll down. `location` is
    /// the centre of the diff view in CG global coordinates, as reported by the
    /// readiness handshake.
    static func scroll(lines: Int32, pid: pid_t, at location: CGPoint) -> Posted {
        let id = nextId()
        let e = CGEvent(scrollWheelEvent2Source: nil, units: .line, wheelCount: 1, wheel1: lines, wheel2: 0, wheel3: 0)!
        e.location = location
        e.setIntegerValueField(.eventSourceUserData, value: id)
        let start = MachTime.now()
        e.postToPid(pid)
        return Posted(sampleId: id, startMach: start)
    }
}
