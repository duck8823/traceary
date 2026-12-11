import SwiftUI
import TracearyDesktopCore

/// Three-pane shell: sidebar (sections), list column and detail column, plus
/// a collapsible inspector. Sidebar, toolbar and inspector use the standard
/// containers so the system supplies Liquid Glass and honours Reduce
/// Transparency / Increase Contrast; list and detail content stay opaque.
struct RootView: View {
    @Bindable var model: BrowserModel
    @State private var columnVisibility: NavigationSplitViewVisibility = .all
    @State private var showsInspector = false

    var body: some View {
        NavigationSplitView(columnVisibility: $columnVisibility) {
            SidebarView(model: model)
                .navigationSplitViewColumnWidth(min: 180, ideal: 210, max: 300)
        } content: {
            ListColumnView(model: model)
                .navigationSplitViewColumnWidth(min: 280, ideal: 360, max: 560)
        } detail: {
            DetailColumnView(model: model)
        }
        .inspector(isPresented: $showsInspector) {
            InspectorView(model: model)
                .inspectorColumnWidth(min: 220, ideal: 280, max: 420)
                .toolbar {
                    ToolbarItem {
                        Button {
                            showsInspector.toggle()
                        } label: {
                            Label("Toggle Inspector", systemImage: "sidebar.trailing")
                        }
                        .help("Hide the inspector (⌃⌘I)")
                    }
                }
        }
        .searchable(text: $model.searchText, placement: .toolbar, prompt: searchPrompt)
        .onSubmit(of: .search) { model.submitSearch() }
        .onChange(of: model.searchText) { _, newValue in
            if newValue.isEmpty { model.clearSearch() }
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button {
                    model.refresh()
                } label: {
                    Label("Refresh", systemImage: "arrow.clockwise")
                }
                .help("Read the store again (⌘R)")
            }
            if !showsInspector {
                ToolbarItem(placement: .primaryAction) {
                    Button {
                        showsInspector.toggle()
                    } label: {
                        Label("Toggle Inspector", systemImage: "sidebar.trailing")
                    }
                    .help("Show the inspector (⌃⌘I)")
                }
            }
        }
        .navigationTitle(model.section.title)
        .navigationSubtitle(subtitle)
    }

    private var searchPrompt: String {
        switch model.section {
        case .history: "Search history and refinements"
        case .audit: "Search command audits"
        case .memory: "Filter memory candidates"
        case .quota: "Filter quota rows"
        }
    }

    private var subtitle: String {
        let state = model.current
        switch state.list {
        case .idle, .loading: return "Reading…"
        case .failed: return "Not read"
        case let .empty(_, completeness): return ListStatePresentation.emptySummary(completeness)
        case let .loaded(content):
            let count = content.items.count
            if model.section == .quota {
                // The read time stays visible: refresh is manual.
                let readAt = content.readAt.date.map { "read \($0.formatted(date: .omitted, time: .shortened))" } ?? "read time missing"
                return "\(count) \(count == 1 ? "row" : "rows") · \(readAt)"
            }
            let noun = count == 1 ? "record" : "records"
            switch content.completeness {
            case .complete: return "\(count) \(noun)"
            case let .limitReached(limit): return "First \(limit) \(noun) · more may exist"
            }
        }
    }
}

struct SidebarView: View {
    @Bindable var model: BrowserModel

    var body: some View {
        List(selection: Binding(get: { model.section }, set: { if let section = $0 { model.show(section) } })) {
            Section("Traceary") {
                ForEach(SidebarSection.allCases) { section in
                    Label(section.title, systemImage: section.systemImage)
                        .tag(section)
                        .accessibilityHint("Shows \(section.title.lowercased()) read from the local store")
                }
            }
        }
        .listStyle(.sidebar)
    }
}
