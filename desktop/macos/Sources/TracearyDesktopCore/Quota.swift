import Foundation

// Quota snapshots read from `traceary report quota --json`.
//
// The Desktop only reads what the CLI already stored from host-owned
// sources (Claude Code and Antigravity statusline capture, Codex
// app-server). It never launches a host CLI and never infers a value: a
// window the host did not report is not shown, and a value the host did not
// report is shown as not reported.

/// A window's kind exactly as the CLI reported it. Hosts report different
/// windows, so the kind is shown per row and never assumed to be weekly.
public enum QuotaWindowKind: Equatable, Sendable {
    case weekly
    case fiveHour
    /// The host does not document the window length (Antigravity buckets).
    case unclassified
    /// A kind this Desktop does not know yet (a newer CLI).
    case other(String)
    case missing

    public static func from(_ raw: String?) -> QuotaWindowKind {
        switch raw {
        case nil, "": .missing
        case "weekly": .weekly
        case "five_hour": .fiveHour
        case "unclassified": .unclassified
        case let value?: .other(value)
        }
    }
}

/// The read-time status the CLI evaluated for one window.
public enum QuotaReportedStatus: Equatable, Sendable {
    case current
    case stale
    case partial
    case disabled
    case other(String)
    case missing

    public static func from(_ raw: String?) -> QuotaReportedStatus {
        switch raw {
        case nil, "": .missing
        case "current": .current
        case "stale": .stale
        case "partial": .partial
        case "disabled": .disabled
        case let value?: .other(value)
        }
    }
}

/// One stored host window snapshot.
public struct QuotaWindowRecord: Equatable, Sendable {
    public let host: String
    public let bucket: String
    public let windowKind: QuotaWindowKind
    public let status: QuotaReportedStatus
    /// `null` in the contract when the host did not report a percentage.
    public let remainingPercent: Reported<Double>
    /// `null` in the contract when the host did not report a reset time.
    public let resetsAt: Timestamp
    public let capturedAt: Timestamp
    public let source: TextValue

    public init(
        host: String,
        bucket: String,
        windowKind: QuotaWindowKind,
        status: QuotaReportedStatus,
        remainingPercent: Reported<Double> = .missing,
        resetsAt: Timestamp = .missing,
        capturedAt: Timestamp = .missing,
        source: TextValue = .missing
    ) {
        self.host = host
        self.bucket = bucket
        self.windowKind = windowKind
        self.status = status
        self.remainingPercent = remainingPercent
        self.resetsAt = resetsAt
        self.capturedAt = capturedAt
        self.source = source
    }
}

/// One host's entry. A host without windows is still listed, so one host
/// failing or never captured does not hide the others.
public struct QuotaHostRecord: Equatable, Sendable {
    public let host: String
    public let status: TextValue
    /// Body-free classification of an explicit refresh failure.
    public let refreshError: TextValue
    /// The bucket of the CLI's binding window, when one is current.
    public let bindingBucket: String?
    public let windows: [QuotaWindowRecord]

    public init(host: String, status: TextValue, refreshError: TextValue = .missing, bindingBucket: String? = nil, windows: [QuotaWindowRecord]) {
        self.host = host
        self.status = status
        self.refreshError = refreshError
        self.bindingBucket = bindingBucket
        self.windows = windows
    }
}

/// The whole read.
public struct QuotaReport: Equatable, Sendable {
    public let generatedAt: Timestamp
    public let staleAfterSeconds: Reported<Int>
    public let hosts: [QuotaHostRecord]

    public init(generatedAt: Timestamp, staleAfterSeconds: Reported<Int>, hosts: [QuotaHostRecord]) {
        self.generatedAt = generatedAt
        self.staleAfterSeconds = staleAfterSeconds
        self.hosts = hosts
    }

    /// One list row per stored window, plus one row for each host that has
    /// none. Within a host the weekly window comes first, then the 5-hour
    /// window (its own row), then unclassified ones. Antigravity buckets stay
    /// separate rows (Gemini first, then the Claude/GPT shared bucket);
    /// nothing is summed across hosts or buckets.
    public var rows: [QuotaRow] {
        hosts.flatMap { host -> [QuotaRow] in
            if host.windows.isEmpty {
                return [QuotaRow(host: host, content: .notCaptured, report: self)]
            }
            let ordered = host.windows.enumerated().sorted { lhs, rhs in
                let a = (QuotaLabel.familyOrder(host: host.host, bucket: lhs.element.bucket), QuotaLabel.windowOrder(lhs.element.windowKind))
                let b = (QuotaLabel.familyOrder(host: host.host, bucket: rhs.element.bucket), QuotaLabel.windowOrder(rhs.element.windowKind))
                return a != b ? a < b : lhs.offset < rhs.offset
            }
            return ordered.map { _, window in
                QuotaRow(host: host, content: .window(window, isBinding: host.bindingBucket == window.bucket), report: self)
            }
        }
    }
}

/// One row of the Quota list: a stored window, or a host with none.
public struct QuotaRow: Identifiable, Equatable, Sendable {
    public enum Content: Equatable, Sendable {
        case window(QuotaWindowRecord, isBinding: Bool)
        case notCaptured
    }

    public let host: String
    public let hostStatus: TextValue
    public let refreshError: TextValue
    public let content: Content
    public let generatedAt: Timestamp
    public let staleAfterSeconds: Reported<Int>

    public init(host: QuotaHostRecord, content: Content, report: QuotaReport) {
        self.host = host.host
        self.hostStatus = host.status
        self.refreshError = host.refreshError
        self.content = content
        self.generatedAt = report.generatedAt
        self.staleAfterSeconds = report.staleAfterSeconds
    }

    public var id: String {
        switch content {
        case let .window(window, _): "\(host)/\(window.bucket)"
        case .notCaptured: "\(host)"
        }
    }

    public var window: QuotaWindowRecord? {
        if case let .window(window, _) = content { return window }
        return nil
    }

    public var label: QuotaLabel { QuotaLabel(host: host, bucket: window?.bucket) }

    /// Whether the row is the host's binding window. Antigravity buckets
    /// are separate pools (Gemini models vs. the Claude/GPT shared bucket),
    /// so a host-wide "lowest" across them is not shown. The badge is only
    /// shown while the row is current at `now`: a window that expired or
    /// went stale since the read no longer binds.
    public func showsBinding(at now: Date) -> Bool {
        guard case let .window(_, isBinding) = content, isBinding, host != QuotaLabel.antigravityHost else { return false }
        if case .current = state(at: now) { return true }
        return false
    }

    /// The row's state at `now`. The CLI evaluated freshness when it was
    /// read; a window whose reset has passed since then, or a capture that
    /// has aged past the stale threshold, is re-evaluated here so an open
    /// window never keeps showing an old value as current.
    public func state(at now: Date) -> QuotaRowState {
        guard let window else { return .notCaptured }
        if window.status == .disabled { return .disabled }
        if let reset = window.resetsAt.date, reset <= now { return .expired(resetAt: reset) }
        if window.status == .stale { return .stale(capturedAt: window.capturedAt.date) }
        if let captured = window.capturedAt.date, let limit = staleAfterSeconds.value,
           now.timeIntervalSince(captured) > TimeInterval(limit) {
            return .stale(capturedAt: captured)
        }
        let remaining = window.remainingPercent.value
        let reset = window.resetsAt.date
        switch window.status {
        case .current, .partial:
            if let remaining, let reset, window.status == .current {
                return .current(remainingPercent: remaining, resetsAt: reset)
            }
            return .partial(remainingPercent: remaining, resetsAt: reset)
        case let .other(raw):
            return .unrecognized(status: raw)
        case .missing:
            return .unrecognized(status: nil)
        case .stale, .disabled:
            // Handled above.
            return .unrecognized(status: nil)
        }
    }
}

/// What a row can show. Every case is distinct and labelled; none of them
/// is shown as 0 % or 100 %.
public enum QuotaRowState: Equatable, Sendable {
    /// Remaining percent and a future reset are both known.
    case current(remainingPercent: Double, resetsAt: Date)
    /// The host left the percentage or the reset time out.
    case partial(remainingPercent: Double?, resetsAt: Date?)
    /// The capture is older than the CLI's stale threshold.
    case stale(capturedAt: Date?)
    /// The window has reset since the capture; the stored value no longer
    /// describes it.
    case expired(resetAt: Date)
    /// The host reported the bucket as disabled.
    case disabled
    /// The host has no stored window.
    case notCaptured
    /// A status this Desktop does not know (`nil`: not reported).
    case unrecognized(status: String?)
}

/// Display labels. Antigravity rows are named by their bucket family
/// ("Gemini", "Claude / GPT shared") and never carry the host name, as the
/// maintainer asked; an unknown Antigravity bucket shows its own ID.
public struct QuotaLabel: Equatable, Sendable {
    static let antigravityHost = "antigravity"

    /// The row title: provider for Claude Code and Codex, bucket family for
    /// Antigravity.
    public let title: String
    /// The host's bucket ID, shown as secondary text.
    public let bucket: String?

    public init(host: String, bucket: String?) {
        self.bucket = bucket
        switch host {
        case "claude": title = "Claude Code"
        case "codex": title = "Codex CLI"
        case Self.antigravityHost:
            switch bucket.map(Self.family) {
            case .gemini?: title = "Gemini"
            case .sharedClaudeGPT?: title = "Claude / GPT shared"
            case .unknown?: title = bucket ?? host
            case nil: title = "Gemini and Claude / GPT shared"
            }
        default: title = host
        }
    }

    enum Family: Int { case gemini, sharedClaudeGPT, unknown }

    /// The shared bucket ID is undocumented, so a bucket is placed in a
    /// family only when its ID names one; anything else keeps its own ID.
    static func family(_ bucket: String) -> Family {
        let id = bucket.lowercased()
        if id.contains("gemini") { return .gemini }
        if id.contains("claude") || id.contains("gpt") { return .sharedClaudeGPT }
        return .unknown
    }

    /// Weekly first, so the weekly window is visible at a glance.
    static func windowOrder(_ kind: QuotaWindowKind) -> Int {
        switch kind {
        case .weekly: 0
        case .fiveHour: 1
        case .unclassified: 2
        case .other, .missing: 3
        }
    }

    static func familyOrder(host: String, bucket: String) -> Int {
        host == antigravityHost ? family(bucket).rawValue : 0
    }

    /// The window kind as reported. An unclassified window says that its
    /// length was not reported instead of borrowing another window's name.
    public static func window(_ kind: QuotaWindowKind) -> String {
        switch kind {
        case .weekly: "Weekly window"
        case .fiveHour: "5-hour window"
        case .unclassified: "Window length not reported"
        case let .other(raw): "Window: \(raw)"
        case .missing: "Window kind missing"
        }
    }

    /// The host-owned source, in words.
    public static func source(_ source: TextValue) -> String {
        switch source.text {
        case "claude_statusline": "Claude Code statusline (opt-in capture)"
        case "codex_app_server": "Codex app-server"
        case "antigravity_statusline": "Antigravity CLI statusline (opt-in capture)"
        case let raw?: raw
        case nil: ValueStateLabel.missing
        }
    }

    /// Why a host has no row, and how its quota gets captured. The Desktop
    /// itself never launches a host CLI.
    public static func notCapturedReason(host: String) -> String {
        switch host {
        case "claude":
            "No quota stored. Claude Code reports it on statusline stdin after the first API response; capture is opt-in."
        case "codex":
            "No quota stored. Codex quota is stored by `traceary report quota --refresh-codex` in a terminal; the Desktop never runs Codex."
        case antigravityHost:
            "No quota stored. These buckets come from the agy CLI statusline; capture is opt-in."
        default:
            "No quota stored for this host."
        }
    }
}

/// Formatting shared by rows, detail and tests.
public enum QuotaFormat {
    /// Remaining percent. A nonzero value never rounds to "0%" and a value
    /// below 100 never rounds to "100%".
    public static func percent(_ value: Double, locale: Locale = .current) -> String {
        if value > 0, value < 1 { return "<1%" }
        if value > 99, value < 100 { return ">99%" }
        return value.formatted(.number.precision(.fractionLength(0...1)).locale(locale)) + "%"
    }

    /// Time until `date` from `now`: "3d 4h", "2h 5m", "7m", "under 1m".
    public static func timeRemaining(until date: Date, from now: Date) -> String {
        let seconds = Int(date.timeIntervalSince(now))
        guard seconds >= 60 else { return "under 1m" }
        let days = seconds / 86_400
        let hours = (seconds % 86_400) / 3_600
        let minutes = (seconds % 3_600) / 60
        if days > 0 { return "\(days)d \(hours)h" }
        if hours > 0 { return "\(hours)h \(minutes)m" }
        return "\(minutes)m"
    }

    /// The local date and time of `date`.
    public static func localDateTime(_ date: Date, timeZone: TimeZone = .current, locale: Locale = .current) -> String {
        var style = Date.FormatStyle(date: .abbreviated, time: .shortened)
        style.timeZone = timeZone
        style.locale = locale
        return date.formatted(style)
    }

    /// Short status text for a row state; used by rows, detail and
    /// accessibility.
    public static func status(_ state: QuotaRowState) -> String {
        switch state {
        case .current: "Current"
        case let .partial(remaining, reset):
            switch (remaining, reset) {
            case (nil, nil): "Partial: remaining and reset not reported"
            case (nil, _): "Partial: remaining not reported"
            case (_, nil): "Partial: reset time unknown"
            default: "Partial"
            }
        case .stale: "Stale snapshot"
        case .expired: "Expired: window has reset"
        case .disabled: "Bucket disabled"
        case .notCaptured: "Not captured"
        case let .unrecognized(status?): "Unrecognized status “\(status)”"
        case .unrecognized(nil): "Status not reported"
        }
    }

    public static func systemImage(_ state: QuotaRowState) -> String {
        switch state {
        case .current: "checkmark.circle"
        case .partial: "circle.lefthalf.filled"
        case .stale: "clock.badge.exclamationmark"
        case .expired: "hourglass.bottomhalf.filled"
        case .disabled: "nosign"
        case .notCaptured: "tray"
        case .unrecognized: "questionmark.circle"
        }
    }
}
