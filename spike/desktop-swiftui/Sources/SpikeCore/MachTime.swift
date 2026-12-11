import Darwin

/// `mach_absolute_time` and its `mach_timebase_info` conversion. Every time in
/// the protocol uses this clock.
public enum MachTime {
    public static func now() -> UInt64 { mach_absolute_time() }

    public static let timebase: (numer: UInt32, denom: UInt32) = {
        var info = mach_timebase_info_data_t()
        mach_timebase_info(&info)
        return (info.numer, info.denom)
    }()

    public static func nanoseconds(fromTicks ticks: UInt64) -> UInt64 {
        nanoseconds(fromTicks: ticks, numer: timebase.numer, denom: timebase.denom)
    }

    public static func nanoseconds(fromTicks ticks: UInt64, numer: UInt32, denom: UInt32) -> UInt64 {
        let (high, low) = ticks.multipliedFullWidth(by: UInt64(numer))
        let (q, _) = UInt64(denom).dividingFullWidth((high, low))
        return q
    }

    public static func ticks(fromNanoseconds ns: UInt64) -> UInt64 {
        let (high, low) = ns.multipliedFullWidth(by: UInt64(timebase.denom))
        let (q, _) = UInt64(timebase.numer).dividingFullWidth((high, low))
        return q
    }

    /// Signed difference `later - earlier` in milliseconds.
    public static func milliseconds(from earlier: UInt64, to later: UInt64) -> Double {
        if later >= earlier {
            return Double(nanoseconds(fromTicks: later - earlier)) / 1_000_000
        }
        return -Double(nanoseconds(fromTicks: earlier - later)) / 1_000_000
    }
}
