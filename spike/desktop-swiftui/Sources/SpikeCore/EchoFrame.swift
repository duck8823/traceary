/// The fixture child echoes every input read from the raw PTY as
/// `ESC ] 7770 ; e ; <hex of the bytes it read> BEL` followed by the raw bytes.
/// The OSC is an unknown private sequence to the terminal renderer (not shown);
/// the raw bytes that follow are the visible echo. The app scans the delivered
/// stream for the frame to match echoes to injected input.
public enum EchoFrame {
    public static let prefix: [UInt8] = Array("\u{1B}]7770;e;".utf8)
    public static let terminator: UInt8 = 0x07

    public static func encode(_ input: [UInt8]) -> [UInt8] {
        prefix + Array(input.hexString.utf8) + [terminator] + input
    }
}

/// Incremental scanner; frames may be split across reads.
public struct EchoFrameScanner: Sendable {
    private var matched = 0 // bytes of `prefix` matched so far
    private var hex: [UInt8] = []
    private var inPayload = false
    static let maxHexBytes = 1 << 16

    public init() {}

    /// Returns the decoded echoed inputs whose frame completed in `chunk`.
    public mutating func scan(_ chunk: some Sequence<UInt8>) -> [[UInt8]] {
        var found: [[UInt8]] = []
        for b in chunk {
            if inPayload {
                if b == EchoFrame.terminator {
                    found.append(bytes(fromHex: String(decoding: hex, as: UTF8.self)) ?? [])
                    reset()
                } else if hex.count < Self.maxHexBytes {
                    hex.append(b)
                } else {
                    reset()
                }
                continue
            }
            if b == EchoFrame.prefix[matched] {
                matched += 1
                if matched == EchoFrame.prefix.count {
                    inPayload = true
                    hex.removeAll(keepingCapacity: true)
                }
            } else {
                matched = (b == EchoFrame.prefix[0]) ? 1 : 0
            }
        }
        return found
    }

    private mutating func reset() {
        matched = 0
        inPayload = false
        hex.removeAll(keepingCapacity: true)
    }
}

/// FIFO matcher between bytes sent to the PTY for injected input samples and
/// bytes the fixture reports it read. Input reads may coalesce or split.
public struct EchoMatcher<ID: Sendable & Equatable>: Sendable {
    public struct Pending: Sendable {
        public let id: ID
        public let expected: [UInt8]
    }

    public enum Outcome: Sendable, Equatable {
        case matched(ID)
        case mismatched(ID, echoed: [UInt8])
    }

    private var pending: [Pending] = []
    private var buffer: [UInt8] = []

    public init() {}

    public var pendingCount: Int { pending.count }

    public mutating func expect(id: ID, bytes: [UInt8]) {
        pending.append(Pending(id: id, expected: bytes))
    }

    public mutating func consume(echoed: [UInt8]) -> [Outcome] {
        buffer.append(contentsOf: echoed)
        var out: [Outcome] = []
        while let first = pending.first, buffer.count >= first.expected.count {
            let got = Array(buffer.prefix(first.expected.count))
            buffer.removeFirst(first.expected.count)
            pending.removeFirst()
            out.append(got == first.expected ? .matched(first.id) : .mismatched(first.id, echoed: got))
        }
        if pending.isEmpty { buffer.removeAll() } // echo of input that was not a sample
        return out
    }
}
