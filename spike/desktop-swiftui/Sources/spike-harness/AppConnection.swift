import AppKit
import SpikeCore

/// A launched app instance and its control channel.
final class AppConnection: @unchecked Sendable {
    let app: NSRunningApplication
    let pid: pid_t
    let launchMach: UInt64
    private let channel: LineChannel
    private let lock = NSCondition()
    private var replies: [Int: [String: Any]] = [:]
    private(set) var events: [[String: Any]] = []
    private var nextId = 0
    private(set) var closed = false

    enum LaunchError: Error, CustomStringConvertible {
        case open(String), noHello, timeout(String)
        var description: String {
            switch self {
            case .open(let s): return "openApplication failed: \(s)"
            case .noHello: return "app did not connect to the control channel"
            case .timeout(let s): return "timeout waiting for \(s)"
            }
        }
    }

    /// Launches a new instance through LaunchServices
    /// (`NSWorkspace.openApplication`, `createsNewApplicationInstance`).
    /// `launchMach` is taken immediately before the launch call.
    static func launch(appURL: URL, timeout: TimeInterval = 20) throws -> AppConnection {
        let (listenFD, port) = try LineChannel.listen()
        defer { close(listenFD) }
        let config = NSWorkspace.OpenConfiguration()
        config.createsNewApplicationInstance = true
        config.activates = true
        config.addsToRecentItems = false
        config.arguments = ["--control-port", String(port)]
        let done = DispatchSemaphore(value: 0)
        var running: NSRunningApplication?
        var openError: Error?
        let launchMach = MachTime.now()
        NSWorkspace.shared.openApplication(at: appURL, configuration: config) { app, error in
            running = app
            openError = error
            done.signal()
        }
        guard done.wait(timeout: .now() + timeout) == .success else { throw LaunchError.timeout("openApplication") }
        if let openError { throw LaunchError.open("\(openError)") }
        guard let app = running else { throw LaunchError.open("no running application") }
        let channel = try LineChannel.accept(listenFD: listenFD, timeout: timeout)
        let conn = AppConnection(app: app, launchMach: launchMach, channel: channel)
        Thread.detachNewThread { conn.readLoop() }
        _ = try conn.waitEvent(type: "hello", timeout: timeout)
        return conn
    }

    private init(app: NSRunningApplication, launchMach: UInt64, channel: LineChannel) {
        self.app = app
        pid = app.processIdentifier
        self.launchMach = launchMach
        self.channel = channel
    }

    private func readLoop() {
        while let msg = channel.receive() {
            lock.lock()
            if msg["type"] as? String == "reply", let id = msg["replyTo"] as? Int {
                replies[id] = msg
            } else {
                events.append(msg)
            }
            lock.broadcast()
            lock.unlock()
        }
        lock.lock()
        closed = true
        lock.broadcast()
        lock.unlock()
    }

    @discardableResult
    func request(_ cmd: String, _ args: [String: Any] = [:], timeout: TimeInterval = 5) throws -> [String: Any] {
        lock.lock()
        nextId += 1
        let id = nextId
        lock.unlock()
        var msg = args
        msg["cmd"] = cmd
        msg["id"] = id
        channel.send(msg)
        let deadline = Date().addingTimeInterval(timeout)
        lock.lock()
        defer { lock.unlock() }
        while replies[id] == nil {
            if closed || !lock.wait(until: deadline) { throw LaunchError.timeout("reply to \(cmd)") }
        }
        return replies.removeValue(forKey: id)!
    }

    /// Sends without waiting (resize storm: the storm is never slowed).
    func post(_ cmd: String, _ args: [String: Any]) {
        var msg = args
        msg["cmd"] = cmd
        channel.send(msg)
    }

    func waitEvent(type: String, timeout: TimeInterval, where predicate: ([String: Any]) -> Bool = { _ in true }) throws -> [String: Any] {
        let deadline = Date().addingTimeInterval(timeout)
        lock.lock()
        defer { lock.unlock() }
        while true {
            if let e = events.first(where: { $0["type"] as? String == type && predicate($0) }) { return e }
            if closed || !lock.wait(until: deadline) { throw LaunchError.timeout("event \(type)") }
        }
    }

    func eventsSnapshot(type: String) -> [[String: Any]] {
        lock.lock()
        defer { lock.unlock() }
        return events.filter { $0["type"] as? String == type }
    }

    func clearEvents() {
        lock.lock()
        events.removeAll()
        lock.unlock()
    }

    /// Drops only events of one type (keeps e.g. the startup event).
    func clearEvents(type: String) {
        lock.lock()
        events.removeAll { $0["type"] as? String == type }
        lock.unlock()
    }

    func terminate(timeout: TimeInterval = 10) {
        app.terminate()
        let deadline = Date().addingTimeInterval(timeout)
        while !app.isTerminated && Date() < deadline { RunLoop.current.run(until: Date().addingTimeInterval(0.1)) }
        if !app.isTerminated { kill(pid, SIGKILL) }
        channel.close()
    }

    func kill9() {
        kill(pid, SIGKILL)
        channel.close()
    }
}

