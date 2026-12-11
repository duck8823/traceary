import Foundation

/// Evidence file shape for `docs/adr/evidence/desktop-d0-swiftui-<date>.json`,
/// following the protocol's Evidence section. Only synthetic fixture bytes and
/// numbers are stored; no transcript, credential, prompt or terminal content.
public struct Evidence: Codable, Sendable {
    public var schema = "traceary.desktop-d0-swiftui/v1"
    public var protocolBaseline = "717bf5e2"
    public var runStartUTC: String
    public var spikeCommit: String
    public var packageResolvedSHA256: String
    public var fixtureHashes: [String: String]
    public var environment: EnvironmentRecord
    public var timebase: Timebase
    public var runs: [Run]
    public var gates: [GateResult]

    public init(runStartUTC: String, spikeCommit: String, packageResolvedSHA256: String,
                fixtureHashes: [String: String], environment: EnvironmentRecord, runs: [Run] = [], gates: [GateResult] = []) {
        self.runStartUTC = runStartUTC; self.spikeCommit = spikeCommit
        self.packageResolvedSHA256 = packageResolvedSHA256; self.fixtureHashes = fixtureHashes
        self.environment = environment; self.runs = runs; self.gates = gates
        self.timebase = Timebase(numer: MachTime.timebase.numer, denom: MachTime.timebase.denom)
    }

    public struct Timebase: Codable, Sendable { public var numer: UInt32; public var denom: UInt32 }

    public struct EnvironmentRecord: Codable, Sendable {
        public var machine: String
        public var cpuCores: Int
        public var memoryBytes: UInt64
        public var displays: Int
        public var osVersion: String
        public var osBuild: String
        public var arch: String
        public var toolchain: String
        public var deploymentTarget = "macOS 26.0"
        public var build = "Release, ad-hoc signed, hardened runtime, App Sandbox"
        public init(machine: String, cpuCores: Int, memoryBytes: UInt64, displays: Int, osVersion: String, osBuild: String, arch: String, toolchain: String) {
            self.machine = machine; self.cpuCores = cpuCores; self.memoryBytes = memoryBytes; self.displays = displays
            self.osVersion = osVersion; self.osBuild = osBuild; self.arch = arch; self.toolchain = toolchain
        }
    }

    public enum RunStatus: String, Codable, Sendable { case complete, aborted, harnessFailure }

    /// One run of one gate or trial. Aborted runs stay recorded with a cause.
    public struct Run: Codable, Sendable {
        public var name: String // startup, idleCPU, T1, T2, T3, T4, or a gate name
        public var startedUTC: String
        public var status: RunStatus
        public var abortCause: String?
        public var coalition: CoalitionRecord?
        public var appPid: Int32?
        public var startup: StartupRecord?
        public var trial: TrialRecord?
        public var idleCPU: IdleCPURecord?
        public var notes: [String] = []
        public init(name: String, startedUTC: String, status: RunStatus) {
            self.name = name; self.startedUTC = startedUTC; self.status = status
        }
    }

    public struct CoalitionRecord: Codable, Sendable {
        public var harness: UInt64
        public var app: UInt64
        public var equal: Bool { harness == app }
        public init(harness: UInt64, app: UInt64) { self.harness = harness; self.app = app }
    }

    public struct StartupRecord: Codable, Sendable {
        public init(launchMach: UInt64, rootOnAppearMach: UInt64?, firstCommitMach: UInt64?, firstCommitMediaTime: Double?, startupMs: LatencyValue) { self.launchMach = launchMach; self.rootOnAppearMach = rootOnAppearMach; self.firstCommitMach = firstCommitMach; self.firstCommitMediaTime = firstCommitMediaTime; self.startupMs = startupMs }
        public var launchMach: UInt64
        public var rootOnAppearMach: UInt64?
        public var firstCommitMach: UInt64?
        public var firstCommitMediaTime: Double?
        public var startupMs: LatencyValue
    }

    public struct IdleCPURecord: Codable, Sendable {
        public init(windowStartMach: UInt64, windowEndMach: UInt64, pids: [ProcessRecord], percentOfOneCPU: Double) { self.windowStartMach = windowStartMach; self.windowEndMach = windowEndMach; self.pids = pids; self.percentOfOneCPU = percentOfOneCPU }
        public var windowStartMach: UInt64
        public var windowEndMach: UInt64
        public var pids: [ProcessRecord]
        public var percentOfOneCPU: Double
    }

    public struct WindowStateSample: Codable, Sendable {
        public init(offsetSeconds: Double, appActive: Bool, windowKey: Bool, miniaturized: Bool, occlusionVisible: Bool, frontmostIsApp: Bool) { self.offsetSeconds = offsetSeconds; self.appActive = appActive; self.windowKey = windowKey; self.miniaturized = miniaturized; self.occlusionVisible = occlusionVisible; self.frontmostIsApp = frontmostIsApp }
        public var offsetSeconds: Double
        public var appActive: Bool
        public var windowKey: Bool
        public var miniaturized: Bool
        public var occlusionVisible: Bool
        public var frontmostIsApp: Bool
    }

    public struct TrialRecord: Codable, Sendable {
        public var trial: String
        public var foreground: Bool
        public var loadStartMach: UInt64
        public var interactionSamples: [InteractionSample] = []
        public var interactionP95Ms: LatencyValue?
        public var resizeRequests: [ResizeRequest] = []
        public var resizeAcks: [ResizeAck] = []
        public var resizeVerdicts: [ResizeVerdict] = []
        public var resizeAcknowledged: Int?
        public var memorySamples: [MemorySample] = []
        public var maxFootprintBytes: UInt64?
        public var windowState: [WindowStateSample] = []
        public var appNapNote = "App Nap state is not directly observable through a public API; activity/occlusion/key state recorded per second instead"
        public var delivery: [DeliveryRecord] = []
        public init(trial: String, foreground: Bool, loadStartMach: UInt64) {
            self.trial = trial; self.foreground = foreground; self.loadStartMach = loadStartMach
        }
    }

    public struct InteractionSample: Codable, Sendable {
        public init(index: Int, terminal: Int?, scheduledOffset: Double, eventTimestamp: UInt64, commitMach: UInt64?, echoMatched: Bool?, latencyMs: LatencyValue, failure: String?) { self.index = index; self.terminal = terminal; self.scheduledOffset = scheduledOffset; self.eventTimestamp = eventTimestamp; self.commitMach = commitMach; self.echoMatched = echoMatched; self.latencyMs = latencyMs; self.failure = failure }
        public var index: Int
        public var terminal: Int?
        public var scheduledOffset: Double
        public var eventTimestamp: UInt64
        public var commitMach: UInt64?
        public var echoMatched: Bool?
        public var latencyMs: LatencyValue
        public var failure: String?
    }

    public struct MemorySample: Codable, Sendable {
        public init(offsetSeconds: Double, footprintBytes: UInt64, pids: [Int32]) { self.offsetSeconds = offsetSeconds; self.footprintBytes = footprintBytes; self.pids = pids }
        public var offsetSeconds: Double
        public var footprintBytes: UInt64
        public var pids: [Int32]
    }

    public struct DeliveryRecord: Codable, Sendable {
        public init(terminal: Int, sentBytes: Int?, sentSHA256: String?, deliveredBytes: Int, deliveredSHA256: String, maxInFlight: Int, cap: Int, byteExact: Bool, capRespected: Bool) { self.terminal = terminal; self.sentBytes = sentBytes; self.sentSHA256 = sentSHA256; self.deliveredBytes = deliveredBytes; self.deliveredSHA256 = deliveredSHA256; self.maxInFlight = maxInFlight; self.cap = cap; self.byteExact = byteExact; self.capRespected = capRespected }
        public var terminal: Int
        public var sentBytes: Int?
        public var sentSHA256: String?
        public var deliveredBytes: Int
        public var deliveredSHA256: String
        public var maxInFlight: Int
        public var cap: Int
        public var byteExact: Bool
        public var capRespected: Bool
    }

    public enum GateState: String, Codable, Sendable { case pass, fail, unexecuted }

    public struct GateResult: Codable, Sendable {
        public var gate: String
        public var state: GateState
        public var detail: String
        public var observer: String?
        public var observedUTC: String?
        public init(gate: String, state: GateState, detail: String, observer: String? = nil, observedUTC: String? = nil) {
            self.gate = gate; self.state = state; self.detail = detail; self.observer = observer; self.observedUTC = observedUTC
        }
    }

    public func encoded() throws -> Data {
        let enc = JSONEncoder()
        enc.outputFormatting = [.prettyPrinted, .sortedKeys]
        return try enc.encode(self)
    }

    /// Every gate in the protocol's correctness table, initially unexecuted.
    public static let protocolGates = [
        "Japanese IME commit", "Japanese IME cancel", "Decomposed Unicode paste", "TUI/Unicode rendering",
        "Clipboard copy", "OSC 52", "Resize storm", "Large output", "Diff view", "PTY source crash",
        "App crash and relaunch", "VoiceOver", "Reduce Transparency / Increase Contrast",
        "Close/reopen and menus", "Sleep/wake", "Multi-monitor",
    ]
}
