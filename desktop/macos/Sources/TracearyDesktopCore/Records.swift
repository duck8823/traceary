import Foundation

/// One event row from `traceary list --json` / `search --json`, or the
/// `event` object of `traceary show --json`.
public struct EventRecord: Identifiable, Equatable, Sendable {
    public let id: String
    public let kind: TextValue
    public let client: TextValue
    public let agent: TextValue
    public let sessionID: TextValue
    public let workspace: TextValue
    public let message: TextValue
    /// `source_hook` is omitted when no hook produced the event.
    public let sourceHook: TextValue
    public let createdAt: Timestamp
    /// List surfaces may shorten long payloads; `show` returns the full body.
    public let messageTruncation: Truncation
    /// Only present on search hits (`fallback`, `refinement`, ...).
    public let tier: TextValue

    public init(
        id: String,
        kind: TextValue = .missing,
        client: TextValue = .missing,
        agent: TextValue = .missing,
        sessionID: TextValue = .missing,
        workspace: TextValue = .missing,
        message: TextValue = .missing,
        sourceHook: TextValue = .missing,
        createdAt: Timestamp = .missing,
        messageTruncation: Truncation = .complete,
        tier: TextValue = .missing
    ) {
        self.id = id
        self.kind = kind
        self.client = client
        self.agent = agent
        self.sessionID = sessionID
        self.workspace = workspace
        self.message = message
        self.sourceHook = sourceHook
        self.createdAt = createdAt
        self.messageTruncation = messageTruncation
        self.tier = tier
    }

    public var isCommandAudit: Bool { kind.text == "command_executed" }
}

/// The result of `traceary show <id> --json`.
public struct EventDetail: Equatable, Sendable {
    public let event: EventRecord
    public let commandAudit: CommandAuditRecord?

    public init(event: EventRecord, commandAudit: CommandAuditRecord?) {
        self.event = event
        self.commandAudit = commandAudit
    }

    /// Distinguishes "no audit expected" from "audit expected but absent".
    public var auditState: AuditState {
        if let commandAudit { return .present(commandAudit) }
        return event.isCommandAudit ? .missing : .notApplicable
    }
}

public enum AuditState: Equatable, Sendable {
    /// The event is not a command execution.
    case notApplicable
    /// The event is a command execution but the CLI returned no audit row.
    case missing
    case present(CommandAuditRecord)
}

/// The `command_audit` object of `traceary show --json`.
public struct CommandAuditRecord: Equatable, Sendable {
    public let command: TextValue
    public let wrapper: TextValue
    public let commandName: SentinelValue
    public let input: TextValue
    public let output: TextValue
    public let inputTruncation: Truncation
    public let outputTruncation: Truncation
    public let exitCode: Reported<Int>
    public let failed: Reported<Bool>
    public let failureReason: SentinelValue
    public let sensitive: SensitiveClassification?
    /// Present when the CLI kept only facts about the output (read-only
    /// tools): `output` is then empty because nothing was retained, not
    /// because the command printed nothing.
    public let outputMetadata: OutputMetadata?

    public init(
        command: TextValue = .missing,
        wrapper: TextValue = .missing,
        commandName: SentinelValue = .missing,
        input: TextValue = .missing,
        output: TextValue = .missing,
        inputTruncation: Truncation = .unknown,
        outputTruncation: Truncation = .unknown,
        exitCode: Reported<Int> = .missing,
        failed: Reported<Bool> = .missing,
        failureReason: SentinelValue = .missing,
        sensitive: SensitiveClassification? = nil,
        outputMetadata: OutputMetadata? = nil
    ) {
        self.command = command
        self.wrapper = wrapper
        self.commandName = commandName
        self.input = input
        self.output = output
        self.inputTruncation = inputTruncation
        self.outputTruncation = outputTruncation
        self.exitCode = exitCode
        self.failed = failed
        self.failureReason = failureReason
        self.sensitive = sensitive
        self.outputMetadata = outputMetadata
    }
}

/// The `output_metadata` object of a command audit: what is known about an
/// output whose content was not stored.
public struct OutputMetadata: Equatable, Sendable {
    /// The capture mode. The CLI writes `metadata_only`.
    public let capture: TextValue
    public let bytes: Reported<Int>
    public let sha256: TextValue
    public let truncated: Reported<Bool>
    public let paths: [String]

    public init(
        capture: TextValue = .missing,
        bytes: Reported<Int> = .missing,
        sha256: TextValue = .missing,
        truncated: Reported<Bool> = .missing,
        paths: [String] = []
    ) {
        self.capture = capture
        self.bytes = bytes
        self.sha256 = sha256
        self.truncated = truncated
        self.paths = paths
    }

    public static let metadataOnlyCapture = "metadata_only"
}

/// Compute-on-read sensitive-path classification attached to an audit.
public struct SensitiveClassification: Equatable, Sendable {
    public let matched: Reported<Bool>
    public let coverage: SentinelValue
    public let redaction: SentinelValue
    public let summary: TextValue
    public let coverageGap: TextValue

    public init(
        matched: Reported<Bool> = .missing,
        coverage: SentinelValue = .missing,
        redaction: SentinelValue = .missing,
        summary: TextValue = .missing,
        coverageGap: TextValue = .missing
    ) {
        self.matched = matched
        self.coverage = coverage
        self.redaction = redaction
        self.summary = summary
        self.coverageGap = coverageGap
    }
}

/// One entry of `traceary memory inbox list --json`.
public struct MemoryCandidate: Identifiable, Equatable, Sendable {
    public let id: String
    public let type: TextValue
    public let scopeKind: TextValue
    public let scopeValue: TextValue
    public let fact: TextValue
    public let status: TextValue
    public let confidence: SentinelValue
    public let source: TextValue
    public let validFrom: Timestamp
    public let validTo: Timestamp
    public let createdAt: Timestamp
    public let updatedAt: Timestamp
    public let evidenceRefs: ReferenceList
    public let artifactRefs: ReferenceList

    public init(
        id: String,
        type: TextValue = .missing,
        scopeKind: TextValue = .missing,
        scopeValue: TextValue = .missing,
        fact: TextValue = .missing,
        status: TextValue = .missing,
        confidence: SentinelValue = .missing,
        source: TextValue = .missing,
        validFrom: Timestamp = .missing,
        validTo: Timestamp = .missing,
        createdAt: Timestamp = .missing,
        updatedAt: Timestamp = .missing,
        evidenceRefs: ReferenceList = .missing,
        artifactRefs: ReferenceList = .missing
    ) {
        self.id = id
        self.type = type
        self.scopeKind = scopeKind
        self.scopeValue = scopeValue
        self.fact = fact
        self.status = status
        self.confidence = confidence
        self.source = source
        self.validFrom = validFrom
        self.validTo = validTo
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.evidenceRefs = evidenceRefs
        self.artifactRefs = artifactRefs
    }
}

/// A session-tier hit of `traceary search --json` (refinement summaries).
public struct SessionHit: Identifiable, Equatable, Sendable {
    public let id: String
    public let summary: TextValue
    public let eventCount: Reported<Int>
    public let startedAt: Timestamp
    public let tier: TextValue

    public init(
        id: String,
        summary: TextValue = .missing,
        eventCount: Reported<Int> = .missing,
        startedAt: Timestamp = .missing,
        tier: TextValue = .missing
    ) {
        self.id = id
        self.summary = summary
        self.eventCount = eventCount
        self.startedAt = startedAt
        self.tier = tier
    }
}

/// `traceary search --json`: both tiers are always present in the contract.
public struct SearchResults: Equatable, Sendable {
    public let events: [EventRecord]
    public let sessions: [SessionHit]

    public init(events: [EventRecord], sessions: [SessionHit]) {
        self.events = events
        self.sessions = sessions
    }
}

/// Whether a bounded read may have stopped before the end of the data.
public enum Completeness: Equatable, Sendable {
    /// Fewer rows than the limit came back: this is everything that matched.
    case complete
    /// Exactly `limit` rows came back: more may exist.
    case limitReached(Int)

    public static func of(count: Int, limit: Int) -> Completeness {
        count >= limit ? .limitReached(limit) : .complete
    }
}

/// A bounded page of records.
public struct Page<Item: Equatable & Sendable>: Equatable, Sendable {
    public let items: [Item]
    public let completeness: Completeness

    public init(items: [Item], completeness: Completeness) {
        self.items = items
        self.completeness = completeness
    }
}
