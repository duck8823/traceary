import CoreGraphics
import Foundation

/// Readiness handshake before posting input (self-check probes and the T1, T3
/// and T5 sample streams, always outside measurement windows). The harness asks
/// the app over the control channel and posts only after an affirmative answer;
/// if readiness does not arrive within the bounded wait, the run is a harness
/// failure. The first agreed run (86f33a56) lost the probe right after launch
/// and every probe right after a pane or candidate switch.
public enum Readiness {
    public enum Target: Equatable, Sendable, CustomStringConvertible {
        case terminal(Int)
        case diff(String)

        public var description: String {
            switch self {
            case .terminal(let n): return "terminal \(n + 1)"
            case .diff(let c): return "diff \(c)"
            }
        }

        /// Arguments of the app's `ready` command.
        public var arguments: [String: Any] {
            switch self {
            case .terminal(let n): return ["target": "terminal", "terminal": n]
            case .diff(let c): return ["target": "diff", "candidate": c]
            }
        }
    }

    public struct Report: Codable, Sendable, Equatable {
        public var target: String
        public var ready: Bool
        public var missing: [String]
        /// Scroll event location: centre of the diff view, CG global coordinates.
        public var eventLocation: CGPoint?
    }

    public static let waitSeconds: Double = 3

    /// Decides readiness from the app's `ready` reply and the harness's own
    /// frontmost check.
    public static func evaluate(_ target: Target, reply: [String: Any], frontmostIsApp: Bool) -> Report {
        var missing: [String] = []
        if reply.bool("appActive") != true { missing.append("app not active") }
        if !frontmostIsApp { missing.append("app not frontmost") }
        if reply.bool("windowKey") != true { missing.append("window not key") }
        if reply.bool("miniaturized") == true { missing.append("window minimized") }
        var location: CGPoint?
        switch target {
        case .terminal:
            if reply.bool("inWindow") != true { missing.append("\(target) not in the window") }
            if reply.bool("firstResponder") != true { missing.append("\(target) not first responder") }
        case .diff:
            if reply.bool("candidateShown") != true { missing.append("\(target) not shown") }
            if reply.bool("probeActive") != true { missing.append("\(target) scroll probe not active") }
            if reply.bool("mounted") != true { missing.append("\(target) view not mounted in the window") }
            let frame = rect(reply["frameCG"])
            let window = rect(reply["windowFrameCG"])
            if let f = frame, !f.isEmpty {
                let centre = CGPoint(x: f.midX, y: f.midY)
                if let w = window, w.contains(centre) {
                    location = centre
                } else {
                    missing.append("\(target) centre outside the window")
                }
            } else {
                missing.append("\(target) frame unavailable or empty")
            }
        }
        return Report(target: target.description, ready: missing.isEmpty, missing: missing,
                      eventLocation: missing.isEmpty ? location : nil)
    }

    /// AppKit screen rect (origin bottom-left of the primary display) to CG
    /// global display coordinates (origin top-left of the primary display),
    /// which `CGEvent.location` uses.
    public static func cgRect(fromAppKit r: CGRect, primaryScreenHeight h: CGFloat) -> CGRect {
        CGRect(x: r.origin.x, y: h - r.origin.y - r.height, width: r.width, height: r.height)
    }

    public static func encode(_ r: CGRect) -> [Double] {
        [Double(r.origin.x), Double(r.origin.y), Double(r.width), Double(r.height)]
    }

    static func rect(_ any: Any?) -> CGRect? {
        guard let a = any as? [Any], a.count == 4 else { return nil }
        let v = a.compactMap { ($0 as? NSNumber)?.doubleValue ?? ($0 as? Double) }
        guard v.count == 4 else { return nil }
        return CGRect(x: v[0], y: v[1], width: v[2], height: v[3])
    }
}
