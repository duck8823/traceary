import Darwin
import Foundation
import Synchronization

/// One process launch: an absolute executable and argv, never a shell.
public struct ProcessRequest: Equatable, Sendable {
    public let executable: String
    public let arguments: [String]
    public let environment: [String: String]
    public let workingDirectory: String
    public let timeout: Duration
    public let maxStdoutBytes: Int
    public let maxStderrBytes: Int

    public init(
        executable: String,
        arguments: [String],
        environment: [String: String],
        workingDirectory: String = "/",
        timeout: Duration,
        maxStdoutBytes: Int,
        maxStderrBytes: Int
    ) {
        self.executable = executable
        self.arguments = arguments
        self.environment = environment
        self.workingDirectory = workingDirectory
        self.timeout = timeout
        self.maxStdoutBytes = maxStdoutBytes
        self.maxStderrBytes = maxStderrBytes
    }
}

public struct ProcessResult: Equatable, Sendable {
    public let exitCode: Int32
    public let stdout: Data
    /// stderr, cut to the stderr bound (the tail is dropped, never the head).
    public let stderr: Data

    public init(exitCode: Int32, stdout: Data, stderr: Data) {
        self.exitCode = exitCode
        self.stdout = stdout
        self.stderr = stderr
    }
}

public enum ProcessRunError: Error, Equatable, Sendable {
    case launchFailed(String)
    case timedOut
    case stdoutLimitExceeded(Int)
    case cancelled
    /// Terminated by a signal the runner did not send.
    case signaled(Int32)
}

/// Launches a process. The adapter depends on this seam so tests can
/// substitute fixtures without spawning anything.
public protocol ProcessRunning: Sendable {
    func run(_ request: ProcessRequest) async throws(ProcessRunError) -> ProcessResult
}

/// Runs a process with a wall-clock timeout, a stdout byte cap and task
/// cancellation. Any bound terminates the child (SIGTERM, then SIGKILL) and
/// returns an error; partial stdout is discarded so a cut JSON document can
/// never be decoded into records.
public struct BoundedProcessRunner: ProcessRunning {
    /// Time between SIGTERM and SIGKILL.
    public var killGrace: Duration

    public init(killGrace: Duration = .milliseconds(500)) {
        self.killGrace = killGrace
    }

    public func run(_ request: ProcessRequest) async throws(ProcessRunError) -> ProcessResult {
        let execution = Execution(request: request, killGrace: killGrace)
        let outcome = await withTaskCancellationHandler {
            await withCheckedContinuation { continuation in
                execution.start(continuation)
            }
        } onCancel: {
            execution.fail(.cancelled)
        }
        return try outcome.get()
    }
}

/// Shared state of one launch. All mutable state is guarded by `state`.
private final class Execution: @unchecked Sendable {
    private struct State {
        var continuation: CheckedContinuation<Result<ProcessResult, ProcessRunError>, Never>?
        var stdout = Data()
        var stderr = Data()
        var stdoutEOF = false
        var stderrEOF = false
        var exitStatus: Int32?
        var exitReason: Process.TerminationReason?
        var failure: ProcessRunError?
        var finished = false
    }

    private let request: ProcessRequest
    private let killGrace: Duration
    private let process = Process()
    private let state = Mutex(State())

    init(request: ProcessRequest, killGrace: Duration) {
        self.request = request
        self.killGrace = killGrace
    }

    func start(_ continuation: CheckedContinuation<Result<ProcessResult, ProcessRunError>, Never>) {
        let preFailure: ProcessRunError? = state.withLock { state in
            guard let failure = state.failure else {
                state.continuation = continuation
                return nil
            }
            state.finished = true
            return failure
        }
        if let preFailure {
            // Cancelled before launch: nothing was started.
            continuation.resume(returning: .failure(preFailure))
            return
        }

        let stdoutPipe = Pipe()
        let stderrPipe = Pipe()
        process.executableURL = URL(fileURLWithPath: request.executable)
        process.arguments = request.arguments
        process.environment = request.environment
        process.currentDirectoryURL = URL(fileURLWithPath: request.workingDirectory, isDirectory: true)
        process.standardInput = FileHandle.nullDevice
        process.standardOutput = stdoutPipe
        process.standardError = stderrPipe
        process.terminationHandler = { [self] process in
            state.withLock { state in
                state.exitStatus = process.terminationStatus
                state.exitReason = process.terminationReason
            }
            completeIfDone()
        }

        do {
            try process.run()
        } catch {
            fail(.launchFailed(error.localizedDescription))
            return
        }
        // Close the parent's copies of the write ends so EOF arrives when the
        // child exits.
        try? stdoutPipe.fileHandleForWriting.close()
        try? stderrPipe.fileHandleForWriting.close()

        read(stdoutPipe.fileHandleForReading, isStdout: true)
        read(stderrPipe.fileHandleForReading, isStdout: false)

        let timeout = request.timeout
        DispatchQueue.global().asyncAfter(deadline: .now() + timeout.timeInterval) { [self] in
            fail(.timedOut)
        }

        // A cancellation that raced with launch is applied now.
        if state.withLock({ $0.failure }) != nil {
            terminate()
        }
    }

    func fail(_ error: ProcessRunError) {
        let shouldTerminate: Bool = state.withLock { state in
            guard !state.finished, state.failure == nil else { return false }
            state.failure = error
            return true
        }
        guard shouldTerminate else { return }
        terminate()
        finish(with: .failure(error))
    }

    private func read(_ handle: FileHandle, isStdout: Bool) {
        let cap = isStdout ? request.maxStdoutBytes : request.maxStderrBytes
        DispatchQueue.global().async { [self] in
            while true {
                let chunk: Data
                do {
                    chunk = try handle.read(upToCount: 64 * 1024) ?? Data()
                } catch {
                    chunk = Data()
                }
                if chunk.isEmpty { break }
                let exceeded: Bool = state.withLock { state in
                    if isStdout {
                        state.stdout.append(chunk)
                        return state.stdout.count > cap
                    }
                    let room = max(0, cap - state.stderr.count)
                    state.stderr.append(chunk.prefix(room))
                    return false
                }
                if exceeded {
                    fail(.stdoutLimitExceeded(cap))
                    break
                }
            }
            try? handle.close()
            state.withLock { state in
                if isStdout { state.stdoutEOF = true } else { state.stderrEOF = true }
            }
            completeIfDone()
        }
    }

    private func completeIfDone() {
        let result: Result<ProcessResult, ProcessRunError>? = state.withLock { state in
            guard !state.finished, state.failure == nil,
                  let status = state.exitStatus, state.stdoutEOF, state.stderrEOF
            else { return nil }
            if state.exitReason == .uncaughtSignal {
                return .failure(.signaled(status))
            }
            return .success(ProcessResult(exitCode: status, stdout: state.stdout, stderr: state.stderr))
        }
        if let result { finish(with: result) }
    }

    private func finish(with result: Result<ProcessResult, ProcessRunError>) {
        let continuation = state.withLock { state -> CheckedContinuation<Result<ProcessResult, ProcessRunError>, Never>? in
            guard !state.finished else { return nil }
            state.finished = true
            defer { state.continuation = nil }
            return state.continuation
        }
        continuation?.resume(returning: result)
    }

    private func terminate() {
        guard process.isRunning else { return }
        let pid = process.processIdentifier
        process.terminate()
        DispatchQueue.global().asyncAfter(deadline: .now() + killGrace.timeInterval) { [process] in
            if process.isRunning { kill(pid, SIGKILL) }
        }
    }
}

extension Duration {
    var timeInterval: TimeInterval {
        let (seconds, attoseconds) = components
        return TimeInterval(seconds) + TimeInterval(attoseconds) / 1e18
    }
}
