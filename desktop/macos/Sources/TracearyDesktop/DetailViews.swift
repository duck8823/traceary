import SwiftUI
import TracearyDesktopCore

/// Detail column: the selected record, read-only.
struct DetailColumnView: View {
    @Bindable var model: BrowserModel

    var body: some View {
        Group {
            switch model.detail {
            case .noSelection:
                ContentUnavailableView("No selection", systemImage: "sidebar.squares.left",
                                       description: Text("Select a record to see its details."))
            case .loading:
                ProgressView("Reading record…")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            case let .failed(error):
                ErrorStateView(error: error, retry: model.refresh)
            case .selectionNotInList:
                ContentUnavailableView(
                    "Not in the latest list",
                    systemImage: "questionmark.square.dashed",
                    description: Text("The selected record was not returned by the latest read. It may have been reviewed or may be past the list limit.")
                )
            case let .loaded(content):
                switch content {
                case let .event(detail): EventDetailView(detail: detail)
                case let .session(hit, events): SessionDetailView(session: hit, events: events)
                case let .memory(candidate): MemoryDetailView(memory: candidate)
                case let .quota(row): QuotaDetailView(row: row)
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(nsColor: .textBackgroundColor))
    }
}

private struct EventDetailView: View {
    let detail: EventDetail

    var body: some View {
        Form {
            Section("Event") {
                FieldRow("Message") { BlockText(value: detail.event.message, truncation: detail.event.messageTruncation) }
                FieldRow("Kind") { InlineText(value: detail.event.kind, placeholder: "") }
                FieldRow("Recorded") { TimestampText(timestamp: detail.event.createdAt, style: .absolute) }
                FieldRow("Agent") { InlineText(value: detail.event.agent, placeholder: "") }
                FieldRow("Client") { InlineText(value: detail.event.client, placeholder: "") }
                FieldRow("Workspace") { InlineText(value: detail.event.workspace, placeholder: "") }
                FieldRow("Session") { InlineText(value: detail.event.sessionID, placeholder: "") }
                FieldRow("Source hook") { InlineText(value: detail.event.sourceHook, placeholder: "") }
                FieldRow("Event ID") { Text(detail.event.id).textSelection(.enabled).monospaced() }
            }
            switch detail.auditState {
            case .notApplicable:
                EmptyView()
            case .missing:
                Section("Command audit") {
                    StateBadge(text: "\(ValueStateLabel.missing) audit record", systemImage: "minus.circle")
                }
            case let .present(audit):
                AuditSections(audit: audit)
            }
        }
        .formStyle(.grouped)
    }
}

private struct AuditSections: View {
    let audit: CommandAuditRecord

    var body: some View {
        Section("Command audit") {
            FieldRow("Command") { BlockText(value: audit.command, truncation: .complete) }
            FieldRow("Command name") { SentinelText(value: audit.commandName) }
            if audit.wrapper != .missing {
                FieldRow("Wrapper") { InlineText(value: audit.wrapper, placeholder: "") }
            }
            FieldRow("Exit status") {
                if let code = audit.exitCode.value {
                    Text(code, format: .number).monospacedDigit()
                } else {
                    StateBadge(text: ValueStateLabel.missing, systemImage: "minus.circle")
                }
            }
            FieldRow("Failure reason") { SentinelText(value: audit.failureReason) }
        }
        Section("Input") {
            BlockText(value: audit.input, truncation: audit.inputTruncation)
        }
        Section("Output") {
            if let metadata = audit.outputMetadata {
                OutputMetadataView(metadata: metadata)
                // The CLI leaves output empty in this mode; show it only if
                // something was retained anyway.
                if case .value = audit.output {
                    BlockText(value: audit.output, truncation: audit.outputTruncation)
                }
            } else {
                BlockText(value: audit.output, truncation: audit.outputTruncation)
            }
        }
        if let sensitive = audit.sensitive {
            Section("Sensitive-path classification") {
                FieldRow("Matched") {
                    if let matched = sensitive.matched.value {
                        Text(matched ? "Yes" : "No")
                    } else {
                        StateBadge(text: ValueStateLabel.missing, systemImage: "minus.circle")
                    }
                }
                FieldRow("Redaction") { SentinelText(value: sensitive.redaction) }
                FieldRow("Coverage") { SentinelText(value: sensitive.coverage) }
                if sensitive.coverageGap != .missing {
                    FieldRow("Coverage gap") { InlineText(value: sensitive.coverageGap, placeholder: "") }
                }
                FieldRow("Summary") { InlineText(value: sensitive.summary, placeholder: "") }
            }
        }
    }
}

/// Output whose content was not stored: say so, with the facts that were.
private struct OutputMetadataView: View {
    let metadata: OutputMetadata

    var body: some View {
        StateBadge(text: ValueStateLabel.describe(metadata), systemImage: "doc.badge.ellipsis")
        if let sha = metadata.sha256.text {
            FieldRow("SHA-256") {
                Text(sha).monospaced().textSelection(.enabled).lineLimit(1).truncationMode(.middle)
            }
        }
        if !metadata.paths.isEmpty {
            FieldRow("Paths") {
                Text(metadata.paths.joined(separator: "\n")).textSelection(.enabled).multilineTextAlignment(.trailing)
            }
        }
    }
}

private struct SessionDetailView: View {
    let session: SessionHit
    let events: Page<EventRecord>

    var body: some View {
        Form {
            Section("Session refinement") {
                FieldRow("Summary") { BlockText(value: session.summary, truncation: .complete) }
                FieldRow("Session") { Text(session.id).textSelection(.enabled).monospaced() }
                FieldRow("Started") { TimestampText(timestamp: session.startedAt, style: .absolute) }
                FieldRow("Tier") { InlineText(value: session.tier, placeholder: "") }
            }
            Section {
                if events.items.isEmpty {
                    Text("No events returned for this session.")
                        .foregroundStyle(.secondary)
                }
                ForEach(events.items) { event in
                    RecordRow(item: .event(event))
                }
            } header: {
                Text("Events")
            } footer: {
                if case let .limitReached(limit) = events.completeness {
                    Text("Showing the first \(limit) events; more may exist.")
                }
            }
        }
        .formStyle(.grouped)
    }
}

private struct MemoryDetailView: View {
    let memory: MemoryCandidate

    var body: some View {
        Form {
            Section("Memory candidate") {
                FieldRow("Fact") { BlockText(value: memory.fact, truncation: .complete) }
                FieldRow("Type") { InlineText(value: memory.type, placeholder: "") }
                FieldRow("Status") { InlineText(value: memory.status, placeholder: "") }
                FieldRow("Confidence") { SentinelText(value: memory.confidence) }
                FieldRow("Source") { InlineText(value: memory.source, placeholder: "") }
                FieldRow("Scope") {
                    HStack(spacing: 4) {
                        InlineText(value: memory.scopeKind, placeholder: "")
                        InlineText(value: memory.scopeValue, placeholder: "")
                    }
                }
                FieldRow("Memory ID") { Text(memory.id).textSelection(.enabled).monospaced() }
            }
            Section("Validity") {
                FieldRow("Valid from") { TimestampText(timestamp: memory.validFrom, style: .absolute) }
                FieldRow("Valid to") {
                    if memory.validTo == .missing {
                        Text("Open-ended").foregroundStyle(.secondary)
                    } else {
                        TimestampText(timestamp: memory.validTo, style: .absolute)
                    }
                }
                FieldRow("Updated") { TimestampText(timestamp: memory.updatedAt, style: .absolute) }
            }
            Section("Provenance") {
                FieldRow("Evidence") { ReferenceListView(list: memory.evidenceRefs) }
                FieldRow("Artifacts") { ReferenceListView(list: memory.artifactRefs) }
            }
        }
        .formStyle(.grouped)
    }
}

private struct ReferenceListView: View {
    let list: ReferenceList

    var body: some View {
        switch list {
        case .missing: StateBadge(text: ValueStateLabel.missing, systemImage: "minus.circle")
        case .empty: StateBadge(text: "None recorded", systemImage: "circle.dashed")
        case let .references(refs):
            VStack(alignment: .trailing, spacing: 2) {
                ForEach(refs, id: \.self) { Text($0).textSelection(.enabled).monospaced() }
            }
        }
    }
}

/// A labelled row; the label stays readable at large text sizes.
struct FieldRow<Content: View>: View {
    let label: String
    @ViewBuilder let content: Content

    init(_ label: String, @ViewBuilder content: () -> Content) {
        self.label = label
        self.content = content()
    }

    var body: some View {
        LabeledContent(label) { content }
    }
}

/// Long text (messages, command input/output) with its truncation and
/// redaction states shown explicitly. Very long values are displayed in part;
/// the display limit is labelled separately from data truncation.
struct BlockText: View {
    static let displayLimit = 64 * 1024

    let value: TextValue
    let truncation: Truncation

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            switch value {
            case let .value(text):
                let shown = text.utf8.count > Self.displayLimit ? String(decoding: text.utf8.prefix(Self.displayLimit), as: UTF8.self) : text
                Text(shown)
                    .font(.body.monospaced())
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if shown.utf8.count < text.utf8.count {
                    StateBadge(
                        text: "Display limited to the first \(ByteCountFormatter.string(fromByteCount: Int64(Self.displayLimit), countStyle: .file)) of \(ByteCountFormatter.string(fromByteCount: Int64(text.utf8.count), countStyle: .file)) received",
                        systemImage: "rectangle.compress.vertical"
                    )
                }
                if value.containsRedaction {
                    StateBadge(text: "Contains \(ValueStateLabel.redacted.lowercased()) parts", systemImage: "eye.slash")
                }
            case .empty:
                StateBadge(text: ValueStateLabel.empty, systemImage: "circle.dashed")
            case .missing:
                StateBadge(text: ValueStateLabel.missing, systemImage: "minus.circle")
            case .redacted:
                StateBadge(text: ValueStateLabel.redacted, systemImage: "eye.slash")
            }
            if let label = ValueStateLabel.describe(truncation) {
                StateBadge(text: label, systemImage: truncation == .unknown ? "questionmark.circle" : "scissors")
            }
        }
    }
}
