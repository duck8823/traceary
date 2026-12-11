import Foundation

/// Every way a read can fail. Each case renders as its own error state; none
/// of them produces records.
public enum QueryError: Error, Equatable, Sendable {
    /// No executable `traceary` at the configured path or the default paths.
    case cliNotFound(searched: [String])
    /// The resolved path exists but is not an executable regular file.
    case cliNotExecutable(path: String)
    /// The resolved store file does not exist. The CLI was not called,
    /// because its read commands create a store when none exists.
    case storeMissing(path: String)
    /// The resolved store path exists but is not a regular file.
    case storeNotAFile(path: String)
    /// The store file exists but is empty (0 bytes). The CLI was not called,
    /// because it initializes and migrates an empty file as a new store.
    case storeEmpty(path: String)
    /// The store file does not start with the SQLite header. The CLI was not
    /// called, so nothing could rewrite the file.
    case storeNotSQLite(path: String)
    /// The configured store path is not usable (relative, empty, ...).
    case invalidStorePath(String)
    /// The store was written by a newer Traceary than the installed CLI.
    case schemaNewer(detail: String)
    /// The store was initialized by an incompatible migration catalog.
    case incompatibleStore(detail: String)
    /// The store needs an offline / approved migration that only the
    /// operator may run (`traceary doctor --fix`); the Desktop never runs it.
    case migrationRequired(detail: String)
    /// Upgrade or compaction holds the store lease.
    case maintenance(detail: String)
    /// The CLI did not finish within the time bound and was terminated.
    case timedOut(seconds: Double)
    /// The CLI wrote more than the byte bound and was terminated.
    case outputTooLarge(limitBytes: Int)
    /// The requested record does not exist.
    case recordNotFound(id: String)
    /// The read was cancelled (view change, refresh, quit).
    case cancelled
    /// The process could not be started.
    case launchFailed(detail: String)
    /// The CLI exited non-zero for a reason not classified above.
    case commandFailed(exitCode: Int32, detail: String)
    /// The CLI output did not match the JSON contract.
    case malformedOutput(detail: String)
    /// The request was refused before launch (allowlist / argument bounds).
    case invalidRequest(detail: String)
}

/// Classifies a non-zero CLI exit from its stderr. The adapter runs the CLI
/// with `TRACEARY_LANG=en`, so the matched phrases are the English messages.
public enum CLIErrorClassifier {
    static let detailLimit = 600

    public static func classify(exitCode: Int32, stderr: Data, requestedID: String?) -> QueryError {
        let text = String(decoding: stderr, as: UTF8.self)
        let detail = summarize(text)
        let lower = text.lowercased()
        if lower.contains("store requires reader version") {
            return .schemaNewer(detail: detail)
        }
        if lower.contains("incompatible catalog") || lower.contains("not a recognized pre-36") {
            return .incompatibleStore(detail: detail)
        }
        if lower.contains("unapplied data-dependent migrations")
            || lower.contains("--approve-drop")
            || lower.contains("--approve-unavailable-retention")
        {
            return .migrationRequired(detail: detail)
        }
        if lower.contains("store maintenance in progress")
            || lower.contains("store upgrade in progress")
            || lower.contains("wait for shared store lease")
            || lower.contains("wait for exclusive store lease")
        {
            return .maintenance(detail: detail)
        }
        if let requestedID, lower.contains("not found") {
            return .recordNotFound(id: requestedID)
        }
        return .commandFailed(exitCode: exitCode, detail: detail)
    }

    /// The last non-empty stderr line, bounded, with the CLI's generic
    /// prefixes removed.
    static func summarize(_ text: String) -> String {
        let line = text
            .split(whereSeparator: \.isNewline)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .last { !$0.isEmpty } ?? ""
        var result = line
        for prefix in ["Error: ", "failed to execute CLI command: "] where result.hasPrefix(prefix) {
            result.removeFirst(prefix.count)
        }
        if result.count > detailLimit {
            result = String(result.prefix(detailLimit)) + "…"
        }
        return result
    }
}
