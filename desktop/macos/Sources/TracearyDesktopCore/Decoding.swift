import Foundation

/// Decodes the JSON contracts of the allowlisted read commands.
///
/// Decoding is strict about identity (a record without an ID is a contract
/// violation, never a synthesized row) and lenient about optional facets,
/// which map to the explicit `missing` states instead of defaults.
public enum ContractDecoder {
    public static func events(_ data: Data) throws(QueryError) -> [EventRecord] {
        try decode([EventDTO].self, from: data).map(\.record)
    }

    public static func eventDetail(_ data: Data) throws(QueryError) -> EventDetail {
        let dto = try decode(EventDetailDTO.self, from: data)
        return EventDetail(event: dto.event.record, commandAudit: dto.commandAudit?.record)
    }

    public static func memoryCandidates(_ data: Data) throws(QueryError) -> [MemoryCandidate] {
        try decode([MemoryDetailsDTO].self, from: data).map(\.record)
    }

    public static func searchResults(_ data: Data) throws(QueryError) -> SearchResults {
        let dto = try decode(SearchDTO.self, from: data)
        return SearchResults(events: dto.events.map(\.record), sessions: dto.sessions.map(\.record))
    }

    public static func quotaReport(_ data: Data) throws(QueryError) -> QuotaReport {
        try decode(QuotaReportDTO.self, from: data).record
    }

    static func decode<T: Decodable>(_ type: T.Type, from data: Data) throws(QueryError) -> T {
        do {
            return try JSONDecoder().decode(type, from: data)
        } catch let error as QueryError {
            throw error
        } catch let error as DecodingError {
            throw .malformedOutput(detail: describe(error))
        } catch {
            throw .malformedOutput(detail: String(describing: error))
        }
    }

    private static func describe(_ error: DecodingError) -> String {
        func path(_ context: DecodingError.Context) -> String {
            let keys = context.codingPath.map { $0.intValue.map { "[\($0)]" } ?? $0.stringValue }
            return keys.isEmpty ? "<root>" : keys.joined(separator: ".")
        }
        switch error {
        case let .typeMismatch(_, context): return "type mismatch at \(path(context))"
        case let .valueNotFound(_, context): return "missing value at \(path(context))"
        case let .keyNotFound(key, context): return "missing key \(key.stringValue) at \(path(context))"
        case let .dataCorrupted(context): return "invalid JSON at \(path(context))"
        @unknown default: return "undecodable output"
        }
    }
}

// MARK: - DTOs

private struct AnyKey: CodingKey {
    var stringValue: String
    var intValue: Int? { nil }
    init(_ string: String) { stringValue = string }
    init?(stringValue: String) { self.stringValue = stringValue }
    init?(intValue: Int) { nil }
}

private typealias Container = KeyedDecodingContainer<AnyKey>

private extension Container {
    func optional<T: Decodable>(_ type: T.Type, _ key: String) throws -> T? {
        let key = AnyKey(key)
        guard contains(key), try !decodeNil(forKey: key) else { return nil }
        return try decode(type, forKey: key)
    }

    func text(_ key: String) throws -> TextValue { .from(try optional(String.self, key)) }
    func sentinel(_ key: String) throws -> SentinelValue { .from(try optional(String.self, key)) }
    func timestamp(_ key: String) throws -> Timestamp { .from(try optional(String.self, key)) }
    func references(_ key: String) throws -> ReferenceList { .from(try optional([String].self, key)) }

    /// A required, non-empty identifier. Records without one are rejected.
    func identifier(_ key: String) throws -> String {
        guard let value = try optional(String.self, key), !value.isEmpty else {
            throw QueryError.malformedOutput(detail: "record without \(key)")
        }
        return value
    }

    /// Truncation for fields whose flag is always emitted (`input_truncated`).
    /// An absent flag is `unknown`, not `complete`.
    func requiredTruncation(flag: String, originalBytes: String) throws -> Truncation {
        guard let truncated = try optional(Bool.self, flag) else { return .unknown }
        return truncated ? .truncated(originalBytes: try optional(Int.self, originalBytes)) : .complete
    }
}

private struct EventDTO: Decodable {
    let record: EventRecord

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: AnyKey.self)
        // `truncated` is `omitempty` in the list contract: absent means complete.
        let truncated = try c.optional(Bool.self, "truncated") ?? false
        let truncation: Truncation = truncated
            ? .truncated(originalBytes: try c.optional(Int.self, "message_bytes"))
            : .complete
        record = EventRecord(
            id: try c.identifier("event_id"),
            kind: try c.text("kind"),
            client: try c.text("client"),
            agent: try c.text("agent"),
            sessionID: try c.text("session_id"),
            workspace: try c.text("workspace"),
            message: try c.text("message"),
            sourceHook: try c.text("source_hook"),
            createdAt: try c.timestamp("created_at"),
            messageTruncation: truncation,
            tier: try c.text("tier")
        )
    }
}

private struct EventDetailDTO: Decodable {
    let event: EventDTO
    let commandAudit: CommandAuditDTO?

    enum CodingKeys: String, CodingKey {
        case event
        case commandAudit = "command_audit"
    }
}

private struct CommandAuditDTO: Decodable {
    let record: CommandAuditRecord

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: AnyKey.self)
        record = CommandAuditRecord(
            command: try c.text("command"),
            wrapper: try c.text("wrapper"),
            commandName: try c.sentinel("command_name"),
            input: try c.text("input"),
            output: try c.text("output"),
            inputTruncation: try c.requiredTruncation(flag: "input_truncated", originalBytes: "input_original_bytes"),
            outputTruncation: try c.requiredTruncation(flag: "output_truncated", originalBytes: "output_original_bytes"),
            exitCode: .from(try c.optional(Int.self, "exit_code")),
            failed: .from(try c.optional(Bool.self, "failed")),
            failureReason: try c.sentinel("failure_reason"),
            sensitive: try c.optional(SensitiveDTO.self, "sensitive")?.record,
            outputMetadata: try c.optional(OutputMetadataDTO.self, "output_metadata")?.record
        )
    }
}

private struct OutputMetadataDTO: Decodable {
    let record: OutputMetadata

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: AnyKey.self)
        record = OutputMetadata(
            capture: try c.text("capture"),
            bytes: .from(try c.optional(Int.self, "bytes")),
            sha256: try c.text("sha256"),
            truncated: .from(try c.optional(Bool.self, "truncated")),
            paths: try c.optional([String].self, "paths") ?? []
        )
    }
}

private struct SensitiveDTO: Decodable {
    let record: SensitiveClassification

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: AnyKey.self)
        record = SensitiveClassification(
            matched: .from(try c.optional(Bool.self, "matched")),
            coverage: try c.sentinel("coverage"),
            redaction: try c.sentinel("redaction"),
            summary: try c.text("summary"),
            coverageGap: try c.text("coverage_gap")
        )
    }
}

private struct MemoryDetailsDTO: Decodable {
    let record: MemoryCandidate

    init(from decoder: Decoder) throws {
        let outer = try decoder.container(keyedBy: AnyKey.self)
        guard outer.contains(AnyKey("summary")) else {
            throw QueryError.malformedOutput(detail: "memory entry without summary")
        }
        let s = try outer.nestedContainer(keyedBy: AnyKey.self, forKey: AnyKey("summary"))
        record = MemoryCandidate(
            id: try s.identifier("memory_id"),
            type: try s.text("type"),
            scopeKind: try s.text("scope_kind"),
            scopeValue: try s.text("scope_value"),
            fact: try s.text("fact"),
            status: try s.text("status"),
            confidence: try s.sentinel("confidence"),
            source: try s.text("source"),
            validFrom: try s.timestamp("valid_from"),
            validTo: try s.timestamp("valid_to"),
            createdAt: try s.timestamp("created_at"),
            updatedAt: try s.timestamp("updated_at"),
            evidenceRefs: try outer.references("evidence_refs"),
            artifactRefs: try outer.references("artifact_refs")
        )
    }
}

private struct SessionHitDTO: Decodable {
    let record: SessionHit

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: AnyKey.self)
        record = SessionHit(
            id: try c.identifier("session_id"),
            summary: try c.text("summary"),
            eventCount: .from(try c.optional(Int.self, "event_count")),
            startedAt: try c.timestamp("started_at"),
            tier: try c.text("tier")
        )
    }
}

private struct SearchDTO: Decodable {
    let events: [EventDTO]
    let sessions: [SessionHitDTO]
}

private struct QuotaReportDTO: Decodable {
    let record: QuotaReport

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: AnyKey.self)
        // `hosts` is always emitted; a report without it is not "no quota".
        guard let hosts = try c.optional([QuotaHostDTO].self, "hosts") else {
            throw QueryError.malformedOutput(detail: "quota report without hosts")
        }
        record = QuotaReport(
            generatedAt: try c.timestamp("generated_at"),
            staleAfterSeconds: .from(try c.optional(Int.self, "stale_after_seconds")),
            hosts: hosts.map(\.record)
        )
    }
}

private struct QuotaHostDTO: Decodable {
    let record: QuotaHostRecord

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: AnyKey.self)
        let binding = try c.optional(QuotaWindowDTO.self, "binding")
        record = QuotaHostRecord(
            host: try c.identifier("host"),
            status: try c.text("status"),
            refreshError: try c.text("refresh_error"),
            bindingBucket: binding?.record.bucket,
            windows: (try c.optional([QuotaWindowDTO].self, "windows") ?? []).map(\.record)
        )
    }
}

private struct QuotaWindowDTO: Decodable {
    let record: QuotaWindowRecord

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: AnyKey.self)
        record = QuotaWindowRecord(
            host: try c.identifier("host"),
            bucket: try c.identifier("bucket"),
            windowKind: .from(try c.optional(String.self, "window_kind")),
            status: .from(try c.optional(String.self, "status")),
            remainingPercent: .from(try c.optional(Double.self, "remaining_percent")),
            resetsAt: try c.timestamp("resets_at"),
            capturedAt: try c.timestamp("captured_at"),
            source: try c.text("source")
        )
    }
}
