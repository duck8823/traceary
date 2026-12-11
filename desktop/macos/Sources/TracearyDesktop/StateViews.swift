import SwiftUI
import TracearyDesktopCore

/// A distinct, labelled badge for a non-value state (missing, empty, unknown,
/// redacted, truncated). Text plus symbol, so the state never relies on
/// colour alone.
struct StateBadge: View {
    let text: String
    let systemImage: String

    var body: some View {
        Label(text, systemImage: systemImage)
            .font(.caption)
            .foregroundStyle(.secondary)
            .padding(.horizontal, 6)
            .padding(.vertical, 1)
            .background(.quaternary, in: .capsule)
            .accessibilityLabel(text)
    }
}

/// Renders a ``TextValue`` inline: the text, or a badge naming its state.
struct InlineText: View {
    let value: TextValue
    let placeholder: String

    var body: some View {
        switch value {
        case let .value(text):
            Text(text)
                .accessibilityLabel(value.containsRedaction ? "\(text), partly redacted" : text)
        case .empty:
            StateBadge(text: "\(ValueStateLabel.empty) \(placeholder)", systemImage: "circle.dashed")
        case .missing:
            StateBadge(text: "\(ValueStateLabel.missing) \(placeholder)", systemImage: "minus.circle")
        case .redacted:
            StateBadge(text: "\(ValueStateLabel.redacted) \(placeholder)", systemImage: "eye.slash")
        }
    }
}

struct SentinelText: View {
    let value: SentinelValue

    var body: some View {
        switch value {
        case let .value(text): Text(text)
        case .unknown: StateBadge(text: ValueStateLabel.unknown, systemImage: "questionmark.circle")
        case .empty: StateBadge(text: ValueStateLabel.empty, systemImage: "circle.dashed")
        case .missing: StateBadge(text: ValueStateLabel.missing, systemImage: "minus.circle")
        }
    }
}

struct TimestampText: View {
    enum Style { case relative, absolute }
    let timestamp: Timestamp
    let style: Style

    var body: some View {
        switch timestamp {
        case let .date(date):
            switch style {
            case .relative:
                Text(date, format: .relative(presentation: .named))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .help(date.formatted(date: .complete, time: .standard))
            case .absolute:
                Text(date.formatted(date: .abbreviated, time: .standard))
                    .textSelection(.enabled)
            }
        case .missing:
            StateBadge(text: "\(ValueStateLabel.missing) time", systemImage: "minus.circle")
        case let .invalid(raw):
            StateBadge(text: "\(ValueStateLabel.invalid) time", systemImage: "exclamationmark.circle")
                .help(raw)
        }
    }
}

struct ErrorStateView: View {
    let error: QueryError
    let retry: () -> Void

    var body: some View {
        let presentation = error.presentation
        ContentUnavailableView {
            Label(presentation.title, systemImage: presentation.systemImage)
        } description: {
            Text(presentation.message)
                .textSelection(.enabled)
        } actions: {
            Button("Refresh", action: retry)
            if case .cliNotFound = error { SettingsLink { Text("Open Settings…") } }
            if case .storeMissing = error { SettingsLink { Text("Open Settings…") } }
            if case .cliNotExecutable = error { SettingsLink { Text("Open Settings…") } }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

struct EmptyStateView: View {
    let section: SidebarSection
    let source: ListSource

    var body: some View {
        switch source {
        case .recent:
            ContentUnavailableView(
                "No \(section.title.lowercased())",
                systemImage: "tray",
                description: Text("The store was read successfully and holds no matching records.")
            )
        case let .search(query):
            ContentUnavailableView.search(text: query)
        }
    }
}
