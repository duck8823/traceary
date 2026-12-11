import SwiftUI
import TracearyDesktopCore

/// One Quota list row: provider or bucket family, the window kind as the
/// host reported it, remaining percent, next reset (local date-time and
/// time remaining) and capture time — or the reason a value is not shown.
///
/// The clock only re-renders the row once a minute so the time remaining
/// and the expired / stale states stay true; it never starts a read.
struct QuotaRowView: View {
    let row: QuotaRow

    var body: some View {
        TimelineView(.everyMinute) { context in
            let state = row.state(at: context.date)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(row.label.title)
                        .font(.headline)
                    if let window = row.window {
                        Text(QuotaLabel.window(window.windowKind))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    Spacer(minLength: 8)
                    QuotaRemainingText(state: state)
                }
                HStack(spacing: 6) {
                    if case .current = state {
                        // The value is current; the reset line says the rest.
                    } else {
                        StateBadge(text: QuotaFormat.status(state), systemImage: QuotaFormat.systemImage(state))
                    }
                    if row.showsBinding(at: context.date) {
                        StateBadge(text: "Binding", systemImage: "arrow.down.to.line")
                            .help("The current window with the lowest remaining percent for this host")
                    }
                }
                QuotaResetLine(row: row, state: state, now: context.date)
                if let window = row.window {
                    HStack(spacing: 6) {
                        if row.label.title != window.bucket {
                            Text(window.bucket).monospaced()
                        }
                        QuotaCapturedText(timestamp: window.capturedAt)
                    }
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                } else {
                    Text(QuotaLabel.notCapturedReason(host: row.host))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
                if let refreshError = row.refreshError.text {
                    StateBadge(text: "Refresh failed: \(refreshError)", systemImage: "exclamationmark.triangle")
                }
            }
            .padding(.vertical, 2)
            .accessibilityElement(children: .combine)
        }
    }
}

/// Remaining percent, only when it describes the window now. A stale,
/// expired, disabled or unreported value is not shown as a number here; the
/// status badge says why, and the detail shows the captured value labelled.
private struct QuotaRemainingText: View {
    let state: QuotaRowState

    var body: some View {
        switch state {
        case let .current(remaining, _):
            Text(QuotaFormat.percent(remaining) + " left")
                .font(.title3.monospacedDigit())
        case let .partial(remaining?, _):
            Text(QuotaFormat.percent(remaining) + " left")
                .font(.title3.monospacedDigit())
        case .partial(nil, _), .stale, .expired, .disabled, .notCaptured, .unrecognized:
            EmptyView()
        }
    }
}

private struct QuotaResetLine: View {
    let row: QuotaRow
    let state: QuotaRowState
    let now: Date

    var body: some View {
        Group {
            switch state {
            case let .current(_, reset), let .partial(_, reset?):
                Text("Resets \(QuotaFormat.localDateTime(reset)) · in \(QuotaFormat.timeRemaining(until: reset, from: now))")
            case .partial(_, nil):
                if case .invalid = row.window?.resetsAt {
                    Text("Reset time invalid")
                } else {
                    Text("Next reset unknown")
                }
            case let .expired(reset):
                Text("Reset at \(QuotaFormat.localDateTime(reset)); the stored value no longer applies. Refresh after the host reports again.")
            case let .stale(captured):
                if let captured {
                    Text("Captured \(QuotaFormat.localDateTime(captured)); too old to show as current.")
                } else {
                    Text("Capture time unknown; not shown as current.")
                }
            case .disabled:
                Text("The host reports this bucket as disabled.")
            case .notCaptured, .unrecognized:
                EmptyView()
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .lineLimit(2)
    }
}

private struct QuotaCapturedText: View {
    let timestamp: Timestamp

    var body: some View {
        switch timestamp {
        case let .date(date):
            Text("captured \(date, format: .relative(presentation: .named))")
                .help(date.formatted(date: .complete, time: .standard))
        case .missing:
            Text("capture time missing")
        case let .invalid(raw):
            Text("capture time invalid").help(raw)
        }
    }
}

/// Detail column for a Quota row: every stored field with its state.
struct QuotaDetailView: View {
    let row: QuotaRow

    var body: some View {
        TimelineView(.everyMinute) { context in
            let state = row.state(at: context.date)
            Form {
                Section(row.label.title) {
                    FieldRow("Status") {
                        StateBadge(text: QuotaFormat.status(state), systemImage: QuotaFormat.systemImage(state))
                    }
                    if let window = row.window {
                        FieldRow("Window") { Text(QuotaLabel.window(window.windowKind)) }
                        FieldRow("Bucket") { Text(window.bucket).monospaced().textSelection(.enabled) }
                        FieldRow("Remaining") { remaining(window, state: state) }
                        FieldRow("Next reset") { reset(window, now: context.date) }
                        FieldRow("Captured") { TimestampText(timestamp: window.capturedAt, style: .absolute) }
                        FieldRow("Source") { Text(QuotaLabel.source(window.source)) }
                        if row.showsBinding(at: context.date) {
                            FieldRow("Binding") { Text("Lowest remaining current window for this host") }
                        }
                    } else {
                        FieldRow("Reason") {
                            Text(QuotaLabel.notCapturedReason(host: row.host)).multilineTextAlignment(.trailing)
                        }
                    }
                    if let refreshError = row.refreshError.text {
                        FieldRow("Refresh") {
                            StateBadge(text: "Failed: \(refreshError)", systemImage: "exclamationmark.triangle")
                        }
                    }
                }
                Section("Read") {
                    FieldRow("Read at") { TimestampText(timestamp: row.generatedAt, style: .absolute) }
                    FieldRow("Stale after") {
                        if let seconds = row.staleAfterSeconds.value {
                            Text(Duration.seconds(seconds), format: .units(allowed: [.hours, .minutes], width: .wide))
                        } else {
                            StateBadge(text: ValueStateLabel.missing, systemImage: "minus.circle")
                        }
                    }
                    FieldRow("Refresh") { Text("Manual (⌘R). The Desktop reads stored snapshots and never runs a host CLI.") }
                }
            }
            .formStyle(.grouped)
        }
    }

    @ViewBuilder
    private func remaining(_ window: QuotaWindowRecord, state: QuotaRowState) -> some View {
        if let value = window.remainingPercent.value {
            switch state {
            case .current, .partial:
                Text(QuotaFormat.percent(value)).monospacedDigit()
            case .stale, .expired, .disabled, .notCaptured, .unrecognized:
                // Shown for reference only, labelled with why it is not current.
                Text("\(QuotaFormat.percent(value)) as captured (\(QuotaFormat.status(state).lowercased()))")
                    .foregroundStyle(.secondary)
            }
        } else {
            StateBadge(text: "Not reported by the host", systemImage: "minus.circle")
        }
    }

    @ViewBuilder
    private func reset(_ window: QuotaWindowRecord, now: Date) -> some View {
        switch window.resetsAt {
        case let .date(date) where date > now:
            Text("\(QuotaFormat.localDateTime(date)) (in \(QuotaFormat.timeRemaining(until: date, from: now)))")
                .textSelection(.enabled)
        case let .date(date):
            Text("\(QuotaFormat.localDateTime(date)) (passed)").foregroundStyle(.secondary)
        case .missing:
            StateBadge(text: "Unknown (not reported by the host)", systemImage: "questionmark.circle")
        case let .invalid(raw):
            StateBadge(text: "\(ValueStateLabel.invalid) time", systemImage: "exclamationmark.circle").help(raw)
        }
    }
}
