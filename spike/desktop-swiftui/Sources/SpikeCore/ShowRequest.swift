import Foundation

/// Pane names on the control channel, shared by the harness and the app so
/// the two cannot drift apart. (The second agreed run, 333a7600, sent "diff"
/// while the app matched its display label "Diff"; the switch was silently
/// ignored and still acknowledged.)
public enum ControlPane: String, CaseIterable, Sendable {
    case terminals
    case diff
}

/// Parsing of the `show` command. Matching is case-insensitive; anything
/// unrecognised is rejected so the app answers `ok: false` instead of
/// acknowledging a switch it did not make.
public enum ShowRequest {
    public static let candidates = ["B1", "B2"]

    public struct Parsed: Equatable, Sendable {
        public var pane: ControlPane?
        public var candidate: String?
    }

    public enum Rejection: Error, Equatable, CustomStringConvertible {
        case unknownPane(String)
        case unknownCandidate(String)
        case empty

        public var description: String {
            switch self {
            case .unknownPane(let p): return "unknown pane \"\(p)\" (expected one of \(ControlPane.allCases.map(\.rawValue)))"
            case .unknownCandidate(let c): return "unknown diff candidate \"\(c)\" (expected one of \(ShowRequest.candidates))"
            case .empty: return "show needs a pane or a candidate"
            }
        }
    }

    public static func parse(pane: String?, candidate: String?) -> Result<Parsed, Rejection> {
        var parsed = Parsed()
        if let pane {
            let key = pane.trimmingCharacters(in: .whitespaces).lowercased()
            guard let p = ControlPane(rawValue: key) else { return .failure(.unknownPane(pane)) }
            parsed.pane = p
        }
        if let candidate {
            let key = candidate.trimmingCharacters(in: .whitespaces).uppercased()
            guard candidates.contains(key) else { return .failure(.unknownCandidate(candidate)) }
            parsed.candidate = key
        }
        if parsed.pane == nil && parsed.candidate == nil { return .failure(.empty) }
        return .success(parsed)
    }

    /// Arguments of the `show` command as the harness sends them.
    public static func arguments(_ pane: ControlPane, candidate: String? = nil) -> [String: Any] {
        var a: [String: Any] = ["pane": pane.rawValue]
        if let candidate { a["candidate"] = candidate }
        return a
    }
}
