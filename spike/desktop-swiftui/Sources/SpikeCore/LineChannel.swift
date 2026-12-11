import Darwin
import Foundation

/// Test-only control channel between harness and app: newline-delimited JSON
/// objects over a loopback TCP connection. The harness (unsandboxed) listens;
/// the sandboxed app connects with `com.apple.security.network.client`, so the
/// harness never has to reach into the app's container.
public final class LineChannel: @unchecked Sendable {
    public let fd: Int32
    private let writeLock = NSLock()
    private var readBuffer: [UInt8] = []

    public init(fd: Int32) {
        self.fd = fd
        var one: Int32 = 1
        setsockopt(fd, IPPROTO_TCP, TCP_NODELAY, &one, socklen_t(MemoryLayout<Int32>.size))
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &one, socklen_t(MemoryLayout<Int32>.size))
    }

    public enum ChannelError: Error { case socket(String, Int32) }

    public static func connect(port: UInt16) throws -> LineChannel {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { throw ChannelError.socket("socket", errno) }
        var addr = loopback(port: port)
        let rc = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                Darwin.connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
        guard rc == 0 else { let e = errno; Darwin.close(fd); throw ChannelError.socket("connect", e) }
        return LineChannel(fd: fd)
    }

    /// Listening socket on 127.0.0.1 with an ephemeral port.
    public static func listen() throws -> (fd: Int32, port: UInt16) {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { throw ChannelError.socket("socket", errno) }
        var addr = loopback(port: 0)
        var rc = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
        guard rc == 0 else { let e = errno; Darwin.close(fd); throw ChannelError.socket("bind", e) }
        rc = Darwin.listen(fd, 4)
        guard rc == 0 else { let e = errno; Darwin.close(fd); throw ChannelError.socket("listen", e) }
        var bound = sockaddr_in()
        var len = socklen_t(MemoryLayout<sockaddr_in>.size)
        _ = withUnsafeMutablePointer(to: &bound) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { getsockname(fd, $0, &len) }
        }
        return (fd, UInt16(bigEndian: bound.sin_port))
    }

    /// Accepts one connection, waiting at most `timeout` seconds.
    public static func accept(listenFD: Int32, timeout: TimeInterval) throws -> LineChannel {
        var pfd = pollfd(fd: listenFD, events: Int16(POLLIN), revents: 0)
        let rc = poll(&pfd, 1, Int32(timeout * 1000))
        guard rc > 0 else { throw ChannelError.socket("accept timeout", ETIMEDOUT) }
        let fd = Darwin.accept(listenFD, nil, nil)
        guard fd >= 0 else { throw ChannelError.socket("accept", errno) }
        return LineChannel(fd: fd)
    }

    private static func loopback(port: UInt16) -> sockaddr_in {
        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = port.bigEndian
        addr.sin_addr.s_addr = inet_addr("127.0.0.1")
        return addr
    }

    public func send(_ object: [String: Any]) {
        guard var data = try? JSONSerialization.data(withJSONObject: object, options: [.sortedKeys]) else { return }
        data.append(0x0A)
        writeLock.lock()
        defer { writeLock.unlock() }
        data.withUnsafeBytes { raw in
            var offset = 0
            while offset < raw.count {
                let n = write(fd, raw.baseAddress! + offset, raw.count - offset)
                if n < 0 { if errno == EINTR { continue }; return }
                offset += n
            }
        }
    }

    /// Blocking read of the next JSON object; nil at EOF or error.
    public func receive() -> [String: Any]? {
        while true {
            if let nl = readBuffer.firstIndex(of: 0x0A) {
                let line = Array(readBuffer[..<nl])
                readBuffer.removeSubrange(...nl)
                if line.isEmpty { continue }
                return (try? JSONSerialization.jsonObject(with: Data(line))) as? [String: Any]
            }
            var chunk = [UInt8](repeating: 0, count: 65_536)
            let n = read(fd, &chunk, chunk.count)
            if n < 0 && errno == EINTR { continue }
            if n <= 0 { return nil }
            readBuffer.append(contentsOf: chunk[..<n])
        }
    }

    public func close() { Darwin.close(fd) }
}
