import AppKit
import Carbon.HIToolbox
import CoreGraphics
import SpikeCore

/// Input injection with `CGEventPostToPid`. The event timestamp is set to the
/// harness's `mach_absolute_time` immediately before posting; that value is
/// the sample start time. Requires the PostEvent / Accessibility privacy grant
/// for the process that runs the harness; the harness only checks it with
/// `CGPreflightPostEventAccess` and never requests or changes it.
enum Injector {
    static var hasPostEventAccess: Bool { CGPreflightPostEventAccess() }

    static let letterKeys: [(CGKeyCode, String)] = [
        (CGKeyCode(kVK_ANSI_A), "a"), (CGKeyCode(kVK_ANSI_S), "s"), (CGKeyCode(kVK_ANSI_D), "d"),
        (CGKeyCode(kVK_ANSI_F), "f"), (CGKeyCode(kVK_ANSI_J), "j"), (CGKeyCode(kVK_ANSI_K), "k"),
        (CGKeyCode(kVK_ANSI_L), "l"),
    ]

    /// Posts key down/up; returns the timestamp set on the key-down event.
    @discardableResult
    static func key(_ code: CGKeyCode, text: String?, flags: CGEventFlags = [], pid: pid_t) -> UInt64 {
        let down = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: true)!
        let up = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: false)!
        down.flags = flags
        up.flags = flags
        if let text {
            let units = Array(text.utf16)
            down.keyboardSetUnicodeString(stringLength: units.count, unicodeString: units)
            up.keyboardSetUnicodeString(stringLength: units.count, unicodeString: units)
        }
        let ts = MachTime.now()
        down.timestamp = ts
        down.postToPid(pid)
        up.timestamp = MachTime.now()
        up.postToPid(pid)
        return ts
    }

    static func paste(pid: pid_t) -> UInt64 {
        key(CGKeyCode(kVK_ANSI_V), text: "v", flags: .maskCommand, pid: pid)
    }

    /// Line-unit scroll wheel event; negative lines scroll down.
    static func scroll(lines: Int32, pid: pid_t) -> UInt64 {
        let e = CGEvent(scrollWheelEvent2Source: nil, units: .line, wheelCount: 1, wheel1: lines, wheel2: 0, wheel3: 0)!
        let ts = MachTime.now()
        e.timestamp = ts
        e.postToPid(pid)
        return ts
    }
}
