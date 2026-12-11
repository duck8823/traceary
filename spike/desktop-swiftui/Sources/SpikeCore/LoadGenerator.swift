import CryptoKit
import Foundation

/// Deterministic terminal load: printable ASCII lines terminated by explicit
/// CR LF (the PTY is raw, so nothing translates LF). The stream depends only on
/// the terminal index, so the generator script and the fixture child produce
/// identical bytes.
public struct LoadGenerator: Sendable {
    public static let bytesPerSecond = 1_048_576
    public static let durationSeconds = 60
    public static let totalBytes = bytesPerSecond * durationSeconds
    /// Chunks per second the fixture child writes on an absolute schedule.
    public static let chunksPerSecond = 64
    public static let chunkBytes = bytesPerSecond / chunksPerSecond
    static let lineWidth = 78 // + CR LF = 80 bytes per line

    private var state: UInt64
    private var line: [UInt8] = []
    private var lineIndex = 0
    private var position = 0

    public init(terminal: Int) {
        state = 0x5452_4143_4541_5259 &+ UInt64(terminal) &* 0x9E37_79B9_7F4A_7C15
    }

    private mutating func nextRandom() -> UInt64 {
        state &+= 0x9E37_79B9_7F4A_7C15
        var z = state
        z = (z ^ (z >> 30)) &* 0xBF58_476D_1CE4_E5B9
        z = (z ^ (z >> 27)) &* 0x94D0_49BB_1331_11EB
        return z ^ (z >> 31)
    }

    private mutating func makeLine() {
        var bytes: [UInt8] = []
        bytes.reserveCapacity(Self.lineWidth + 2)
        let prefix = Array(String(format: "%08d ", lineIndex % 100_000_000).utf8)
        bytes.append(contentsOf: prefix)
        while bytes.count < Self.lineWidth {
            let r = nextRandom()
            for shift in stride(from: 0, to: 64, by: 8) where bytes.count < Self.lineWidth {
                // printable ASCII 0x21...0x7E, no escape bytes
                bytes.append(UInt8(0x21 + Int((r >> UInt64(shift)) & 0xFF) % 94))
            }
        }
        bytes.append(0x0D)
        bytes.append(0x0A)
        line = bytes
        lineIndex += 1
        position = 0
    }

    /// Next `count` bytes of the stream.
    public mutating func next(_ count: Int) -> [UInt8] {
        var out: [UInt8] = []
        out.reserveCapacity(count)
        while out.count < count {
            if position >= line.count { makeLine() }
            let take = min(count - out.count, line.count - position)
            out.append(contentsOf: line[position..<(position + take)])
            position += take
        }
        return out
    }

    /// SHA-256 of the first `totalBytes` bytes for a terminal.
    public static func streamDigest(terminal: Int, totalBytes: Int = LoadGenerator.totalBytes) -> String {
        var gen = LoadGenerator(terminal: terminal)
        var hasher = SHA256()
        var remaining = totalBytes
        while remaining > 0 {
            let n = min(remaining, chunkBytes)
            hasher.update(data: gen.next(n))
            remaining -= n
        }
        return hasher.finalize().hexString
    }
}

public extension Sequence where Element == UInt8 {
    var hexString: String { map { String(format: "%02x", $0) }.joined() }
}

public extension Digest {
    var hexString: String { Array(self).hexString }
}

public func sha256Hex(_ bytes: some DataProtocol) -> String {
    SHA256.hash(data: bytes).hexString
}

public func bytes(fromHex hex: some StringProtocol) -> [UInt8]? {
    let chars = Array(hex.utf8)
    guard chars.count % 2 == 0 else { return nil }
    var out: [UInt8] = []
    out.reserveCapacity(chars.count / 2)
    var i = 0
    while i < chars.count {
        guard let hi = hexNibble(chars[i]), let lo = hexNibble(chars[i + 1]) else { return nil }
        out.append(hi << 4 | lo)
        i += 2
    }
    return out
}

private func hexNibble(_ c: UInt8) -> UInt8? {
    switch c {
    case 0x30...0x39: return c - 0x30
    case 0x61...0x66: return c - 0x61 + 10
    case 0x41...0x46: return c - 0x41 + 10
    default: return nil
    }
}
