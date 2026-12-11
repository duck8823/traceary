import Darwin
import Foundation
import SpikeCore

/// Process enumeration, coalition IDs and `proc_pid_rusage` readings.
enum ProcessProbe {
    /// `PROC_PIDCOALITIONINFO` and `struct proc_pidcoalitioninfo` are not in
    /// the public macOS SDK headers (they are in XNU's `sys/proc_info.h` under
    /// PRIVATE). The flavor value and layout are taken from XNU open source:
    /// `coalition_id[COALITION_NUM_TYPES]` with type 0 = resource coalition.
    static let procPidCoalitionInfo: Int32 = 20
    struct CoalitionInfo { var ids: (UInt64, UInt64) = (0, 0); var r1: UInt64 = 0; var r2: UInt64 = 0; var r3: UInt64 = 0 }

    static func resourceCoalition(pid: pid_t) -> UInt64? {
        var info = CoalitionInfo()
        let size = Int32(MemoryLayout<CoalitionInfo>.size)
        let n = proc_pidinfo(pid, procPidCoalitionInfo, 0, &info, size)
        return n == size ? info.ids.0 : nil
    }

    static func allPids() -> [pid_t] {
        let count = proc_listallpids(nil, 0)
        guard count > 0 else { return [] }
        var pids = [pid_t](repeating: 0, count: Int(count) + 64)
        let n = proc_listallpids(&pids, Int32(pids.count * MemoryLayout<pid_t>.size))
        return Array(pids.prefix(Int(max(0, n))))
    }

    static func record(pid: pid_t) -> ProcessRecord? {
        var bsd = proc_bsdinfo()
        let size = Int32(MemoryLayout<proc_bsdinfo>.size)
        guard proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &bsd, size) == size else { return nil }
        guard let coalition = resourceCoalition(pid: pid) else { return nil }
        var pathBuf = [CChar](repeating: 0, count: Int(MAXPATHLEN) * 4)
        var path: String?
        if proc_pidpath(pid, &pathBuf, UInt32(pathBuf.count)) > 0 { path = String(cString: pathBuf) }
        let name = path.map { URL(fileURLWithPath: $0).lastPathComponent }
            ?? withUnsafeBytes(of: bsd.pbi_comm) { String(decoding: $0.prefix(while: { $0 != 0 }), as: UTF8.self) }
        return ProcessRecord(pid: pid, ppid: pid_t(bsd.pbi_ppid), coalitionId: coalition, executableName: name, executablePath: path)
    }

    /// Members of a coalition right now (fixture children included).
    static func members(coalition: UInt64) -> [ProcessRecord] {
        allPids().compactMap(record(pid:)).filter { $0.coalitionId == coalition }
    }

    /// Amendment 1 item 3: coalition ID and every member with its path.
    static func snapshot(_ phase: CoalitionSnapshot.Phase, appPid: pid_t) -> CoalitionSnapshot {
        let mach = MachTime.now()
        let id = resourceCoalition(pid: appPid)
        let all = id.map { members(coalition: $0) } ?? []
        return CoalitionSnapshot.make(phase: phase, mach: mach, coalitionId: id, appPid: appPid, enumerated: all)
    }

    struct Usage { var cpuTicks: UInt64; var footprint: UInt64 }

    /// Cumulative user+system CPU (Mach time units on Apple silicon) and
    /// `ri_phys_footprint`.
    static func usage(pid: pid_t) -> Usage? {
        var info = rusage_info_v6()
        let rc = withUnsafeMutablePointer(to: &info) {
            $0.withMemoryRebound(to: rusage_info_t?.self, capacity: 1) { proc_pid_rusage(pid, RUSAGE_INFO_V6, $0) }
        }
        guard rc == 0 else { return nil }
        return Usage(cpuTicks: info.ri_user_time + info.ri_system_time, footprint: info.ri_phys_footprint)
    }
}
