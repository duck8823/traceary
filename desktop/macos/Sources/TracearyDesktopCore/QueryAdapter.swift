import Foundation
import os

/// Read-side port of the Desktop. Every method is a bounded read; there is
/// no write method, and none can be added without changing the allowlist.
public protocol TracearyQuerying: Sendable {
    func events(_ filter: EventFilter, limit: Int) async throws(QueryError) -> Page<EventRecord>
    func eventDetail(id: String) async throws(QueryError) -> EventDetail
    func search(query: String, auditsOnly: Bool, limit: Int) async throws(QueryError) -> SearchResults
    func memoryCandidates(limit: Int) async throws(QueryError) -> Page<MemoryCandidate>
    /// The stored quota snapshots. Never refreshes a host source.
    func quotaReport() async throws(QueryError) -> QuotaReport
    func cliVersion() async throws(QueryError) -> String
}

/// Adapter that runs the installed `traceary` CLI read commands.
///
/// Order of checks for every call:
/// 1. resolve the executable (configured path or fixed defaults, no shell);
/// 2. for commands that open the store, require that the store file already
///    exists — otherwise return `storeMissing` without launching anything;
/// 3. build argv from a ``ReadCommand`` and re-check it against
///    ``ReadOnlyAllowlist``;
/// 4. run it with the timeout / byte bounds and decode the JSON contract.
public struct CLIQueryAdapter: TracearyQuerying {
    public let settings: DesktopSettings
    public let limits: QueryLimits
    public let environment: [String: String]
    public let homeDirectory: String
    let runner: ProcessRunning
    let fileSystem: FileSystemProbing
    let cliCandidates: [String]

    private static let logger = Logger(subsystem: "dev.traceary.desktop", category: "query")

    public init(
        settings: DesktopSettings,
        limits: QueryLimits = .standard,
        environment: [String: String] = ProcessInfo.processInfo.environment,
        homeDirectory: String = NSHomeDirectory(),
        runner: ProcessRunning = BoundedProcessRunner(),
        fileSystem: FileSystemProbing = LocalFileSystem(),
        cliCandidates: [String] = CLILocator.defaultCandidates
    ) {
        self.settings = settings
        self.limits = limits
        self.environment = environment
        self.homeDirectory = homeDirectory
        self.runner = runner
        self.fileSystem = fileSystem
        self.cliCandidates = cliCandidates
    }

    public var storeLocation: StoreLocation {
        StoreLocation.resolve(configuredPath: settings.storePath, environment: environment, homeDirectory: homeDirectory)
    }

    public var cliLocator: CLILocator {
        CLILocator(configuredPath: settings.cliPath, homeDirectory: homeDirectory, candidates: cliCandidates)
    }

    // MARK: TracearyQuerying

    public func events(_ filter: EventFilter, limit: Int) async throws(QueryError) -> Page<EventRecord> {
        let data = try await execute(.listEvents(filter, limit: limit))
        let items = try ContractDecoder.events(data)
        return Page(items: items, completeness: .of(count: items.count, limit: limit))
    }

    public func eventDetail(id: String) async throws(QueryError) -> EventDetail {
        try ContractDecoder.eventDetail(try await execute(.showEvent(id: id)))
    }

    public func search(query: String, auditsOnly: Bool, limit: Int) async throws(QueryError) -> SearchResults {
        try ContractDecoder.searchResults(try await execute(.search(query: query, auditsOnly: auditsOnly, limit: limit)))
    }

    public func memoryCandidates(limit: Int) async throws(QueryError) -> Page<MemoryCandidate> {
        let items = try ContractDecoder.memoryCandidates(try await execute(.memoryCandidates(limit: limit)))
        return Page(items: items, completeness: .of(count: items.count, limit: limit))
    }

    public func quotaReport() async throws(QueryError) -> QuotaReport {
        try ContractDecoder.quotaReport(try await execute(.quotaReport))
    }

    public func cliVersion() async throws(QueryError) -> String {
        let data = try await execute(.version)
        let text = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { throw .malformedOutput(detail: "empty version output") }
        return text
    }

    // MARK: Execution

    /// The environment passed to the CLI: a fixed minimal set. Inherited
    /// `TRACEARY_*` session / workspace variables are deliberately dropped so
    /// a read can never be attributed to, or scoped by, an agent session.
    var childEnvironment: [String: String] {
        var env: [String: String] = [
            "HOME": homeDirectory,
            "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
            "TRACEARY_LANG": "en",
            "NO_COLOR": "1",
            "LANG": "en_US.UTF-8",
        ]
        if let tmp = environment["TMPDIR"], !tmp.isEmpty { env["TMPDIR"] = tmp }
        return env
    }

    func execute(_ command: ReadCommand) async throws(QueryError) -> Data {
        let executable: String
        let argv: [String]
        do throws(QueryError) {
            (executable, argv) = try preflight(command)
        } catch {
            Self.logger.info("read \(command.label, privacy: .public) refused before launch class=\(Self.errorClass(error), privacy: .public)")
            throw error
        }

        let request = ProcessRequest(
            executable: executable,
            arguments: argv,
            environment: childEnvironment,
            workingDirectory: "/",
            timeout: limits.timeout,
            maxStdoutBytes: limits.maxStdoutBytes,
            maxStderrBytes: limits.maxStderrBytes
        )
        let started = ContinuousClock.now
        let result: ProcessResult
        do {
            result = try await runner.run(request)
        } catch {
            let mapped = Self.map(error, limits: limits)
            Self.logger.info("read \(command.label, privacy: .public) failed: \(String(describing: mapped).prefix(80), privacy: .private)")
            throw mapped
        }
        let elapsed = ContinuousClock.now - started
        guard result.exitCode == 0 else {
            let error = CLIErrorClassifier.classify(exitCode: result.exitCode, stderr: result.stderr, requestedID: command.requestedID)
            Self.logger.info("read \(command.label, privacy: .public) exit=\(result.exitCode, privacy: .public) class=\(Self.errorClass(error), privacy: .public)")
            throw error
        }
        Self.logger.info("read \(command.label, privacy: .public) ok bytes=\(result.stdout.count, privacy: .public) ms=\(elapsed.components.seconds * 1000 + elapsed.components.attoseconds / 1_000_000_000_000_000, privacy: .public)")
        return result.stdout
    }

    /// Everything that must hold before a process may start.
    func preflight(_ command: ReadCommand) throws(QueryError) -> (executable: String, argv: [String]) {
        if Task.isCancelled { throw .cancelled }
        let executable = try cliLocator.resolve(using: fileSystem)
        let store = storeLocation
        if command.requiresStore {
            try store.requireExistingStore(using: fileSystem)
        }
        let argv = try command.arguments(dbPath: store.path)
        try ReadOnlyAllowlist.check(argv)
        return (executable, argv)
    }

    static func map(_ error: ProcessRunError, limits: QueryLimits) -> QueryError {
        switch error {
        case let .launchFailed(detail): .launchFailed(detail: detail)
        case .timedOut: .timedOut(seconds: limits.timeout.timeInterval)
        case let .stdoutLimitExceeded(cap): .outputTooLarge(limitBytes: cap)
        case .cancelled: .cancelled
        case let .signaled(signal): .commandFailed(exitCode: -signal, detail: "terminated by signal \(signal)")
        }
    }

    /// Content-free class name for logs.
    static func errorClass(_ error: QueryError) -> String {
        switch error {
        case .cliNotFound: "cli-not-found"
        case .cliNotExecutable: "cli-not-executable"
        case .storeMissing: "store-missing"
        case .storeNotAFile: "store-not-a-file"
        case .storeEmpty: "store-empty"
        case .storeNotSQLite: "store-not-sqlite"
        case .invalidStorePath: "invalid-store-path"
        case .schemaNewer: "schema-newer"
        case .incompatibleStore: "incompatible-store"
        case .migrationRequired: "migration-required"
        case .maintenance: "maintenance"
        case .timedOut: "timeout"
        case .outputTooLarge: "output-too-large"
        case .recordNotFound: "not-found"
        case .cancelled: "cancelled"
        case .launchFailed: "launch-failed"
        case .commandFailed: "command-failed"
        case .malformedOutput: "malformed-output"
        case .invalidRequest: "invalid-request"
        }
    }
}
