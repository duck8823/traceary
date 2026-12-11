import Foundation
import Synchronization
@testable import TracearyDesktopCore

/// Immutable, synthetic fixtures checked in under `Fixtures/`.
enum Fixture {
    static func data(_ name: String, ext: String = "json", subdirectory: String = "Fixtures") throws -> Data {
        guard let url = Bundle.module.url(forResource: name, withExtension: ext, subdirectory: subdirectory) else {
            throw FixtureError.missing("\(subdirectory)/\(name).\(ext)")
        }
        return try Data(contentsOf: url)
    }

    static func stderr(_ name: String) throws -> Data {
        try data(name, ext: "txt", subdirectory: "Fixtures/stderr")
    }
}

enum FixtureError: Error { case missing(String) }

/// File system double: a fixed map of path → kind. Regular files read as
/// SQLite unless `contents` says otherwise.
struct FakeFileSystem: FileSystemProbing {
    var entries: [String: FileKind]
    var contents: [String: StoreContents] = [:]

    func kind(atPath path: String) -> FileKind { entries[path] ?? .none }

    func storeContents(atPath path: String) -> StoreContents {
        guard case .regularFile = kind(atPath: path) else { return .unreadable }
        return contents[path] ?? .sqlite
    }
}

/// The first bytes of a SQLite 3 database, enough for the header check.
let sqliteHeaderBytes = Data("SQLite format 3".utf8) + Data([0]) + Data(repeating: 0, count: 84)

/// Runner double that records every request and replies from a script.
final class RecordingRunner: ProcessRunning, @unchecked Sendable {
    typealias Reply = @Sendable (ProcessRequest) async throws(ProcessRunError) -> ProcessResult
    private let requestsLock = Mutex<[ProcessRequest]>([])
    private let reply: Reply

    init(reply: @escaping Reply) {
        self.reply = reply
    }

    convenience init(stdout: Data, exitCode: Int32 = 0, stderr: Data = Data()) {
        self.init { _ throws(ProcessRunError) in ProcessResult(exitCode: exitCode, stdout: stdout, stderr: stderr) }
    }

    var requests: [ProcessRequest] { requestsLock.withLock { $0 } }

    func run(_ request: ProcessRequest) async throws(ProcessRunError) -> ProcessResult {
        requestsLock.withLock { $0.append(request) }
        return try await reply(request)
    }
}

enum TestPaths {
    static let cli = "/opt/homebrew/bin/traceary"
    static let home = "/Users/fixture"
    static let store = "/private/tmp/fixture/traceary.db"
}

func makeAdapter(
    runner: ProcessRunning,
    storeExists: Bool = true,
    cliExists: Bool = true,
    limits: QueryLimits = .standard
) -> CLIQueryAdapter {
    var entries: [String: FileKind] = [:]
    if cliExists { entries[TestPaths.cli] = .regularFile(executable: true) }
    if storeExists { entries[TestPaths.store] = .regularFile(executable: false) }
    return CLIQueryAdapter(
        settings: DesktopSettings(cliPath: "", storePath: TestPaths.store),
        limits: limits,
        environment: [:],
        homeDirectory: TestPaths.home,
        runner: runner,
        fileSystem: FakeFileSystem(entries: entries)
    )
}
