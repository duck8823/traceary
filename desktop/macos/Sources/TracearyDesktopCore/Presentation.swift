import Foundation

/// How an error state is shown. Every ``QueryError`` class has its own
/// title and symbol so different failures never look alike.
public struct ErrorPresentation: Equatable, Sendable {
    public let title: String
    public let systemImage: String
    public let message: String

    public init(title: String, systemImage: String, message: String) {
        self.title = title
        self.systemImage = systemImage
        self.message = message
    }
}

extension QueryError {
    public var presentation: ErrorPresentation {
        switch self {
        case let .cliNotFound(searched):
            ErrorPresentation(
                title: "Traceary CLI not found",
                systemImage: "questionmark.app.dashed",
                message: "No executable traceary at \(searched.joined(separator: ", ")). Install it or set its path in Settings."
            )
        case let .cliNotExecutable(path):
            ErrorPresentation(
                title: "Traceary CLI is not executable",
                systemImage: "xmark.app",
                message: "\(path) is not an executable file. Check the path in Settings."
            )
        case let .storeMissing(path):
            ErrorPresentation(
                title: "No Traceary store",
                systemImage: "externaldrive.badge.questionmark",
                message: "No store exists at \(path). The Desktop never creates a store; record work with the CLI or a host hook first, or set the store path in Settings."
            )
        case let .storeNotAFile(path):
            ErrorPresentation(
                title: "Store path is not a file",
                systemImage: "folder.badge.questionmark",
                message: "\(path) exists but is not a regular file."
            )
        case let .storeEmpty(path):
            ErrorPresentation(
                title: "Store file is empty",
                systemImage: "externaldrive.badge.minus",
                message: "\(path) is 0 bytes. The Desktop does not read it, because the CLI would initialize it as a new store. Record work with the CLI or a host hook first, or set the store path in Settings."
            )
        case let .storeNotSQLite(path):
            ErrorPresentation(
                title: "Store file is not a SQLite database",
                systemImage: "externaldrive.badge.exclamationmark",
                message: "\(path) does not start with the SQLite header. Nothing was read. Check the store path in Settings."
            )
        case let .invalidStorePath(detail):
            ErrorPresentation(title: "Invalid store path", systemImage: "exclamationmark.triangle", message: detail)
        case let .schemaNewer(detail):
            ErrorPresentation(
                title: "Store is newer than the CLI",
                systemImage: "arrow.up.circle",
                message: "Upgrade traceary to read this store. Nothing was read. (\(detail))"
            )
        case let .incompatibleStore(detail):
            ErrorPresentation(
                title: "Incompatible store",
                systemImage: "exclamationmark.octagon",
                message: "The store was initialized by an incompatible Traceary build. Nothing was read. (\(detail))"
            )
        case let .migrationRequired(detail):
            ErrorPresentation(
                title: "Store needs an operator migration",
                systemImage: "wrench.and.screwdriver",
                message: "Run `traceary doctor` in Terminal and follow its guidance. The Desktop never migrates a store. (\(detail))"
            )
        case let .maintenance(detail):
            ErrorPresentation(
                title: "Store maintenance in progress",
                systemImage: "hourglass",
                message: "An upgrade or compaction holds the store. Refresh shortly. (\(detail))"
            )
        case let .timedOut(seconds):
            ErrorPresentation(
                title: "Read timed out",
                systemImage: "clock.badge.exclamationmark",
                message: "traceary did not answer within \(seconds.formatted()) s and was stopped. No records are shown."
            )
        case let .outputTooLarge(limit):
            ErrorPresentation(
                title: "Response too large",
                systemImage: "arrow.up.bin",
                message: "traceary wrote more than \(ByteCountFormatter.string(fromByteCount: Int64(limit), countStyle: .binary)) and was stopped. Partial output is never shown."
            )
        case let .recordNotFound(id):
            ErrorPresentation(
                title: "Record not found",
                systemImage: "doc.questionmark",
                message: "\(id) is not in the store."
            )
        case .cancelled:
            ErrorPresentation(title: "Read cancelled", systemImage: "xmark.circle", message: "Refresh to read again.")
        case let .launchFailed(detail):
            ErrorPresentation(title: "Could not start traceary", systemImage: "bolt.horizontal.circle", message: detail)
        case let .commandFailed(exitCode, detail):
            ErrorPresentation(
                title: "traceary reported an error",
                systemImage: "exclamationmark.triangle",
                message: "Exit status \(exitCode). \(detail)"
            )
        case let .malformedOutput(detail):
            ErrorPresentation(
                title: "Unexpected CLI output",
                systemImage: "curlybraces",
                message: "The output did not match the JSON contract (\(detail)). The CLI and Desktop versions may differ."
            )
        case let .invalidRequest(detail):
            ErrorPresentation(title: "Request refused", systemImage: "hand.raised", message: detail)
        }
    }
}

/// Labels for the distinct value states, shared by rows, detail and the
/// accessibility text.
public enum ValueStateLabel {
    public static let missing = "Missing"
    public static let empty = "Empty"
    public static let unknown = "Unknown"
    public static let redacted = "Redacted"
    public static let truncated = "Truncated"
    public static let truncationUnknown = "Truncation unknown"
    public static let invalid = "Invalid"
    public static let notRetained = "Not retained"

    /// "Not retained (metadata only, 1234 bytes, truncated)": the output was
    /// not stored, so it is neither empty nor missing.
    public static func describe(_ metadata: OutputMetadata) -> String {
        var parts: [String] = []
        switch metadata.capture {
        case .value(OutputMetadata.metadataOnlyCapture): parts.append("metadata only")
        case let .value(other): parts.append("capture: \(other)")
        case .missing, .empty, .redacted: parts.append("capture not reported")
        }
        if let bytes = metadata.bytes.value {
            parts.append(bytes == 1 ? "1 byte" : "\(bytes) bytes")
        } else {
            parts.append("size not reported")
        }
        switch metadata.truncated {
        case .reported(true): parts.append("truncated")
        case .reported(false): break
        case .missing: parts.append(truncationUnknown.lowercased())
        }
        return "\(notRetained) (\(parts.joined(separator: ", ")))"
    }

    public static func describe(_ truncation: Truncation) -> String? {
        switch truncation {
        case .complete: nil
        case .truncated(nil): truncated
        case let .truncated(bytes?):
            "\(truncated) (original \(ByteCountFormatter.string(fromByteCount: Int64(bytes), countStyle: .file)))"
        case .unknown: truncationUnknown
        }
    }
}

/// Wording for list states that depend on completeness, kept here so the
/// distinction between "none" and "none in the first N" is tested.
public struct ListStatePresentation: Equatable, Sendable {
    public let title: String
    public let systemImage: String
    public let message: String

    /// The empty state. A limit-reached read that matched nothing is not
    /// shown as "No Results": only the first N records were checked.
    public static func empty(section: SidebarSection, source: ListSource, completeness: Completeness) -> ListStatePresentation {
        switch (source, completeness) {
        case (.recent, .complete):
            ListStatePresentation(
                title: "No \(section.title.lowercased())",
                systemImage: "tray",
                message: "The store was read successfully and holds no matching records."
            )
        case let (.search(query), .complete):
            ListStatePresentation(
                title: "No Results for “\(query)”",
                systemImage: "magnifyingglass",
                message: "Check the spelling or try a new search."
            )
        case let (.recent, .limitReached(limit)):
            ListStatePresentation(
                title: "No records in the first \(limit)",
                systemImage: "ellipsis.circle",
                message: "The first \(limit) records held nothing to show. Later records were not checked."
            )
        case let (.search(query), .limitReached(limit)):
            ListStatePresentation(
                title: "No match in the first \(limit)",
                systemImage: "ellipsis.circle",
                message: "Nothing in the first \(limit) \(section.itemNoun) matches “\(query)”. Later items were not checked and may match."
            )
        }
    }

    /// Short form for the window subtitle and the inspector.
    public static func emptySummary(_ completeness: Completeness) -> String {
        switch completeness {
        case .complete: "No records"
        case let .limitReached(limit): "No match in the first \(limit) · later items not checked"
        }
    }

    /// Footer under loaded rows; `nil` when the read was complete.
    public static func footer(section: SidebarSection, source: ListSource, completeness: Completeness) -> String? {
        guard case let .limitReached(limit) = completeness else { return nil }
        if section == .memory, case .search = source {
            return "Matches from the first \(limit) \(section.itemNoun) only. Later items were not checked."
        }
        return "Showing the first \(limit). More records may exist; narrow with search."
    }
}

extension SidebarSection {
    var itemNoun: String {
        switch self {
        case .history: "records"
        case .audit: "command audits"
        case .memory: "memory candidates"
        case .quota: "quota rows"
        }
    }
}
