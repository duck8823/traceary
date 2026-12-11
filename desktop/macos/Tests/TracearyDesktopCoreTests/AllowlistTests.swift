import Foundation
import Testing
@testable import TracearyDesktopCore

@Suite("Read-only allowlist")
struct AllowlistTests {
    let db = "/private/tmp/fixture/traceary.db"

    @Test("every ReadCommand builds argv that passes the allowlist")
    func commandsPass() throws {
        let commands: [ReadCommand] = [
            .version,
            .listEvents(.all, limit: 200),
            .listEvents(.commandAudits, limit: 1),
            .listEvents(.session("session-fixture-1"), limit: 100),
            .listEvents(.session("/Users/fixture/project/session 1"), limit: 100),
            .listEvents(.session("parent:sub:tool-1"), limit: 100),
            .listEvents(.session("-leading-dash"), limit: 100),
            .showEvent(id: "event-fixture-1"),
            .search(query: "retry 再試行", auditsOnly: false, limit: 100),
            .search(query: "--fix", auditsOnly: true, limit: 50),
            .memoryCandidates(limit: QueryLimits.maxRecords),
        ]
        for command in commands {
            let argv = try command.arguments(dbPath: db)
            try ReadOnlyAllowlist.check(argv)
        }
    }

    @Test("argv is fixed: bounded limit, JSON, explicit store path, positional after --")
    func argvShapes() throws {
        #expect(try ReadCommand.listEvents(.all, limit: 200).arguments(dbPath: db)
            == ["list", "--json", "--limit", "200", "--db-path", db])
        #expect(try ReadCommand.listEvents(.commandAudits, limit: 20).arguments(dbPath: db)
            == ["list", "--json", "--limit", "20", "--kind", "command_executed", "--db-path", db])
        #expect(try ReadCommand.listEvents(.session("a/b c"), limit: 20).arguments(dbPath: db)
            == ["list", "--json", "--limit", "20", "--session-id=a/b c", "--db-path", db])
        #expect(try ReadCommand.showEvent(id: "abc123").arguments(dbPath: db)
            == ["show", "--json", "--db-path", db, "--", "abc123"])
        #expect(try ReadCommand.search(query: "  -v  ", auditsOnly: false, limit: 5).arguments(dbPath: db)
            == ["search", "--json", "--limit", "5", "--db-path", db, "--", "-v"])
        #expect(try ReadCommand.memoryCandidates(limit: 10).arguments(dbPath: db)
            == ["memory", "inbox", "list", "--json", "--limit", "10", "--db-path", db])
        #expect(try ReadCommand.version.arguments(dbPath: db) == ["-v"])
    }

    @Test("write, mutating and unbounded commands are refused", arguments: [
        ["log", "note", "--db-path", "/tmp/x.db"],
        ["audit", "ls", "--json", "--db-path", "/tmp/x.db"],
        ["session", "refine", "s", "--summary", "x", "--json", "--db-path", "/tmp/x.db"],
        ["session", "start", "--json", "--db-path", "/tmp/x.db"],
        ["memory", "inbox", "accept", "m", "--json", "--db-path", "/tmp/x.db"],
        ["memory", "inbox", "reject", "m", "--json", "--db-path", "/tmp/x.db"],
        ["memory", "store", "propose", "--fact", "x", "--json", "--db-path", "/tmp/x.db"],
        ["doctor", "--fix", "--json", "--db-path", "/tmp/x.db"],
        ["store", "compact", "--db-path", "/tmp/x.db"],
        ["bundle", "import", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--follow", "--limit", "5", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit", "0", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit", "501", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit", "5"],
        ["list", "--limit", "5", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit", "5", "--db-path", "relative.db"],
        ["list", "--json", "--limit", "5", "--kind", "note", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--json", "--limit", "5", "--db-path", "/tmp/x.db"],
        ["show", "--json", "--db-path", "/tmp/x.db", "--", "a", "b"],
        ["show", "--json", "--db-path", "/tmp/x.db", "a"],
        ["search", "--json", "--limit", "5", "--db-path", "/tmp/x.db"],
        ["memory", "inbox", "list", "--json", "--limit", "5", "--include-hidden", "--db-path", "/tmp/x.db"],
        ["-v", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit", "5", "--session-id", "s", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit", "5", "--session-id=", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit", "5", "--session-id=a", "--session-id=b", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit", "5", "--session-id=a\nb", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit=5", "--db-path", "/tmp/x.db"],
        ["list", "--json", "--limit", "5", "--db-path=/tmp/x.db"],
        ["search", "--json", "--limit", "5", "--session-id=s", "--db-path", "/tmp/x.db", "--", "q"],
        [],
    ])
    func refused(argv: [String]) {
        #expect(throws: QueryError.self) { try ReadOnlyAllowlist.check(argv) }
    }

    @Test("identifiers and queries are validated before argv is built")
    func argumentValidation() {
        #expect(throws: QueryError.self) { try ReadCommand.showEvent(id: "--db-path").arguments(dbPath: db) }
        #expect(throws: QueryError.self) { try ReadCommand.showEvent(id: "a b").arguments(dbPath: db) }
        #expect(throws: QueryError.self) { try ReadCommand.showEvent(id: "").arguments(dbPath: db) }
        #expect(throws: QueryError.self) { try ReadCommand.listEvents(.session(""), limit: 5).arguments(dbPath: db) }
        #expect(throws: QueryError.self) { try ReadCommand.listEvents(.session("a\u{0}b"), limit: 5).arguments(dbPath: db) }
        #expect(throws: QueryError.self) { try ReadCommand.listEvents(.session("a\nb"), limit: 5).arguments(dbPath: db) }
        #expect(throws: QueryError.self) {
            try ReadCommand.listEvents(.session(String(repeating: "s", count: 201)), limit: 5).arguments(dbPath: db)
        }
        #expect(throws: QueryError.self) { try ReadCommand.search(query: "   ", auditsOnly: false, limit: 5).arguments(dbPath: db) }
        #expect(throws: QueryError.self) { try ReadCommand.search(query: "a\u{0}b", auditsOnly: false, limit: 5).arguments(dbPath: db) }
        #expect(throws: QueryError.self) {
            try ReadCommand.search(query: String(repeating: "x", count: 513), auditsOnly: false, limit: 5).arguments(dbPath: db)
        }
        #expect(throws: QueryError.self) { try ReadCommand.listEvents(.all, limit: 0).arguments(dbPath: db) }
        #expect(throws: QueryError.self) { try ReadCommand.memoryCandidates(limit: 10_000).arguments(dbPath: db) }
    }

    @Test("only the version probe runs without a store")
    func storeRequirement() {
        #expect(!ReadCommand.version.requiresStore)
        #expect(ReadCommand.listEvents(.all, limit: 1).requiresStore)
        #expect(ReadCommand.showEvent(id: "a").requiresStore)
        #expect(ReadCommand.search(query: "a", auditsOnly: false, limit: 1).requiresStore)
        #expect(ReadCommand.memoryCandidates(limit: 1).requiresStore)
    }
}
