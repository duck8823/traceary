import Foundation
import Testing
@testable import TracearyDesktopCore

@Suite("Distinct value states")
struct FieldStateTests {
    @Test("text values map to distinct states", arguments: [
        (nil, TextValue.missing),
        ("", .empty),
        ("[REDACTED]", .redacted),
        ("  [REDACTED PRIVATE KEY]\n", .redacted),
        ("token [REDACTED] tail", .value("token [REDACTED] tail")),
        ("unknown", .value("unknown")),
        ("日本語", .value("日本語")),
    ] as [(String?, TextValue)])
    func textValue(raw: String?, expected: TextValue) {
        #expect(TextValue.from(raw) == expected)
    }

    @Test("two markers are partly redacted text, not a whole-value redaction")
    func twoMarkers() {
        let value = TextValue.from("[REDACTED] [REDACTED]")
        #expect(value == .value("[REDACTED] [REDACTED]"))
        #expect(value.containsRedaction)
    }

    @Test("the unknown sentinel is distinct from missing, empty and a value", arguments: [
        (nil, SentinelValue.missing),
        ("", .empty),
        ("unknown", .unknown),
        ("exit_code", .value("exit_code")),
    ] as [(String?, SentinelValue)])
    func sentinel(raw: String?, expected: SentinelValue) {
        #expect(SentinelValue.from(raw) == expected)
    }

    @Test("all text, sentinel, truncation and reference states are pairwise distinct")
    func pairwiseDistinct() {
        let text: [TextValue] = [.missing, .empty, .redacted, .value("x")]
        let sentinel: [SentinelValue] = [.missing, .empty, .unknown, .value("x")]
        let truncation: [Truncation] = [.complete, .truncated(originalBytes: nil), .truncated(originalBytes: 10), .unknown]
        let references: [ReferenceList] = [.missing, .empty, .references(["a"])]
        #expect(Set(text.map { "\($0)" }).count == text.count)
        #expect(Set(sentinel.map { "\($0)" }).count == sentinel.count)
        #expect(Set(truncation.map { "\($0)" }).count == truncation.count)
        #expect(Set(references.map { "\($0)" }).count == references.count)
        #expect(TextValue.empty.text == nil && TextValue.missing.text == nil && TextValue.redacted.text == nil)
    }

    @Test("timestamps parse with and without fractions; bad values stay visible")
    func timestamps() {
        #expect(Timestamp.from("2026-04-08T13:00:00Z").date != nil)
        #expect(Timestamp.from("2026-12-11T08:30:12.819863Z").date != nil)
        #expect(Timestamp.from("2026-12-11T08:30:12.8Z").date != nil)
        #expect(Timestamp.from(nil) == .missing)
        #expect(Timestamp.from("") == .missing)
        #expect(Timestamp.from("yesterday") == .invalid("yesterday"))
    }

    @Test("completeness reports a reached limit")
    func completeness() {
        #expect(Completeness.of(count: 3, limit: 200) == .complete)
        #expect(Completeness.of(count: 200, limit: 200) == .limitReached(200))
    }

    @Test("truncation labels are explicit")
    func truncationLabels() {
        #expect(ValueStateLabel.describe(.complete) == nil)
        #expect(ValueStateLabel.describe(.unknown) == "Truncation unknown")
        #expect(ValueStateLabel.describe(.truncated(originalBytes: nil)) == "Truncated")
        #expect(ValueStateLabel.describe(.truncated(originalBytes: 300_000))?.hasPrefix("Truncated (original ") == true)
    }
}
