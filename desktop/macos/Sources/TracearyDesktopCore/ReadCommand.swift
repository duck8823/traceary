import Foundation

/// Which events a list read returns.
public enum EventFilter: Equatable, Sendable {
    case all
    /// `command_executed` events (shell command audits).
    case commandAudits
    case session(String)
}

/// The only CLI invocations the Desktop can make. There is no raw-argv
/// entry point: every launch goes through a case here and is re-checked by
/// ``ReadOnlyAllowlist`` immediately before spawn.
public enum ReadCommand: Equatable, Sendable {
    /// `traceary -v`: does not open the store.
    case version
    /// `traceary list --json --limit N [--kind command_executed | --session-id S]`
    case listEvents(EventFilter, limit: Int)
    /// `traceary show --json -- <event-id>`
    case showEvent(id: String)
    /// `traceary search --json --limit N [--kind command_executed] -- <query>`
    case search(query: String, auditsOnly: Bool, limit: Int)
    /// `traceary memory inbox list --json --limit N`
    case memoryCandidates(limit: Int)

    /// Whether the command opens the store, so the store must already exist.
    public var requiresStore: Bool {
        if case .version = self { return false }
        return true
    }

    /// The record ID this command targets, for not-found classification.
    var requestedID: String? {
        if case let .showEvent(id) = self { return id }
        return nil
    }

    /// Short, content-free label for logs.
    public var label: String {
        switch self {
        case .version: "version"
        case .listEvents(.all, _): "list"
        case .listEvents(.commandAudits, _): "list-audits"
        case .listEvents(.session, _): "list-session"
        case .showEvent: "show"
        case .search: "search"
        case .memoryCandidates: "memory-inbox-list"
        }
    }

    /// Builds argv (without the executable). Arguments are validated here and
    /// the result is checked again by ``ReadOnlyAllowlist/check(_:)``.
    public func arguments(dbPath: String) throws(QueryError) -> [String] {
        let db = ["--db-path", dbPath]
        switch self {
        case .version:
            return ["-v"]
        case let .listEvents(filter, limit):
            var argv = ["list", "--json", "--limit", try QueryLimits.validatedLimit(limit)]
            switch filter {
            case .all: break
            case .commandAudits: argv += ["--kind", "command_executed"]
            case let .session(id): argv += ["--session-id", try Self.validatedIdentifier(id)]
            }
            return argv + db
        case let .showEvent(id):
            return ["show", "--json"] + db + ["--", try Self.validatedIdentifier(id)]
        case let .search(query, auditsOnly, limit):
            var argv = ["search", "--json", "--limit", try QueryLimits.validatedLimit(limit)]
            if auditsOnly { argv += ["--kind", "command_executed"] }
            return argv + db + ["--", try Self.validatedQuery(query)]
        case let .memoryCandidates(limit):
            return ["memory", "inbox", "list", "--json", "--limit", try QueryLimits.validatedLimit(limit)] + db
        }
    }

    static let maxIdentifierLength = 200
    static let maxQueryLength = 512

    static func validatedIdentifier(_ id: String) throws(QueryError) -> String {
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "-_.:"))
        guard !id.isEmpty, id.count <= maxIdentifierLength, !id.hasPrefix("-"),
              id.unicodeScalars.allSatisfy({ $0.isASCII && allowed.contains($0) })
        else {
            throw .invalidRequest(detail: "identifier is not a Traceary record ID")
        }
        return id
    }

    static func validatedQuery(_ query: String) throws(QueryError) -> String {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { throw .invalidRequest(detail: "search query is empty") }
        guard trimmed.count <= maxQueryLength else {
            throw .invalidRequest(detail: "search query is longer than \(maxQueryLength) characters")
        }
        guard !trimmed.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) else {
            throw .invalidRequest(detail: "search query contains control characters")
        }
        return trimmed
    }
}

/// Defense in depth: the exact command shapes the Desktop may launch.
/// Anything else — writes, `--follow`, `--fix`, unknown flags, a missing or
/// unbounded `--limit` — is refused before a process starts.
public enum ReadOnlyAllowlist {
    private struct Rule {
        let path: [String]
        let valueFlags: Set<String>
        let switches: Set<String>
        let requiresLimit: Bool
        let positionalAfterSeparator: Bool
    }

    private static let rules: [Rule] = [
        Rule(path: ["list"], valueFlags: ["--limit", "--kind", "--session-id", "--db-path"],
             switches: ["--json"], requiresLimit: true, positionalAfterSeparator: false),
        Rule(path: ["show"], valueFlags: ["--db-path"],
             switches: ["--json"], requiresLimit: false, positionalAfterSeparator: true),
        Rule(path: ["search"], valueFlags: ["--limit", "--kind", "--db-path"],
             switches: ["--json"], requiresLimit: true, positionalAfterSeparator: true),
        Rule(path: ["memory", "inbox", "list"], valueFlags: ["--limit", "--db-path"],
             switches: ["--json"], requiresLimit: true, positionalAfterSeparator: false),
    ]

    private static let allowedKinds: Set<String> = ["command_executed"]

    public static func check(_ argv: [String]) throws(QueryError) {
        if argv == ["-v"] { return }
        guard let rule = rules.first(where: { argv.starts(with: $0.path) }) else {
            throw .invalidRequest(detail: "command is not on the read-only allowlist")
        }
        var rest = Array(argv.dropFirst(rule.path.count))
        var seen = Set<String>()
        var positionals: [String] = []
        while !rest.isEmpty {
            let token = rest.removeFirst()
            if token == "--" {
                guard rule.positionalAfterSeparator, rest.count == 1 else {
                    throw .invalidRequest(detail: "unexpected positional arguments")
                }
                positionals = rest
                rest = []
                break
            }
            guard !seen.contains(token) else { throw .invalidRequest(detail: "repeated flag \(token)") }
            seen.insert(token)
            if rule.switches.contains(token) { continue }
            guard rule.valueFlags.contains(token), let value = rest.first, !value.hasPrefix("-") || token == "--db-path" else {
                throw .invalidRequest(detail: "flag \(token) is not allowed for \(rule.path.joined(separator: " "))")
            }
            rest.removeFirst()
            switch token {
            case "--limit":
                guard let limit = Int(value), (1...QueryLimits.maxRecords).contains(limit) else {
                    throw .invalidRequest(detail: "--limit must be 1...\(QueryLimits.maxRecords)")
                }
            case "--kind":
                guard allowedKinds.contains(value) else { throw .invalidRequest(detail: "--kind \(value) is not allowed") }
            case "--db-path":
                guard value.hasPrefix("/") else { throw .invalidRequest(detail: "--db-path must be absolute") }
            default:
                break
            }
        }
        guard seen.contains("--json") else { throw .invalidRequest(detail: "--json is required") }
        guard seen.contains("--db-path") else { throw .invalidRequest(detail: "--db-path is required") }
        if rule.requiresLimit, !seen.contains("--limit") {
            throw .invalidRequest(detail: "--limit is required")
        }
        if rule.positionalAfterSeparator, positionals.count != 1 {
            throw .invalidRequest(detail: "exactly one positional argument after -- is required")
        }
    }
}

/// Bounds applied to every read.
public struct QueryLimits: Equatable, Sendable {
    /// Hard upper bound for `--limit`.
    public static let maxRecords = 500

    public var timeout: Duration
    public var maxStdoutBytes: Int
    public var maxStderrBytes: Int
    public var listLimit: Int
    public var searchLimit: Int
    public var sessionEventsLimit: Int

    public init(
        timeout: Duration = .seconds(5),
        maxStdoutBytes: Int = 8 * 1024 * 1024,
        maxStderrBytes: Int = 64 * 1024,
        listLimit: Int = 200,
        searchLimit: Int = 100,
        sessionEventsLimit: Int = 100
    ) {
        self.timeout = timeout
        self.maxStdoutBytes = maxStdoutBytes
        self.maxStderrBytes = maxStderrBytes
        self.listLimit = listLimit
        self.searchLimit = searchLimit
        self.sessionEventsLimit = sessionEventsLimit
    }

    public static let standard = QueryLimits()

    static func validatedLimit(_ limit: Int) throws(QueryError) -> String {
        guard (1...maxRecords).contains(limit) else {
            throw .invalidRequest(detail: "--limit must be 1...\(maxRecords)")
        }
        return String(limit)
    }
}
