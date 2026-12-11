import Foundation

/// Per-terminal in-flight byte accounting with blocking backpressure: bytes are
/// in flight from the PTY read until the renderer has consumed them. The
/// reader acquires before it hands a chunk on and stops reading while the cap
/// would be exceeded, so the kernel PTY buffer fills and the writer blocks.
public final class InFlightGate: @unchecked Sendable {
    public static let defaultCap = 2 * 1024 * 1024

    public let cap: Int
    private let condition = NSCondition()
    private var inFlight = 0
    private var maxInFlight = 0
    private var waits = 0
    private var closed = false

    public init(cap: Int = InFlightGate.defaultCap) {
        precondition(cap > 0)
        self.cap = cap
    }

    /// Blocks until `count` bytes fit under the cap. A chunk larger than the
    /// cap is never produced by the reader (its read size is below the cap).
    /// Returns false when the gate was closed.
    @discardableResult
    public func acquire(_ count: Int) -> Bool {
        precondition(count <= cap, "chunk larger than in-flight cap")
        condition.lock()
        defer { condition.unlock() }
        var waited = false
        while !closed && inFlight + count > cap {
            waited = true
            condition.wait()
        }
        if waited { waits += 1 }
        if closed { return false }
        inFlight += count
        maxInFlight = max(maxInFlight, inFlight)
        return true
    }

    public func release(_ count: Int) {
        condition.lock()
        inFlight -= count
        precondition(inFlight >= 0)
        condition.broadcast()
        condition.unlock()
    }

    public func close() {
        condition.lock()
        closed = true
        condition.broadcast()
        condition.unlock()
    }

    public struct Snapshot: Codable, Sendable, Equatable {
        public var inFlight: Int
        public var maxInFlight: Int
        public var backpressureWaits: Int
        public var cap: Int
    }

    public func snapshot() -> Snapshot {
        condition.lock()
        defer { condition.unlock() }
        return Snapshot(inFlight: inFlight, maxInFlight: maxInFlight, backpressureWaits: waits, cap: cap)
    }
}
