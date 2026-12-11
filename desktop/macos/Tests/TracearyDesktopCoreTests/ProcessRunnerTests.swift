import Foundation
import Testing
@testable import TracearyDesktopCore

/// Real subprocesses from the base system, launched directly (no shell), to
/// exercise the bounds of ``BoundedProcessRunner``.
@Suite("Bounded process runner")
struct ProcessRunnerTests {
    let runner = BoundedProcessRunner(killGrace: .milliseconds(200))

    func request(
        _ executable: String,
        _ arguments: [String] = [],
        environment: [String: String] = [:],
        timeout: Duration = .seconds(5),
        maxStdout: Int = 1024 * 1024,
        maxStderr: Int = 64 * 1024
    ) -> ProcessRequest {
        ProcessRequest(
            executable: executable,
            arguments: arguments,
            environment: environment,
            timeout: timeout,
            maxStdoutBytes: maxStdout,
            maxStderrBytes: maxStderr
        )
    }

    /// A temp `/bin/sh` script that records its PID, then `exec`s into
    /// `command` (same PID). `prelude` runs first, e.g. `trap '' TERM`; an
    /// ignored signal stays ignored across `exec`.
    struct ChildScript {
        let directory: URL
        let path: String
        let pidFile: String

        init(prelude: String = "", command: String) throws {
            directory = FileManager.default.temporaryDirectory
                .appendingPathComponent("traceary-runner-\(UUID().uuidString)", isDirectory: true)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            path = directory.appendingPathComponent("child.sh").path
            pidFile = directory.appendingPathComponent("pid").path
            let body = "#!/bin/sh\n\(prelude)\necho $$ > '\(pidFile)'\nexec \(command)\n"
            try body.write(toFile: path, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: path)
        }

        /// The child's PID, once it has written it.
        func pid(within limit: Duration = .seconds(3)) async -> pid_t? {
            let deadline = ContinuousClock.now + limit
            while ContinuousClock.now < deadline {
                if let text = try? String(contentsOfFile: pidFile, encoding: .utf8),
                   let pid = pid_t(text.trimmingCharacters(in: .whitespacesAndNewlines)) {
                    return pid
                }
                try? await Task.sleep(for: .milliseconds(10))
            }
            return nil
        }

        func remove() { try? FileManager.default.removeItem(at: directory) }
    }

    static func isAlive(_ pid: pid_t) -> Bool {
        kill(pid, 0) == 0 || errno != ESRCH
    }

    /// Polls until the process is gone (and reaped) or the limit passes.
    static func exited(_ pid: pid_t, within limit: Duration) async -> Bool {
        let deadline = ContinuousClock.now + limit
        while ContinuousClock.now < deadline {
            if !isAlive(pid) { return true }
            try? await Task.sleep(for: .milliseconds(10))
        }
        return !isAlive(pid)
    }

    @Test("captures stdout and the exit status")
    func success() async throws {
        let result = try await runner.run(request("/bin/echo", ["こんにちは", "traceary"]))
        #expect(result.exitCode == 0)
        #expect(String(decoding: result.stdout, as: UTF8.self) == "こんにちは traceary\n")
    }

    @Test("reports a non-zero exit with stderr")
    func failure() async throws {
        let result = try await runner.run(request("/bin/ls", ["/nonexistent-traceary-fixture-path"]))
        #expect(result.exitCode != 0)
        #expect(!result.stderr.isEmpty)
    }

    @Test("passes only the given environment")
    func environmentIsolation() async throws {
        let result = try await runner.run(request("/usr/bin/env", environment: ["TRACEARY_LANG": "en"]))
        #expect(String(decoding: result.stdout, as: UTF8.self) == "TRACEARY_LANG=en\n")
    }

    @Test("terminates a process that exceeds the timeout, and the process exits")
    func timeout() async throws {
        let child = try ChildScript(command: "/bin/sleep 30")
        defer { child.remove() }
        let started = ContinuousClock.now
        await #expect(throws: ProcessRunError.timedOut) {
            try await runner.run(request(child.path, timeout: .milliseconds(300)))
        }
        #expect(ContinuousClock.now - started < .seconds(5))
        let pid = try #require(await child.pid())
        #expect(await Self.exited(pid, within: .seconds(3)), "the timed-out child must exit")
    }

    @Test("a child that ignores SIGTERM is killed with SIGKILL after the grace period")
    func sigkillEscalation() async throws {
        let child = try ChildScript(prelude: "trap '' TERM", command: "/bin/sleep 30")
        defer { child.remove() }
        await #expect(throws: ProcessRunError.timedOut) {
            try await runner.run(request(child.path, timeout: .milliseconds(300)))
        }
        let pid = try #require(await child.pid())
        // SIGTERM was sent at the timeout and ignored; SIGKILL follows after
        // the 200 ms grace period.
        #expect(Self.isAlive(pid), "SIGTERM alone must not stop this child")
        #expect(await Self.exited(pid, within: .seconds(3)), "SIGKILL must stop the child")
    }

    @Test("terminates a process that exceeds the stdout byte cap and discards partial output")
    func stdoutCap() async throws {
        let child = try ChildScript(command: "/usr/bin/yes")
        defer { child.remove() }
        await #expect(throws: ProcessRunError.stdoutLimitExceeded(4096)) {
            try await runner.run(request(child.path, maxStdout: 4096))
        }
        let pid = try #require(await child.pid())
        #expect(await Self.exited(pid, within: .seconds(3)), "the capped child must exit")
    }

    @Test("bounds stderr without failing the run")
    func stderrCap() async throws {
        let paths = (0..<300).map { "/nonexistent-traceary-fixture-\($0)" }
        let result = try await runner.run(request("/bin/ls", paths, maxStderr: 128))
        #expect(result.exitCode != 0)
        #expect(result.stderr.count == 128)
    }

    @Test("cancelling the task terminates the process, and the process exits")
    func cancellation() async throws {
        let child = try ChildScript(command: "/bin/sleep 30")
        defer { child.remove() }
        let runner = self.runner
        let path = child.path
        let task = Task {
            try await runner.run(request(path, timeout: .seconds(30)))
        }
        let pid = try #require(await child.pid())
        #expect(Self.isAlive(pid))
        let started = ContinuousClock.now
        task.cancel()
        let result = await task.result
        #expect(ContinuousClock.now - started < .seconds(5))
        #expect(throws: ProcessRunError.cancelled) { try result.get() }
        #expect(await Self.exited(pid, within: .seconds(3)), "the cancelled child must exit")
    }

    @Test("a cancelled task never launches")
    func cancelledBeforeLaunch() async {
        let runner = self.runner
        let task = Task {
            withUnsafeCurrentTask { $0?.cancel() }
            return try await runner.run(request("/bin/sleep", ["30"], timeout: .seconds(30)))
        }
        let result = await task.result
        #expect(throws: ProcessRunError.cancelled) { try result.get() }
    }

    @Test("a missing executable is a launch failure")
    func launchFailure() async {
        await #expect {
            try await runner.run(request("/nonexistent/traceary"))
        } throws: { error in
            guard case .launchFailed = error as? ProcessRunError else { return false }
            return true
        }
    }
}
