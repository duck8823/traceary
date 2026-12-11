// Bundled PTY fixture child. Runs on the slave side of a raw PTY.
//
//   spike-fixture --terminal N --mode idle|load|tui|osc52 [--seconds 60]
//
// Every mode echoes each input read as an EchoFrame (OSC 7770 + raw bytes).
// `load` writes the deterministic 1 MiB/s stream on an absolute schedule.
// A JSON status line goes to fd 3 when the load ends and on SIGTERM/EOF.
import CryptoKit
import Darwin
import Foundation
import SpikeCore

var terminal = 0
var mode = "idle"
var seconds = LoadGenerator.durationSeconds
var args = CommandLine.arguments.dropFirst().makeIterator()
while let a = args.next() {
    switch a {
    case "--terminal": terminal = Int(args.next() ?? "0") ?? 0
    case "--mode": mode = args.next() ?? "idle"
    case "--seconds": seconds = Int(args.next() ?? "60") ?? 60
    default: break
    }
}

_ = ioctl(0, TIOCSCTTY, 0)
signal(SIGPIPE, SIG_IGN)
signal(SIGWINCH, SIG_IGN)

var hasher = SHA256()
var sentBytes = 0
var loadBytes = 0
var echoCount = 0
var receivedInput: [UInt8] = []

func writeOut(_ bytes: [UInt8]) {
    hasher.update(data: bytes)
    sentBytes += bytes.count
    var offset = 0
    while offset < bytes.count {
        let n = bytes[offset...].withUnsafeBytes { write(1, $0.baseAddress, $0.count) }
        if n < 0 { if errno == EINTR || errno == EAGAIN { continue }; exit(2) }
        offset += n
    }
}

func status(_ event: String) {
    let digest = hasher // copy; finalize a copy so hashing can continue
    let obj: [String: Any] = [
        "event": event, "terminal": terminal, "mode": mode,
        "sentBytes": sentBytes, "sentSHA256": digest.finalize().hexString,
        "loadBytes": loadBytes, "echoCount": echoCount,
        "receivedInputHex": Array(receivedInput.suffix(4096)).hexString,
    ]
    if var data = try? JSONSerialization.data(withJSONObject: obj, options: [.sortedKeys]) {
        data.append(0x0A)
        data.withUnsafeBytes { _ = write(3, $0.baseAddress, $0.count) }
    }
}

let io = DispatchQueue(label: "fixture.io")
let termSource = DispatchSource.makeSignalSource(signal: SIGTERM, queue: io)
signal(SIGTERM, SIG_IGN)

/// Reads available input without blocking longer than `timeoutMs`.
/// Returns false at EOF.
func pumpInput(timeoutMs: Int32) -> Bool {
    var pfd = pollfd(fd: 0, events: Int16(POLLIN), revents: 0)
    let rc = poll(&pfd, 1, timeoutMs)
    if rc <= 0 { return true }
    if pfd.revents & Int16(POLLHUP | POLLERR | POLLNVAL) != 0 && pfd.revents & Int16(POLLIN) == 0 { return false }
    var buf = [UInt8](repeating: 0, count: 4096)
    let n = read(0, &buf, buf.count)
    if n <= 0 { return n < 0 && errno == EINTR }
    let input = Array(buf[..<n])
    receivedInput.append(contentsOf: input)
    echoCount += 1
    writeOut(EchoFrame.encode(input))
    return true
}

func banner() {
    writeOut(Array("traceary spike fixture \(terminal + 1) [\(mode)] raw pty\r\n".utf8))
}

switch mode {
case "tui":
    writeOut(Fixtures.tuiBytes)
case "osc52":
    banner()
    writeOut(Fixtures.osc52Bytes)
    writeOut(Array("osc52 probe sent\r\n".utf8))
case "load":
    var gen = LoadGenerator(terminal: terminal)
    let total = LoadGenerator.bytesPerSecond * seconds
    let chunkNs = UInt64(1_000_000_000 / LoadGenerator.chunksPerSecond)
    let start = MachTime.now()
    var chunkIndex: UInt64 = 0
    while loadBytes < total {
        let due = start + MachTime.ticks(fromNanoseconds: chunkIndex * chunkNs)
        let now = MachTime.now()
        if now < due {
            let waitMs = Int32(max(0, min(50, Double(MachTime.nanoseconds(fromTicks: due - now)) / 1_000_000)))
            if !pumpInput(timeoutMs: waitMs) { status("eof"); exit(0) }
            continue
        }
        // Absolute schedule: a late chunk is written as soon as possible
        // (blocked by PTY backpressure), never skipped.
        let n = min(LoadGenerator.chunkBytes, total - loadBytes)
        writeOut(gen.next(n))
        loadBytes += n
        chunkIndex += 1
        if !pumpInput(timeoutMs: 0) { status("eof"); exit(0) }
    }
    status("loadComplete")
default:
    banner()
}

// Idle: echo until EOF or SIGTERM.
termSource.setEventHandler { status("sigterm"); exit(0) }
termSource.resume()
func idleLoop() {
    io.async {
        if pumpInput(timeoutMs: 200) { idleLoop() } else { status("eof"); exit(0) }
    }
}
idleLoop()
dispatchMain()
