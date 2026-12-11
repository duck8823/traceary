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

    @Test("terminates a process that exceeds the timeout")
    func timeout() async {
        let started = ContinuousClock.now
        await #expect(throws: ProcessRunError.timedOut) {
            try await runner.run(request("/bin/sleep", ["30"], timeout: .milliseconds(300)))
        }
        #expect(ContinuousClock.now - started < .seconds(5))
    }

    @Test("terminates a process that exceeds the stdout byte cap and discards partial output")
    func stdoutCap() async {
        await #expect(throws: ProcessRunError.stdoutLimitExceeded(4096)) {
            try await runner.run(request("/usr/bin/yes", maxStdout: 4096))
        }
    }

    @Test("bounds stderr without failing the run")
    func stderrCap() async throws {
        let paths = (0..<300).map { "/nonexistent-traceary-fixture-\($0)" }
        let result = try await runner.run(request("/bin/ls", paths, maxStderr: 128))
        #expect(result.exitCode != 0)
        #expect(result.stderr.count == 128)
    }

    @Test("cancelling the task terminates the process")
    func cancellation() async {
        let runner = self.runner
        let task = Task {
            try await runner.run(request("/bin/sleep", ["30"], timeout: .seconds(30)))
        }
        try? await Task.sleep(for: .milliseconds(200))
        let started = ContinuousClock.now
        task.cancel()
        let result = await task.result
        #expect(ContinuousClock.now - started < .seconds(5))
        #expect(throws: ProcessRunError.cancelled) { try result.get() }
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
