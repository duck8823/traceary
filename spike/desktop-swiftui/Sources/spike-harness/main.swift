// spike-harness: drives the SwiftUI Desktop spike per the fixed protocol
// (docs/research/desktop-swiftui-spike-protocol.md, baseline 717bf5e2).
//
//   spike-harness plan
//       Print the fixed schedule. Launches nothing, measures nothing.
//   spike-harness check-access
//       Report whether this process may post events (CGPreflightPostEventAccess).
//       Read-only: never requests or changes a privacy setting.
//   spike-harness run --app <TracearySpike.app> --fixtures <dir> --out <evidence.json>
//                     --commit <sha> --resolved <Package.resolved> [--diff-candidate B1|B2]
//       THE COHORT RUN. Every measurement it produces counts under the
//       protocol's rerun rules. Do not run it to "see if it works".
import AppKit
import SpikeCore

func usage() -> Never {
    FileHandle.standardError.write(Data("""
    usage:
      spike-harness plan
      spike-harness check-access
      spike-harness run --app PATH --fixtures DIR --out FILE --commit SHA --resolved FILE [--diff-candidate B1|B2]

    """.utf8))
    exit(64)
}

var args = Array(CommandLine.arguments.dropFirst())
guard let sub = args.first else { usage() }
args.removeFirst()

func option(_ name: String) -> String? {
    guard let i = args.firstIndex(of: name), i + 1 < args.count else { return nil }
    return args[i + 1]
}

func sysctlString(_ name: String) -> String {
    var size = 0
    sysctlbyname(name, nil, &size, nil, 0)
    var buf = [CChar](repeating: 0, count: max(1, size))
    sysctlbyname(name, &buf, &size, nil, 0)
    return String(cString: buf)
}

func sysctlInt(_ name: String) -> UInt64 {
    var v: UInt64 = 0
    var size = MemoryLayout<UInt64>.size
    sysctlbyname(name, &v, &size, nil, 0)
    return v
}

switch sub {
case "plan":
    print("startup: \(TrialSchedule.startupLaunches) fresh-process launches via NSWorkspace.openApplication (new instance)")
    print("idle CPU: \(Int(TrialSchedule.idleCPUWindow)) s window from \(Int(TrialSchedule.idleCPUDelayAfterStartup)) s after first commit, 3 idle terminals")
    print("load per trial: 3 x \(LoadGenerator.bytesPerSecond) B/s for \(LoadGenerator.durationSeconds) s; windows 5-55 s")
    let io = TrialSchedule.interactionOffsets
    print("T1/T3 samples: \(io.count) at \(TrialSchedule.interactionInterval) s, \(io.first!)...\(io.last!) s; failed sample = +inf")
    let ro = TrialSchedule.resizeOffsets
    print("T2/T4 resize: \(ro.count) at \(TrialSchedule.resizeInterval) s, \(ro.first!)...\(String(format: "%.2f", ro.last!)) s; ack deadline \(Int(TrialSchedule.resizeAckDeadlineMs)) ms")
    print("memory: ri_phys_footprint sum over app coalition minus fixture subtree, every 1 s during T1-T4")
    print("timebase: \(MachTime.timebase.numer)/\(MachTime.timebase.denom)")

case "check-access":
    print("CGPreflightPostEventAccess: \(Injector.hasPostEventAccess)")
    print("harness resource coalition: \(ProcessProbe.resourceCoalition(pid: getpid()).map(String.init) ?? "unavailable")")

case "run":
    guard let app = option("--app"), let fixtures = option("--fixtures"), let out = option("--out"),
          let commit = option("--commit"), let resolved = option("--resolved") else { usage() }
    let resolvedData = (try? Data(contentsOf: URL(fileURLWithPath: resolved))) ?? Data()
    let hashesURL = URL(fileURLWithPath: fixtures).appendingPathComponent("fixture-hashes.json")
    let hashes = (try? JSONDecoder().decode([String: String].self, from: Data(contentsOf: hashesURL))) ?? [:]
    let os = ProcessInfo.processInfo.operatingSystemVersion
    let env = Evidence.EnvironmentRecord(
        machine: sysctlString("machdep.cpu.brand_string"), cpuCores: Int(sysctlInt("hw.logicalcpu")),
        memoryBytes: sysctlInt("hw.memsize"), displays: NSScreen.screens.count,
        osVersion: "\(os.majorVersion).\(os.minorVersion).\(os.patchVersion)", osBuild: sysctlString("kern.osversion"),
        arch: sysctlString("hw.machine"), toolchain: option("--toolchain") ?? "Xcode 27.2 (27B52), Swift 6.4.2")
    let evidence = Evidence(runStartUTC: Runner.utcNow(), spikeCommit: commit,
                            packageResolvedSHA256: sha256Hex(resolvedData), fixtureHashes: hashes, environment: env)
    let runner = Runner(appURL: URL(fileURLWithPath: app), outURL: URL(fileURLWithPath: out),
                        fixturesDir: URL(fileURLWithPath: fixtures), evidence: evidence)
    runner.diffCandidateName = option("--diff-candidate") ?? "B1"
    if env.displays < 2 {
        runner.log("one display: the Multi-monitor gate stays unexecuted")
    }
    runner.runAll()
    runner.save()
    print(out)

default:
    usage()
}
