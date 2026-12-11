import Darwin
import Foundation

/// What is at a path. Symbolic links are followed, as the CLI does when it
/// opens the store.
public enum FileKind: Equatable, Sendable {
    case none
    case regularFile(executable: Bool)
    case directory
    case other
}

/// File-system probes the adapter needs. Read-only: nothing here creates,
/// opens for writing or modifies a file.
public protocol FileSystemProbing: Sendable {
    func kind(atPath path: String) -> FileKind
}

public struct LocalFileSystem: FileSystemProbing {
    public init() {}

    public func kind(atPath path: String) -> FileKind {
        var info = stat()
        guard stat(path, &info) == 0 else { return .none }
        switch info.st_mode & S_IFMT {
        case S_IFREG: return .regularFile(executable: access(path, X_OK) == 0)
        case S_IFDIR: return .directory
        default: return .other
        }
    }
}

/// User-facing configuration. Empty strings mean "use the default".
public struct DesktopSettings: Equatable, Sendable {
    /// UserDefaults keys. Also settable per launch with `-TracearyCLIPath /x`.
    public static let cliPathKey = "TracearyCLIPath"
    public static let storePathKey = "TracearyDBPath"

    public var cliPath: String
    public var storePath: String

    public init(cliPath: String = "", storePath: String = "") {
        self.cliPath = cliPath
        self.storePath = storePath
    }

    public static func from(_ defaults: UserDefaults) -> DesktopSettings {
        DesktopSettings(
            cliPath: defaults.string(forKey: cliPathKey) ?? "",
            storePath: defaults.string(forKey: storePathKey) ?? ""
        )
    }
}

/// Resolves the `traceary` executable. Never consults a shell, `PATH` or a
/// login shell: only the configured path, or the fixed default locations.
public struct CLILocator: Sendable {
    public static let defaultCandidates = ["/opt/homebrew/bin/traceary", "/usr/local/bin/traceary"]

    public let configuredPath: String
    public let homeDirectory: String
    public let candidates: [String]

    public init(configuredPath: String, homeDirectory: String, candidates: [String] = CLILocator.defaultCandidates) {
        self.configuredPath = configuredPath
        self.homeDirectory = homeDirectory
        self.candidates = candidates
    }

    /// The paths that will be probed, in order.
    public var searchPaths: [String] {
        let configured = configuredPath.trimmingCharacters(in: .whitespacesAndNewlines)
        if !configured.isEmpty { return [PathExpansion.expand(configured, home: homeDirectory)] }
        return candidates
    }

    public func resolve(using fileSystem: FileSystemProbing) throws(QueryError) -> String {
        let paths = searchPaths
        for path in paths {
            switch fileSystem.kind(atPath: path) {
            case .regularFile(executable: true):
                guard path.hasPrefix("/") else { throw .cliNotExecutable(path: path) }
                return path
            case .regularFile(executable: false), .directory, .other:
                // An explicit setting that points at something unusable is
                // reported as such rather than silently skipped.
                if paths.count == 1 { throw .cliNotExecutable(path: path) }
            case .none:
                continue
            }
        }
        throw .cliNotFound(searched: paths)
    }
}

/// Where the store path came from, mirroring the CLI's resolution order
/// (`--db-path` → `TRACEARY_DB_PATH` → `~/.config/traceary/traceary.db`).
public enum StorePathSource: Equatable, Sendable {
    case setting
    case environment
    case defaultLocation
}

public struct StoreLocation: Equatable, Sendable {
    public let path: String
    public let source: StorePathSource

    public init(path: String, source: StorePathSource) {
        self.path = path
        self.source = source
    }

    public static func resolve(
        configuredPath: String,
        environment: [String: String],
        homeDirectory: String
    ) -> StoreLocation {
        let configured = configuredPath.trimmingCharacters(in: .whitespacesAndNewlines)
        if !configured.isEmpty {
            return StoreLocation(path: PathExpansion.expand(configured, home: homeDirectory), source: .setting)
        }
        let env = (environment["TRACEARY_DB_PATH"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if !env.isEmpty {
            return StoreLocation(path: PathExpansion.expand(env, home: homeDirectory), source: .environment)
        }
        let path = (homeDirectory as NSString).appendingPathComponent(".config/traceary/traceary.db")
        return StoreLocation(path: path, source: .defaultLocation)
    }

    /// Checks that the store already exists. This is the guard that keeps the
    /// Desktop from creating a store: `traceary list` (and every other read
    /// command) creates and migrates a store when the path does not exist.
    public func requireExistingStore(using fileSystem: FileSystemProbing) throws(QueryError) {
        guard path.hasPrefix("/") else { throw .invalidStorePath("store path must be absolute: \(path)") }
        switch fileSystem.kind(atPath: path) {
        case .regularFile: return
        case .none: throw .storeMissing(path: path)
        case .directory, .other: throw .storeNotAFile(path: path)
        }
    }
}

enum PathExpansion {
    static func expand(_ path: String, home: String) -> String {
        if path == "~" { return home }
        if path.hasPrefix("~/") { return (home as NSString).appendingPathComponent(String(path.dropFirst(2))) }
        return path
    }
}
