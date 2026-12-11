import Foundation

/// A free-text field read from CLI JSON.
///
/// Each case is a distinct state. Missing data never collapses into an empty
/// string, and a redacted value is never shown as if it were the original.
public enum TextValue: Equatable, Sendable {
    /// The key was absent or JSON `null`: the CLI did not report a value.
    case missing
    /// The key was present with an empty string: the store holds no text.
    case empty
    /// The whole value is a redaction marker such as `[REDACTED]`.
    case redacted
    /// Non-empty text. It may still contain inline redaction markers
    /// (see ``containsRedaction``).
    case value(String)

    /// Maps a raw JSON string (or its absence) to a state.
    public static func from(_ raw: String?) -> TextValue {
        guard let raw else { return .missing }
        if raw.isEmpty { return .empty }
        if RedactionMarker.isWholeValueMarker(raw) { return .redacted }
        return .value(raw)
    }

    /// The text when one is present; `nil` for every other state.
    public var text: String? {
        if case let .value(text) = self { return text }
        return nil
    }

    /// True when the value is, or contains, a redaction marker.
    public var containsRedaction: Bool {
        switch self {
        case .redacted: true
        case let .value(text): RedactionMarker.contains(text)
        case .missing, .empty: false
        }
    }
}

/// An enum-like CLI field where the literal `unknown` is a sentinel that the
/// CLI emits when it could not determine the value.
public enum SentinelValue: Equatable, Sendable {
    case missing
    case empty
    /// The CLI reported `unknown`.
    case unknown
    case value(String)

    public static func from(_ raw: String?) -> SentinelValue {
        guard let raw else { return .missing }
        if raw.isEmpty { return .empty }
        if raw == "unknown" { return .unknown }
        return .value(raw)
    }

    public var text: String? {
        if case let .value(text) = self { return text }
        return nil
    }
}

/// Whether a value was cut before it reached the CLI output.
public enum Truncation: Equatable, Sendable {
    /// The CLI reported the value as complete.
    case complete
    /// The CLI reported a cut. `originalBytes` is the original size when the
    /// CLI reported it.
    case truncated(originalBytes: Int?)
    /// The CLI did not report whether the value was cut.
    case unknown
}

/// A number or other scalar that the CLI may omit.
public enum Reported<Value: Equatable & Sendable>: Equatable, Sendable {
    case missing
    case reported(Value)

    public static func from(_ raw: Value?) -> Reported<Value> {
        raw.map(Reported.reported) ?? .missing
    }

    public var value: Value? {
        if case let .reported(value) = self { return value }
        return nil
    }
}

/// A timestamp field; an unparseable value stays visible as `invalid`.
public enum Timestamp: Equatable, Sendable {
    case missing
    case invalid(String)
    case date(Date)

    public static func from(_ raw: String?) -> Timestamp {
        guard let raw, !raw.isEmpty else { return .missing }
        if let date = TimestampParser.parse(raw) { return .date(date) }
        return .invalid(raw)
    }

    public var date: Date? {
        if case let .date(date) = self { return date }
        return nil
    }
}

/// A list of references (evidence / artifacts) the CLI may omit.
public enum ReferenceList: Equatable, Sendable {
    case missing
    case empty
    case references([String])

    public static func from(_ raw: [String]?) -> ReferenceList {
        guard let raw else { return .missing }
        return raw.isEmpty ? .empty : .references(raw)
    }
}

/// Redaction markers written by the Traceary redactor (`[REDACTED]`,
/// `[REDACTED PRIVATE KEY]`, ...).
public enum RedactionMarker {
    public static func contains(_ text: String) -> Bool {
        text.contains("[REDACTED")
    }

    public static func isWholeValueMarker(_ text: String) -> Bool {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("[REDACTED"), trimmed.hasSuffix("]") else { return false }
        // Exactly one marker and nothing else.
        return trimmed.dropFirst().firstIndex(of: "[") == nil
            && trimmed.filter { $0 == "]" }.count == 1
    }
}

/// RFC 3339 parsing with and without fractional seconds.
enum TimestampParser {
    static func parse(_ raw: String) -> Date? {
        let fractional = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        if let date = try? fractional.parse(raw) { return date }
        if let date = try? Date.ISO8601FormatStyle().parse(raw) { return date }
        return nil
    }
}
