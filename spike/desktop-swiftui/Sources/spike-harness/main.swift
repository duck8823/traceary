// spike-harness: drives the SwiftUI Desktop spike per the fixed protocol
// (docs/research/desktop-swiftui-spike-protocol.md, baseline 717bf5e2, Amendment 1).
//
//   spike-harness plan
//       Print the fixed schedule. Launches nothing, measures nothing.
//   spike-harness check-access
//       Report post-event and Accessibility state. Read-only: never requests
//       or changes a privacy setting.
//   spike-harness run --app <TracearySpike.app> --fixtures <dir> --out <evidence.json>
//                     --commit <sha> --resolved <Package.resolved>
//                     [--agreed-window <text>] [--toolchain <text>] [--dry-run]
//       THE COHORT RUN. Every measurement it produces counts under the
//       protocol's rerun rules. Do not run it to "see if it works".
//       Without --agreed-window the pasteboard gates stay unexecuted.
//       --dry-run prints the run header and launches nothing.
import AppKit
import SpikeCore

func usage() -> Never {
    FileHandle.standardError.write(Data("""
    usage:
      spike-harness plan
      spike-harness check-access
      spike-harness run --app PATH --fixtures DIR --out FILE --commit SHA --resolved FILE
                        [--agreed-window TEXT] [--toolchain TEXT] [--dry-run]

    """.utf8))
    exit(64)
}

var args = Array(CommandLine.arguments.dropFirst())
guard let sub = args.first else { usage() }
args.removeFirst()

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
    print("trials: " + Runner.trialOrder.map { $0.candidate.map(CohortJudgement.t3Name) ?? $0.name }.joined(separator: ", ") + ", T5")
    print("load per trial: 3 x \(LoadGenerator.bytesPerSecond) B/s for \(LoadGenerator.durationSeconds) s; windows 5-55 s")
    let io = TrialSchedule.interactionOffsets
    print("T1/T3 samples: \(io.count) at \(TrialSchedule.interactionInterval) s, \(io.first!)...\(io.last!) s; start = harness mach before post; failed sample = +inf")
    let ro = TrialSchedule.resizeOffsets
    print("T2/T4 resize: \(ro.count) at \(TrialSchedule.resizeInterval) s, \(ro.first!)...\(String(format: "%.2f", ro.last!)) s; ack deadline \(Int(TrialSchedule.resizeAckDeadlineMs)) ms")
    let ps = PingWindow.schedule()
    print("T5: terminal \(PingWindow.killedTerminal + 1) source killed at \(Int(PingWindow.killOffset)) s; \(ps.count) pings \(Int(ps.first!))...\(Int(ps.last!)) s, \(Int(PingWindow.deadlineMs)) ms; excluded from thresholds")
    print("memory: ri_phys_footprint by pid every 1 s during T1-T4, summed over start/end coalition union minus fixture subtree")
    print("pasteboard gates: only with --agreed-window; otherwise unexecuted")
    print("correlation self-check: \(CorrelationSelfCheck.Record().planned)")
    print("timebase: \(MachTime.timebase.numer)/\(MachTime.timebase.denom)")

case "check-access":
    print("CGPreflightPostEventAccess: \(Injector.hasPostEventAccess)")
    print("AXIsProcessTrusted: \(Injector.accessibilityTrusted)")
    print("harness resource coalition: \(ProcessProbe.resourceCoalition(pid: getpid()).map(String.init) ?? "unavailable")")

case "run":
    let ra: RunArguments
    do { ra = try RunArguments.parse(args) } catch {
        FileHandle.standardError.write(Data("spike-harness run: \(error)\n".utf8))
        usage()
    }
    let resolvedData = (try? Data(contentsOf: URL(fileURLWithPath: ra.resolved))) ?? Data()
    let hashesURL = URL(fileURLWithPath: ra.fixtures).appendingPathComponent("fixture-hashes.json")
    let hashes = (try? JSONDecoder().decode([String: String].self, from: Data(contentsOf: hashesURL))) ?? [:]
    let os = ProcessInfo.processInfo.operatingSystemVersion
    let env = Evidence.EnvironmentRecord(
        machine: sysctlString("machdep.cpu.brand_string"), cpuCores: Int(sysctlInt("hw.logicalcpu")),
        memoryBytes: sysctlInt("hw.memsize"), displays: NSScreen.screens.count,
        osVersion: "\(os.majorVersion).\(os.minorVersion).\(os.patchVersion)", osBuild: sysctlString("kern.osversion"),
        arch: sysctlString("hw.machine"), toolchain: ra.toolchain ?? "Xcode 27.2 (27B52), Swift 6.4.2")
    var evidence = Evidence(runStartUTC: Runner.utcNow(), spikeCommit: ra.commit,
                            packageResolvedSHA256: sha256Hex(resolvedData), fixtureHashes: hashes, environment: env)
    evidence.pasteboardAgreedWindow = ra.agreedWindow
    if ra.dryRun {
        // Parses and prints the header only: no launch, no event, no permission read.
        FileHandle.standardError.write(Data("dry run: a real run would first run the input correlation self-check: \(evidence.correlationSelfCheck.planned)\n".utf8))
        print(String(decoding: try! evidence.encoded(), as: UTF8.self))
        exit(0)
    }
    let runner = Runner(appURL: URL(fileURLWithPath: ra.app), outURL: URL(fileURLWithPath: ra.out),
                        fixturesDir: URL(fileURLWithPath: ra.fixtures), evidence: evidence)
    if env.displays < 2 {
        runner.log("one display: the Multi-monitor gate stays unexecuted")
    }
    runner.runAll()
    runner.save()
    print(ra.out)

default:
    usage()
}
