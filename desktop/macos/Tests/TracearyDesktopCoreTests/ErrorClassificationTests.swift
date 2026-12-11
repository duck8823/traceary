import Foundation
import Testing
@testable import TracearyDesktopCore

@Suite("CLI error classification")
struct ErrorClassificationTests {
    @Test("store errors from stderr map to distinct classes")
    func classes() throws {
        func classify(_ name: String, id: String? = nil) throws -> QueryError {
            CLIErrorClassifier.classify(exitCode: 1, stderr: try Fixture.stderr(name), requestedID: id)
        }
        guard case .schemaNewer = try classify("schema_newer") else { Issue.record("schema newer"); return }
        guard case .maintenance = try classify("maintenance") else { Issue.record("maintenance"); return }
        guard case .migrationRequired = try classify("migration_required") else { Issue.record("migration"); return }
        guard case .incompatibleStore = try classify("incompatible") else { Issue.record("incompatible"); return }
        #expect(try classify("not_found", id: "event-missing") == .recordNotFound(id: "event-missing"))
        #expect(try classify("generic") == .commandFailed(exitCode: 1, detail: "unexpected internal failure"))
    }

    @Test("not-found wording without a requested ID stays a generic failure")
    func notFoundNeedsID() throws {
        guard case .commandFailed = CLIErrorClassifier.classify(exitCode: 1, stderr: try Fixture.stderr("not_found"), requestedID: nil) else {
            Issue.record("expected commandFailed")
            return
        }
    }

    @Test("stderr summary is the last line, prefix-free and bounded")
    func summary() {
        #expect(CLIErrorClassifier.summarize("warning\nError: failed to execute CLI command: boom\n\n") == "boom")
        let long = String(repeating: "x", count: 2000)
        #expect(CLIErrorClassifier.summarize(long).count == CLIErrorClassifier.detailLimit + 1)
    }

    @Test("every error class has its own title and symbol")
    func presentationsDistinct() {
        let errors: [QueryError] = [
            .cliNotFound(searched: ["/a"]), .cliNotExecutable(path: "/a"), .storeMissing(path: "/s"),
            .storeNotAFile(path: "/s"), .storeEmpty(path: "/s"), .storeNotSQLite(path: "/s"),
            .invalidStorePath("x"), .schemaNewer(detail: "d"),
            .incompatibleStore(detail: "d"), .migrationRequired(detail: "d"), .maintenance(detail: "d"),
            .timedOut(seconds: 5), .outputTooLarge(limitBytes: 8), .recordNotFound(id: "e"), .cancelled,
            .launchFailed(detail: "d"), .commandFailed(exitCode: 2, detail: "d"), .malformedOutput(detail: "d"),
            .invalidRequest(detail: "d"),
        ]
        let titles = errors.map(\.presentation.title)
        #expect(Set(titles).count == errors.count)
        let classes = errors.map(CLIQueryAdapter.errorClass)
        #expect(Set(classes).count == errors.count)
    }

    @Test("the missing-store message says the Desktop does not create stores")
    func storeMissingWording() {
        let message = QueryError.storeMissing(path: "/s/traceary.db").presentation.message
        #expect(message.contains("/s/traceary.db"))
        #expect(message.contains("never creates a store"))
    }
}
