import Darwin
import Foundation
import Testing
@testable import SpikeCore

/// Non-measuring PTY echo smoke test: spawns the fixture child on a raw PTY
/// (outside the app sandbox), sends the paste fixture and checks the echo
/// frame and that no output translation (ONLCR) happened. No timing is taken.
@Suite struct PTYEchoSmokeTests {
    static var fixturePath: String? {
        if let p = ProcessInfo.processInfo.environment["SPIKE_FIXTURE"] { return p }
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let dirs = ["out/Products/Debug", "debug", "out/Products/Release", "release"].map { root.appendingPathComponent(".build/" + $0) }
        for dir in dirs {
            let p = dir.appendingPathComponent("spike-fixture").path
            if FileManager.default.isExecutableFile(atPath: p) { return p }
        }
        return nil
    }

    @Test("raw PTY echo of the decomposed paste fixture", .enabled(if: fixturePath != nil, "run `swift build` first"))
    func echo() throws {
        let pty = try RawPTY.spawn(executable: Self.fixturePath!, arguments: ["--terminal", "1", "--mode", "idle"], cols: 80, rows: 12)
        defer { kill(pty.pid, SIGKILL); var st: Int32 = 0; waitpid(pty.pid, &st, 0); close(pty.master); close(pty.statusFD) }
        #expect(pty.windowSize()! == (80, 12))
        var received: [UInt8] = []
        var scanner = EchoFrameScanner()
        var echoes: [[UInt8]] = []
        var sent = false
        let deadline = Date().addingTimeInterval(5)
        while echoes.isEmpty && Date() < deadline {
            var pfd = pollfd(fd: pty.master, events: Int16(POLLIN), revents: 0)
            if poll(&pfd, 1, 100) > 0 {
                var buf = [UInt8](repeating: 0, count: 4096)
                let n = read(pty.master, &buf, buf.count)
                if n > 0 {
                    received += buf[..<n]
                    echoes += scanner.scan(buf[..<n])
                }
            }
            if !sent, received.contains(0x0A) {
                #expect(pty.write(Fixtures.pasteBytes))
                sent = true
            }
        }
        #expect(echoes == [Fixtures.pasteBytes])
        let banner = Array(received.prefix(while: { $0 != 0x0A }))
        #expect(banner.last == 0x0D)            // explicit CR from the fixture
        #expect(!received.contains([0x0D, 0x0D, 0x0A])) // no ONLCR translation
        #expect(pty.setWindowSize(cols: 100, rows: 30) == 0)
        #expect(pty.windowSize()! == (100, 30))
    }
}
