import AppKit
import SpikeCore

/// Test-only control channel. Exists only when the harness launched the app
/// with `--control-port N`; a normal launch has no channel and no test
/// commands. Commands run on the main thread; replies carry `replyTo`.
final class ControlClient: @unchecked Sendable {
    nonisolated(unsafe) static var shared: ControlClient?
    private let channel: LineChannel

    private init(channel: LineChannel) { self.channel = channel }

    static func startIfRequested() {
        let args = CommandLine.arguments
        guard let i = args.firstIndex(of: "--control-port"), i + 1 < args.count, let port = UInt16(args[i + 1]) else { return }
        do {
            let client = ControlClient(channel: try LineChannel.connect(port: port))
            shared = client
            client.send(["type": "hello", "pid": Int(getpid()), "bundlePath": Bundle.main.bundlePath])
            Thread.detachNewThread { client.readLoop() }
        } catch {
            NSLog("spike: control channel connect failed: \(error)")
        }
    }

    func send(_ object: [String: Any]) { channel.send(object) }

    private func readLoop() {
        while let msg = channel.receive() {
            DispatchQueue.main.async { [weak self] in
                MainActor.assumeIsolated {
                    SpikeModel.shared.handle(command: msg) { [weak self] reply in
                        var r = reply
                        r["type"] = "reply"
                        r["replyTo"] = msg["id"] ?? NSNull()
                        self?.send(r)
                    }
                }
            }
        }
    }
}
