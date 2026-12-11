import SwiftUI
import TracearyDesktopCore

/// Middle column: the bounded record list of the current section.
///
/// While a refresh runs the previous rows stay mounted (with the same
/// identities), so the scroll position and selection survive refresh and
/// column collapse/restore. When a section is shown again, the list scrolls
/// back to its preserved selection.
struct ListColumnView: View {
    @Bindable var model: BrowserModel

    var body: some View {
        let state = model.current
        Group {
            switch state.list {
            case .idle, .loading:
                ProgressView("Reading \(model.section.title.lowercased())…")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            case let .failed(error):
                ErrorStateView(error: error, retry: model.refresh)
            case let .empty(source, completeness):
                EmptyStateView(section: model.section, source: source, completeness: completeness)
            case let .loaded(content):
                RecordList(model: model, content: content)
                    .id(model.section)
            }
        }
        .background(Color(nsColor: .textBackgroundColor))
        .overlay(alignment: .top) {
            if state.isRefreshing {
                ProgressView()
                    .controlSize(.small)
                    .padding(6)
                    .accessibilityLabel("Refreshing")
            }
        }
    }
}

private struct RecordList: View {
    @Bindable var model: BrowserModel
    let content: ListContent

    var body: some View {
        ScrollViewReader { proxy in
            List(selection: Binding(get: { model.selection }, set: { model.select($0) })) {
                if case let .search(query) = content.source {
                    Section {
                        rows
                    } header: {
                        Text("Results for “\(query)”")
                    } footer: {
                        CompletenessFooter(section: model.section, content: content)
                    }
                } else {
                    Section {
                        rows
                    } footer: {
                        CompletenessFooter(section: model.section, content: content)
                    }
                }
            }
            .listStyle(.inset)
            .onAppear {
                if let selection = model.selection {
                    proxy.scrollTo(selection, anchor: .center)
                }
            }
        }
    }

    private var rows: some View {
        ForEach(content.items) { item in
            RecordRow(item: item)
                .tag(item.id)
                .id(item.id)
        }
    }
}

private struct CompletenessFooter: View {
    let section: SidebarSection
    let content: ListContent

    var body: some View {
        if let text = ListStatePresentation.footer(section: section, source: content.source, completeness: content.completeness) {
            Label(text, systemImage: "ellipsis.circle")
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
    }
}

struct RecordRow: View {
    let item: ListItem

    var body: some View {
        switch item {
        case let .event(event): EventRow(event: event)
        case let .session(session): SessionRow(session: session)
        case let .memory(memory): MemoryRow(memory: memory)
        case let .quota(row): QuotaRowView(row: row)
        }
    }
}

private struct EventRow: View {
    let event: EventRecord

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: event.isCommandAudit ? "terminal" : "text.bubble")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                InlineText(value: event.message, placeholder: "message")
                    .lineLimit(2)
            }
            HStack(spacing: 6) {
                MetaText(event.kind.text ?? "kind \(ValueStateLabel.missing.lowercased())")
                if let agent = event.agent.text { MetaText(agent) }
                if let workspace = event.workspace.text { MetaText(workspace) }
                TimestampText(timestamp: event.createdAt, style: .relative)
                if let label = ValueStateLabel.describe(event.messageTruncation) {
                    StateBadge(text: label, systemImage: "scissors")
                }
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
    }
}

private struct SessionRow: View {
    let session: SessionHit

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: "text.document")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                InlineText(value: session.summary, placeholder: "summary")
                    .lineLimit(2)
            }
            HStack(spacing: 6) {
                MetaText("Session \(session.id)")
                if let tier = session.tier.text { MetaText(tier) }
                TimestampText(timestamp: session.startedAt, style: .relative)
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
    }
}

private struct MemoryRow: View {
    let memory: MemoryCandidate

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: "lightbulb")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                InlineText(value: memory.fact, placeholder: "fact")
                    .lineLimit(2)
            }
            HStack(spacing: 6) {
                if let type = memory.type.text { MetaText(type) }
                if let scope = memory.scopeValue.text { MetaText(scope) }
                TimestampText(timestamp: memory.updatedAt, style: .relative)
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
    }
}

private struct MetaText: View {
    let text: String
    init(_ text: String) { self.text = text }

    var body: some View {
        Text(text)
            .font(.caption)
            .foregroundStyle(.secondary)
            .lineLimit(1)
    }
}
