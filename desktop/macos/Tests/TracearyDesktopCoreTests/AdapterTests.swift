import Foundation
import Testing
@testable import TracearyDesktopCore

@Suite("CLI query adapter")
struct AdapterTests {
    @Test("a missing store is reported without launching the CLI, for every store read")
    func storeMissingNeverLaunches() async throws {
        let runner = RecordingRunner(stdout: Data("[]".utf8))
        let adapter = makeAdapter(runner: runner, storeExists: false)
        let missing = QueryError.storeMissing(path: TestPaths.store)
        await #expect(throws: missing) { try await adapter.events(.all, limit: 10) }
        await #expect(throws: missing) { try await adapter.events(.commandAudits, limit: 10) }
        await #expect(throws: missing) { try await adapter.eventDetail(id: "event-1") }
        await #expect(throws: missing) { try await adapter.search(query: "x", auditsOnly: false, limit: 10) }
        await #expect(throws: missing) { try await adapter.memoryCandidates(limit: 10) }
        #expect(runner.requests.isEmpty)

        // The version probe does not open the store, so it still runs.
        _ = try? await adapter.cliVersion()
        #expect(runner.requests.map(\.arguments) == [["-v"]])
    }

    @Test("store paths that are not regular files or not absolute are refused before launch")
    func storePathShapes() async {
        let runner = RecordingRunner(stdout: Data("[]".utf8))
        let directory = CLIQueryAdapter(
            settings: DesktopSettings(storePath: TestPaths.store), environment: [:], homeDirectory: TestPaths.home,
            runner: runner,
            fileSystem: FakeFileSystem(entries: [TestPaths.cli: .regularFile(executable: true), TestPaths.store: .directory])
        )
        await #expect(throws: QueryError.storeNotAFile(path: TestPaths.store)) { try await directory.events(.all, limit: 5) }

        let relative = CLIQueryAdapter(
            settings: DesktopSettings(storePath: "relative/traceary.db"), environment: [:], homeDirectory: TestPaths.home,
            runner: runner,
            fileSystem: FakeFileSystem(entries: [TestPaths.cli: .regularFile(executable: true)])
        )
        await #expect(throws: QueryError.self) { try await relative.events(.all, limit: 5) }

        for (contents, error) in [
            (StoreContents.empty, QueryError.storeEmpty(path: TestPaths.store)),
            (.notSQLite, .storeNotSQLite(path: TestPaths.store)),
            (.unreadable, .invalidStorePath("store file cannot be read: \(TestPaths.store)")),
        ] {
            let adapter = CLIQueryAdapter(
                settings: DesktopSettings(storePath: TestPaths.store), environment: [:], homeDirectory: TestPaths.home,
                runner: runner,
                fileSystem: FakeFileSystem(
                    entries: [TestPaths.cli: .regularFile(executable: true), TestPaths.store: .regularFile(executable: false)],
                    contents: [TestPaths.store: contents]
                )
            )
            await #expect(throws: error) { try await adapter.events(.all, limit: 5) }
            await #expect(throws: error) { try await adapter.eventDetail(id: "event-1") }
        }
        #expect(runner.requests.isEmpty)
    }

    @Test("an absent CLI is reported with the searched paths; no shell or PATH lookup")
    func cliMissing() async {
        let runner = RecordingRunner(stdout: Data("[]".utf8))
        let adapter = makeAdapter(runner: runner, cliExists: false)
        await #expect(throws: QueryError.cliNotFound(searched: CLILocator.defaultCandidates)) {
            try await adapter.events(.all, limit: 5)
        }
        #expect(runner.requests.isEmpty)
    }

    @Test("a configured CLI path wins and must be executable")
    func configuredCLI() throws {
        let fs = FakeFileSystem(entries: [
            "/Users/fixture/bin/traceary": .regularFile(executable: false),
            TestPaths.cli: .regularFile(executable: true),
        ])
        let locator = CLILocator(configuredPath: "~/bin/traceary", homeDirectory: TestPaths.home)
        #expect(locator.searchPaths == ["/Users/fixture/bin/traceary"])
        #expect(throws: QueryError.cliNotExecutable(path: "/Users/fixture/bin/traceary")) { try locator.resolve(using: fs) }
        #expect(try CLILocator(configuredPath: "", homeDirectory: TestPaths.home).resolve(using: fs) == TestPaths.cli)
    }

    @Test("the store path follows setting, then TRACEARY_DB_PATH, then the default")
    func storeResolution() {
        let env = ["TRACEARY_DB_PATH": "~/custom.db"]
        #expect(StoreLocation.resolve(configuredPath: "/s.db", environment: env, homeDirectory: TestPaths.home)
            == StoreLocation(path: "/s.db", source: .setting))
        #expect(StoreLocation.resolve(configuredPath: " ", environment: env, homeDirectory: TestPaths.home)
            == StoreLocation(path: "/Users/fixture/custom.db", source: .environment))
        #expect(StoreLocation.resolve(configuredPath: "", environment: [:], homeDirectory: TestPaths.home)
            == StoreLocation(path: "/Users/fixture/.config/traceary/traceary.db", source: .defaultLocation))
    }

    @Test("requests carry the bounds, explicit store path and an isolated environment")
    func requestShape() async throws {
        let runner = RecordingRunner(stdout: try Fixture.data("list_events"))
        let limits = QueryLimits(timeout: .seconds(3), maxStdoutBytes: 4096, maxStderrBytes: 512)
        var adapter = makeAdapter(runner: runner, limits: limits)
        adapter = CLIQueryAdapter(
            settings: adapter.settings, limits: limits,
            environment: ["TRACEARY_SESSION_ID": "agent-session", "TRACEARY_WORKSPACE": "w", "TMPDIR": "/private/tmp/x/"],
            homeDirectory: TestPaths.home, runner: runner,
            fileSystem: FakeFileSystem(entries: [TestPaths.cli: .regularFile(executable: true), TestPaths.store: .regularFile(executable: false)])
        )
        let page = try await adapter.events(.all, limit: 4)
        #expect(page.items.count == 4)
        #expect(page.completeness == .limitReached(4))

        let request = try #require(runner.requests.first)
        #expect(request.executable == TestPaths.cli)
        #expect(request.arguments == ["list", "--json", "--limit", "4", "--db-path", TestPaths.store])
        #expect(request.timeout == .seconds(3))
        #expect(request.maxStdoutBytes == 4096)
        #expect(request.maxStderrBytes == 512)
        #expect(request.workingDirectory == "/")
        #expect(request.environment["TRACEARY_LANG"] == "en")
        #expect(request.environment["TRACEARY_SESSION_ID"] == nil)
        #expect(request.environment["TRACEARY_WORKSPACE"] == nil)
        #expect(request.environment["TRACEARY_DB_PATH"] == nil)
        #expect(request.environment["TMPDIR"] == "/private/tmp/x/")
    }

    @Test("fewer rows than the limit is a complete page")
    func completePage() async throws {
        let adapter = makeAdapter(runner: RecordingRunner(stdout: try Fixture.data("memory_inbox")))
        let page = try await adapter.memoryCandidates(limit: 200)
        #expect(page.items.count == 2)
        #expect(page.completeness == .complete)
    }

    @Test("runner bounds map to distinct errors", arguments: [
        (ProcessRunError.timedOut, QueryError.timedOut(seconds: 5)),
        (.stdoutLimitExceeded(8_388_608), .outputTooLarge(limitBytes: 8_388_608)),
        (.cancelled, .cancelled),
        (.launchFailed("denied"), .launchFailed(detail: "denied")),
        (.signaled(9), .commandFailed(exitCode: -9, detail: "terminated by signal 9")),
    ] as [(ProcessRunError, QueryError)])
    func runnerErrors(runError: ProcessRunError, expected: QueryError) async {
        let adapter = makeAdapter(runner: RecordingRunner { _ throws(ProcessRunError) in throw runError })
        await #expect(throws: expected) { try await adapter.events(.all, limit: 5) }
    }

    @Test("non-zero exits are classified from stderr and never yield records")
    func exitClassification() async throws {
        let adapter = makeAdapter(runner: RecordingRunner(stdout: Data("[]".utf8), exitCode: 1, stderr: try Fixture.stderr("schema_newer")))
        await #expect {
            try await adapter.events(.all, limit: 5)
        } throws: { error in
            guard case .schemaNewer = error as? QueryError else { return false }
            return true
        }
        let notFound = makeAdapter(runner: RecordingRunner(stdout: Data(), exitCode: 1, stderr: try Fixture.stderr("not_found")))
        await #expect(throws: QueryError.recordNotFound(id: "event-missing")) { try await notFound.eventDetail(id: "event-missing") }
    }

    @Test("invalid requests are refused before launch")
    func invalidRequest() async {
        let runner = RecordingRunner(stdout: Data("[]".utf8))
        let adapter = makeAdapter(runner: runner)
        await #expect(throws: QueryError.self) { try await adapter.eventDetail(id: "--fix") }
        await #expect(throws: QueryError.self) { try await adapter.events(.all, limit: 100_000) }
        #expect(runner.requests.isEmpty)
    }
}

/// End to end with a real process: a stand-in `traceary` executable that
/// records that it ran. Proves the missing-store guard holds before spawn and
/// that nothing creates the store file.
@Suite("No store initialization")
struct NoStoreInitializationTests {
    @Test("a missing store is never created and the CLI is never started")
    func missingStoreUntouched() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("traceary-desktop-tests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }

        let marker = root.appendingPathComponent("cli-ran").path
        let store = root.appendingPathComponent("store/traceary.db").path
        let cli = root.appendingPathComponent("traceary").path
        let script = "#!/bin/sh\n/usr/bin/touch '\(marker)'\necho '[]'\n"
        try script.write(toFile: cli, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: cli)

        let adapter = CLIQueryAdapter(
            settings: DesktopSettings(cliPath: cli, storePath: store),
            environment: [:],
            homeDirectory: root.path
        )
        await #expect(throws: QueryError.storeMissing(path: store)) { try await adapter.events(.all, limit: 5) }
        await #expect(throws: QueryError.storeMissing(path: store)) { try await adapter.memoryCandidates(limit: 5) }
        #expect(!FileManager.default.fileExists(atPath: marker), "the CLI must not run")
        #expect(!FileManager.default.fileExists(atPath: store), "the store must not be created")
        #expect(!FileManager.default.fileExists(atPath: (store as NSString).deletingLastPathComponent))

        // Positive control: once a store exists, the same adapter does run it.
        try FileManager.default.createDirectory(atPath: (store as NSString).deletingLastPathComponent, withIntermediateDirectories: true)
        FileManager.default.createFile(atPath: store, contents: sqliteHeaderBytes)
        let page = try await adapter.events(.all, limit: 5)
        #expect(page.items.isEmpty)
        #expect(FileManager.default.fileExists(atPath: marker))
    }

    @Test("an empty or non-SQLite store file is refused before launch and left untouched")
    func emptyAndForeignStoreUntouched() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("traceary-desktop-tests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }

        let marker = root.appendingPathComponent("cli-ran").path
        let cli = root.appendingPathComponent("traceary").path
        let script = "#!/bin/sh\n/usr/bin/touch '\(marker)'\necho '[]'\n"
        try script.write(toFile: cli, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: cli)

        let cases: [(name: String, contents: Data, error: (String) -> QueryError)] = [
            ("empty.db", Data(), { .storeEmpty(path: $0) }),
            ("text.db", Data("not a database, just text that is long enough".utf8), { .storeNotSQLite(path: $0) }),
            ("short.db", Data("SQLite".utf8), { .storeNotSQLite(path: $0) }),
        ]
        for item in cases {
            let store = root.appendingPathComponent(item.name).path
            FileManager.default.createFile(atPath: store, contents: item.contents)
            let adapter = CLIQueryAdapter(
                settings: DesktopSettings(cliPath: cli, storePath: store),
                environment: [:],
                homeDirectory: root.path
            )
            await #expect(throws: item.error(store)) { try await adapter.events(.all, limit: 5) }
            await #expect(throws: item.error(store)) { try await adapter.memoryCandidates(limit: 5) }
            #expect(try Data(contentsOf: URL(fileURLWithPath: store)) == item.contents, "the store file must not change")
            for suffix in ["-wal", "-shm", ".lock"] {
                #expect(!FileManager.default.fileExists(atPath: store + suffix), "no \(suffix) beside \(item.name)")
            }
        }
        #expect(!FileManager.default.fileExists(atPath: marker), "the CLI must not run")
    }
}
