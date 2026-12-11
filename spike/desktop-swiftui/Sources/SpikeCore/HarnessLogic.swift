import Foundation

/// A latency sample in milliseconds; a failed sample enters the p95 as +inf.
public enum LatencyValue: Codable, Sendable, Equatable, Comparable {
    case ms(Double)
    case failed

    public var numeric: Double {
        switch self {
        case .ms(let v): return v
        case .failed: return .infinity
        }
    }

    public static func < (lhs: LatencyValue, rhs: LatencyValue) -> Bool { lhs.numeric < rhs.numeric }

    public init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if let s = try? c.decode(String.self), s == "+inf" { self = .failed; return }
        self = .ms(try c.decode(Double.self))
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .ms(let v): try c.encode(v)
        case .failed: try c.encode("+inf")
        }
    }
}

public enum Stats {
    /// Nearest-rank percentile: the value at rank ceil(p/100 * n), 1-based.
    /// At n = 5 and p = 95 this is the maximum.
    public static func nearestRank<T: Comparable>(_ values: [T], percentile p: Double) -> T? {
        guard !values.isEmpty, p > 0, p <= 100 else { return nil }
        let sorted = values.sorted()
        let rank = Int((p / 100 * Double(sorted.count)).rounded(.up))
        return sorted[max(1, min(rank, sorted.count)) - 1]
    }
}

/// Fixed schedules from the protocol, as offsets from the load start.
public enum TrialSchedule {
    public static let loadSeconds: Double = 60
    public static let windowStart: Double = 5
    public static let windowEnd: Double = 55

    /// 400 samples, one every 125 ms, from 5 s; the last is at 54.875 s.
    public static let interactionSampleCount = 400
    public static let interactionInterval: Double = 0.125
    public static var interactionOffsets: [Double] {
        (0..<interactionSampleCount).map { windowStart + Double($0) * interactionInterval }
    }

    /// 200 resize requests, one every 150 ms, from 5 s; the last is at 34.85 s.
    public static let resizeCount = 200
    public static let resizeInterval: Double = 0.150
    public static let resizeEnd: Double = 35
    public static var resizeOffsets: [Double] {
        (0..<resizeCount).map { windowStart + Double($0) * resizeInterval }
    }

    /// Terminal for T1 sample i: rotating over the three terminals in order.
    public static func terminal(forSample i: Int) -> Int { i % 3 }

    /// Terminal view sizes in points for the resize storm (each of the three
    /// terminal views is set to this size). Each request differs from the
    /// previous one so every request applies and changes the PTY grid.
    public static func resizeSize(index i: Int) -> (width: Double, height: Double) {
        let widths: [Double] = [600, 680, 560, 720]
        let heights: [Double] = [150, 170, 190, 160, 180]
        return (widths[i % widths.count], heights[i % heights.count])
    }

    public static let idleCPUDelayAfterStartup: Double = 10
    public static let idleCPUWindow: Double = 60
    public static let startupLaunches = 5
    public static let failedSampleDeadlineMs: Double = 1000
    public static let resizeAckDeadlineMs: Double = 1000
}

// MARK: Resize acknowledgement validation

public struct ResizeRequest: Codable, Sendable, Equatable {
    public var resizeId: Int
    public var sentMach: UInt64
    public var width: Double
    public var height: Double
    public init(resizeId: Int, sentMach: UInt64, width: Double, height: Double) {
        self.resizeId = resizeId; self.sentMach = sentMach; self.width = width; self.height = height
    }
}

public struct TerminalSizeAck: Codable, Sendable, Equatable {
    public var cols: Int
    public var rows: Int
    public var winsizeCols: Int
    public var winsizeRows: Int
    public init(cols: Int, rows: Int, winsizeCols: Int, winsizeRows: Int) {
        self.cols = cols; self.rows = rows; self.winsizeCols = winsizeCols; self.winsizeRows = winsizeRows
    }
}

public struct ResizeAck: Codable, Sendable, Equatable {
    public var resizeId: Int
    public var ackMach: UInt64
    public var mainThread: Bool
    public var appliedWidth: Double
    public var appliedHeight: Double
    public var terminals: [TerminalSizeAck]
    public init(resizeId: Int, ackMach: UInt64, mainThread: Bool, appliedWidth: Double, appliedHeight: Double, terminals: [TerminalSizeAck]) {
        self.resizeId = resizeId; self.ackMach = ackMach; self.mainThread = mainThread
        self.appliedWidth = appliedWidth; self.appliedHeight = appliedHeight; self.terminals = terminals
    }
}

public struct ResizeVerdict: Codable, Sendable, Equatable {
    public enum Failure: String, Codable, Sendable { case missing, duplicate, outOfOrder, late, notMainThread, boundsMismatch, winsizeMismatch }
    public var resizeId: Int
    public var latencyMs: Double?
    public var failures: [Failure]
    public var ok: Bool { failures.isEmpty }
}

public enum ResizeValidator {
    /// Applies the protocol's resize rule. `acks` are in arrival order.
    public static func validate(requests: [ResizeRequest], acks: [ResizeAck],
                                deadlineMs: Double = TrialSchedule.resizeAckDeadlineMs,
                                toMs: (UInt64, UInt64) -> Double = MachTime.milliseconds) -> [ResizeVerdict] {
        var byId: [Int: [Int]] = [:] // id -> arrival indexes
        for (i, a) in acks.enumerated() { byId[a.resizeId, default: []].append(i) }
        var lastArrival = -1
        return requests.map { req in
            var failures: [ResizeVerdict.Failure] = []
            guard let arrivals = byId[req.resizeId], let first = arrivals.first else {
                return ResizeVerdict(resizeId: req.resizeId, latencyMs: nil, failures: [.missing])
            }
            if arrivals.count > 1 { failures.append(.duplicate) }
            if first < lastArrival { failures.append(.outOfOrder) }
            lastArrival = max(lastArrival, first)
            let ack = acks[first]
            let latency = toMs(req.sentMach, ack.ackMach)
            if latency > deadlineMs || latency < 0 { failures.append(.late) }
            if !ack.mainThread { failures.append(.notMainThread) }
            if abs(ack.appliedWidth - req.width) > 0.5 || abs(ack.appliedHeight - req.height) > 0.5 {
                failures.append(.boundsMismatch)
            }
            if ack.terminals.isEmpty || ack.terminals.contains(where: { $0.cols != $0.winsizeCols || $0.rows != $0.winsizeRows }) {
                failures.append(.winsizeMismatch)
            }
            return ResizeVerdict(resizeId: req.resizeId, latencyMs: latency, failures: failures)
        }
    }
}

// MARK: Process set for CPU and memory

public struct ProcessRecord: Codable, Sendable, Equatable {
    public var pid: Int32
    public var ppid: Int32
    public var coalitionId: UInt64
    public var executableName: String
    /// Full executable path from `proc_pidpath`; nil when it could not be read.
    public var executablePath: String?
    public init(pid: Int32, ppid: Int32, coalitionId: UInt64, executableName: String, executablePath: String? = nil) {
        self.pid = pid; self.ppid = ppid; self.coalitionId = coalitionId; self.executableName = executableName
        self.executablePath = executablePath
    }
}

public enum ProcessSet {
    /// Every process in the app's resource coalition, excluding PTY fixture
    /// children and their descendants.
    public static func measured(all: [ProcessRecord], appCoalition: UInt64, fixtureExecutable: String) -> [ProcessRecord] {
        let byPid = Dictionary(all.map { ($0.pid, $0) }, uniquingKeysWith: { a, _ in a })
        func excluded(_ p: ProcessRecord) -> Bool {
            var cur: ProcessRecord? = p
            var hops = 0
            while let c = cur, hops < 64 {
                if c.executableName == fixtureExecutable { return true }
                if c.ppid <= 1 || c.ppid == c.pid { return false }
                cur = byPid[c.ppid]
                hops += 1
            }
            return false
        }
        return all.filter { $0.coalitionId == appCoalition && !excluded($0) }.sorted { $0.pid < $1.pid }
    }
}

public enum CPUAccounting {
    /// Percent of one logical CPU over the window from cumulative user+system
    /// CPU in Mach ticks per pid. A pid absent at the start counts from zero.
    public static func percentOfOneCPU(start: [Int32: UInt64], end: [Int32: UInt64], windowNs: UInt64,
                                       ticksToNs: (UInt64) -> UInt64 = MachTime.nanoseconds(fromTicks:)) -> Double {
        guard windowNs > 0 else { return .nan }
        var total: UInt64 = 0
        for (pid, e) in end {
            let s = start[pid] ?? 0
            if e >= s { total += ticksToNs(e - s) }
        }
        return Double(total) / Double(windowNs) * 100
    }
}
