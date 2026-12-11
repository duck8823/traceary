import SwiftUI
import TracearyDesktopCore

/// Inspector: where the shown data came from and how complete it is.
struct InspectorView: View {
    @Bindable var model: BrowserModel

    var body: some View {
        Form {
            Section("Source") {
                LabeledContent("CLI") {
                    switch model.cliVersion {
                    case let .loaded(version): Text(version).textSelection(.enabled).lineLimit(3)
                    case let .failed(error): Text(error.presentation.title).foregroundStyle(.secondary)
                    case .idle, .loading, .empty: Text("Checking…").foregroundStyle(.secondary)
                    }
                }
                if let adapter = model.adapter as? CLIQueryAdapter {
                    LabeledContent("Store") {
                        Text(adapter.storeLocation.path).textSelection(.enabled).lineLimit(3)
                    }
                    LabeledContent("Store path from") { Text(sourceLabel(adapter.storeLocation.source)) }
                }
                LabeledContent("Access") { Text("Read-only") }
            }
            Section("List") {
                LabeledContent("Section") { Text(model.section.title) }
                LabeledContent("Rows") { Text(listSummary) }
                if case let .search(query)? = model.current.list.value?.source {
                    LabeledContent("Search") { Text(query).textSelection(.enabled) }
                }
            }
            Section("Selection") {
                LabeledContent("ID") {
                    Text(model.selection ?? "None").textSelection(.enabled).lineLimit(2)
                }
            }
            if model.section == .quota {
                Section("Quota states") {
                    legend("Current", "checkmark.circle", "Remaining and a future reset were both reported.")
                    legend("Partial", "circle.lefthalf.filled", "The host left the remaining percent or the reset time out.")
                    legend("Stale snapshot", "clock.badge.exclamationmark", "Captured longer ago than the CLI's stale threshold.")
                    legend("Expired", "hourglass.bottomhalf.filled", "The window has reset since the capture.")
                    legend("Bucket disabled", "nosign", "The host reports the bucket as disabled.")
                    legend("Not captured", "tray", "No window is stored for the host.")
                    legend("Unrecognized status", "questionmark.circle", "A status this Desktop does not know, from a newer CLI.")
                    legend("Status not reported", "questionmark.circle", "The CLI did not report a status for the window.")
                }
            }
            Section("Value states") {
                legend(ValueStateLabel.missing, "minus.circle", "The CLI did not report the field.")
                legend(ValueStateLabel.empty, "circle.dashed", "Recorded as empty.")
                legend(ValueStateLabel.unknown, "questionmark.circle", "The CLI reported unknown.")
                legend(ValueStateLabel.redacted, "eye.slash", "Removed by redaction before storage.")
                legend(ValueStateLabel.truncated, "scissors", "Cut before storage or in the list view.")
                legend(ValueStateLabel.notRetained, "doc.badge.ellipsis", "Output not stored; only its size, hash and paths were kept.")
            }
        }
        .formStyle(.grouped)
    }

    private var listSummary: String {
        switch model.current.list {
        case .idle, .loading: "Reading…"
        case .empty(_, .complete): "None"
        case let .empty(_, .limitReached(limit)): "None in the first \(limit), later not checked"
        case let .failed(error): error.presentation.title
        case let .loaded(content):
            switch content.completeness {
            case .complete: "\(content.items.count), complete"
            case let .limitReached(limit): "\(limit), limit reached"
            }
        }
    }

    private func sourceLabel(_ source: StorePathSource) -> String {
        switch source {
        case .setting: "Settings"
        case .environment: "TRACEARY_DB_PATH"
        case .defaultLocation: "Default location"
        }
    }

    private func legend(_ title: String, _ symbol: String, _ meaning: String) -> some View {
        Label {
            VStack(alignment: .leading) {
                Text(title)
                Text(meaning).font(.caption).foregroundStyle(.secondary)
            }
        } icon: {
            Image(systemName: symbol)
        }
        .accessibilityElement(children: .combine)
    }
}

/// Settings: paths only. Applying them replaces the adapter; nothing here
/// writes to Traceary.
struct SettingsView: View {
    @Bindable var model: BrowserModel
    @AppStorage(DesktopSettings.cliPathKey) private var cliPath = ""
    @AppStorage(DesktopSettings.storePathKey) private var storePath = ""
    @State private var draftCLIPath = ""
    @State private var draftStorePath = ""

    var body: some View {
        Form {
            Section {
                TextField("traceary executable", text: $draftCLIPath, prompt: Text(CLILocator.defaultCandidates.joined(separator: " or ")))
                    .textContentType(nil)
                Text("Leave empty to use \(CLILocator.defaultCandidates.joined(separator: " or ")). The Desktop runs this file directly; it never uses a shell or PATH.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            } header: {
                Text("Traceary CLI")
            }
            Section {
                TextField("Store", text: $draftStorePath, prompt: Text("~/.config/traceary/traceary.db"))
                Text("Leave empty to use TRACEARY_DB_PATH or ~/.config/traceary/traceary.db. A missing store is reported, never created.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            } header: {
                Text("Store")
            }
            HStack {
                Spacer()
                Button("Apply") {
                    cliPath = draftCLIPath.trimmingCharacters(in: .whitespacesAndNewlines)
                    storePath = draftStorePath.trimmingCharacters(in: .whitespacesAndNewlines)
                    model.replaceAdapter(AdapterFactory.make())
                }
                .keyboardShortcut(.defaultAction)
                .disabled(draftCLIPath == cliPath && draftStorePath == storePath)
            }
        }
        .formStyle(.grouped)
        .frame(width: 520)
        .onAppear {
            draftCLIPath = cliPath
            draftStorePath = storePath
        }
    }
}
