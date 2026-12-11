import Foundation
import Testing
@testable import TracearyDesktopCore

@Suite("JSON contract decoding")
struct DecodingTests {
    @Test("list rows decode with Japanese text, empty, missing and truncated states kept distinct")
    func listEvents() throws {
        let events = try ContractDecoder.events(try Fixture.data("list_events"))
        #expect(events.map(\.id) == ["event-fixture-1", "event-fixture-2", "event-fixture-3", "event-fixture-4"])

        #expect(events[0].message == .value("再試行の調査メモ"))
        #expect(events[0].sourceHook == .missing)
        #expect(events[0].messageTruncation == .complete)
        #expect(events[0].createdAt.date != nil)

        #expect(events[1].client == .empty)
        #expect(events[1].sourceHook == .value("user_prompt_submit"))
        #expect(events[1].createdAt.date != nil, "five fractional digits parse")

        #expect(events[2].messageTruncation == .truncated(originalBytes: 240_000))
        #expect(events[2].isCommandAudit)
        #expect(events[2].createdAt.date != nil, "offset timestamps parse")

        #expect(events[3].message == .empty)
        #expect(events[3].workspace == .missing)
        #expect(events[3].createdAt == .invalid("not-a-time"))
    }

    @Test("an empty list decodes as zero rows, not as an error")
    func emptyList() throws {
        #expect(try ContractDecoder.events(try Fixture.data("list_empty")).isEmpty)
        let search = try ContractDecoder.searchResults(try Fixture.data("search_empty"))
        #expect(search.events.isEmpty && search.sessions.isEmpty)
    }

    @Test("a row without an identifier is a contract violation, never a synthesized record")
    func missingIdentifier() throws {
        #expect(throws: QueryError.malformedOutput(detail: "record without event_id")) {
            try ContractDecoder.events(try Fixture.data("list_missing_id"))
        }
        #expect(throws: QueryError.malformedOutput(detail: "memory entry without summary")) {
            try ContractDecoder.memoryCandidates(try Fixture.data("memory_missing_summary"))
        }
    }

    @Test("type mismatches and cut JSON are malformed output")
    func malformed() throws {
        #expect(throws: QueryError.malformedOutput(detail: "type mismatch at [0].message")) {
            try ContractDecoder.events(try Fixture.data("list_type_mismatch"))
        }
        let cut = try Fixture.data("list_cut")
        #expect {
            try ContractDecoder.events(cut)
        } throws: { error in
            guard case .malformedOutput = error as? QueryError else { return false }
            return true
        }
    }

    @Test("audit detail keeps redacted, partly redacted, truncated and unknown values apart")
    func auditRedactedTruncated() throws {
        let detail = try ContractDecoder.eventDetail(try Fixture.data("show_audit_redacted_truncated"))
        #expect(detail.event.message == .empty)
        guard case let .present(audit) = detail.auditState else {
            Issue.record("expected an audit")
            return
        }
        #expect(audit.input == .redacted)
        #expect(audit.inputTruncation == .complete)
        #expect(audit.output.text == "Authorization: Bearer [REDACTED] and more output")
        #expect(audit.output.containsRedaction)
        #expect(audit.outputTruncation == .truncated(originalBytes: 300_000))
        #expect(audit.commandName == .unknown)
        #expect(audit.failureReason == .unknown)
        #expect(audit.exitCode == .reported(1))
        #expect(audit.failed == .reported(true))
        #expect(audit.sensitive?.redaction == .unknown)
        #expect(audit.sensitive?.coverage == .value("partial"))
        #expect(audit.sensitive?.matched == .reported(false))
    }

    @Test("metadata-only output decodes as not retained, not as empty")
    func metadataOnlyOutput() throws {
        let detail = try ContractDecoder.eventDetail(try Fixture.data("show_audit_metadata_only"))
        guard case let .present(audit) = detail.auditState else {
            Issue.record("expected an audit")
            return
        }
        #expect(audit.output == .empty)
        let metadata = try #require(audit.outputMetadata)
        #expect(metadata.capture == .value(OutputMetadata.metadataOnlyCapture))
        #expect(metadata.bytes == .reported(4096))
        #expect(metadata.truncated == .reported(true))
        #expect(metadata.paths == ["example/file.txt"])
        #expect(metadata.sha256.text?.count == 64)
        #expect(ValueStateLabel.describe(metadata) == "Not retained (metadata only, 4096 bytes, truncated)")

        let plain = try ContractDecoder.eventDetail(try Fixture.data("show_audit_redacted_truncated"))
        guard case let .present(retained) = plain.auditState else {
            Issue.record("expected an audit")
            return
        }
        #expect(retained.outputMetadata == nil)
    }

    @Test("metadata labels keep unreported and untruncated fields distinct")
    func metadataLabels() {
        #expect(
            ValueStateLabel.describe(OutputMetadata(capture: .value("metadata_only"), bytes: .reported(1), truncated: .reported(false)))
                == "Not retained (metadata only, 1 byte)"
        )
        #expect(
            ValueStateLabel.describe(OutputMetadata())
                == "Not retained (capture not reported, size not reported, truncation unknown)"
        )
        #expect(
            ValueStateLabel.describe(OutputMetadata(capture: .value("hash_only"), bytes: .reported(0), truncated: .reported(false)))
                == "Not retained (capture: hash_only, 0 bytes)"
        )
    }

    @Test("absent truncation flags are unknown, an absent exit code is missing")
    func auditFlagsMissing() throws {
        let detail = try ContractDecoder.eventDetail(try Fixture.data("show_audit_flags_missing"))
        guard case let .present(audit) = detail.auditState else {
            Issue.record("expected an audit")
            return
        }
        #expect(audit.input == .missing)
        #expect(audit.output == .empty)
        #expect(audit.inputTruncation == .unknown)
        #expect(audit.outputTruncation == .unknown)
        #expect(audit.exitCode == .missing)
        #expect(audit.failed == .missing)
        #expect(audit.wrapper == .missing)
        #expect(audit.sensitive == nil)
    }

    @Test("a command event without an audit row is missing; a note has no audit to show")
    func auditPresence() throws {
        let missing = try ContractDecoder.eventDetail(try Fixture.data("show_audit_without_audit_row"))
        #expect(missing.auditState == .missing)
        let note = try ContractDecoder.eventDetail(try Fixture.data("show_note"))
        #expect(note.auditState == .notApplicable)
        #expect(note.event.message == .value("再試行の調査メモ"))
    }

    @Test("memory candidates keep missing and empty reference lists apart")
    func memoryCandidates() throws {
        let candidates = try ContractDecoder.memoryCandidates(try Fixture.data("memory_inbox"))
        #expect(candidates.map(\.id) == ["memory-fixture-1", "memory-fixture-2"])
        #expect(candidates[0].evidenceRefs == .references(["issue:1"]))
        #expect(candidates[0].artifactRefs == .empty)
        #expect(candidates[0].validTo == .missing)
        #expect(candidates[0].confidence == .value("low"))
        #expect(candidates[1].evidenceRefs == .missing)
        #expect(candidates[1].artifactRefs == .missing)
        #expect(candidates[1].confidence == .unknown)
        #expect(candidates[1].fact == .value("日本語の制約メモ"))
        #expect(candidates[1].validTo.date != nil)
    }

    @Test("search returns event and refinement tiers")
    func search() throws {
        let results = try ContractDecoder.searchResults(try Fixture.data("search_results"))
        #expect(results.events.map(\.id) == ["event-fixture-1"])
        #expect(results.events[0].tier == .value("fallback"))
        #expect(results.sessions.map(\.id) == ["session-fixture-2"])
        #expect(results.sessions[0].tier == .value("refinement"))
        #expect(results.sessions[0].eventCount == .reported(0))
    }

    @Test("a search envelope without a tier key is malformed, not empty")
    func searchMissingTier() {
        #expect(throws: QueryError.malformedOutput(detail: "missing key sessions at <root>")) {
            try ContractDecoder.searchResults(Data(#"{"events": []}"#.utf8))
        }
    }
}
