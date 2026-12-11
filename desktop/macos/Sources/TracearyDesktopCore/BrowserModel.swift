import Foundation
import Observation

/// Main-actor state of the shell. Views bind to it; it owns the in-flight
/// read tasks and cancels them on view change, so a slow read can never
/// overwrite the state of a newer selection.
///
/// Reads happen only on explicit user action (launch, section change,
/// selection, search, refresh). There is no background polling, and the
/// Quota section reads stored snapshots only (it never launches a host CLI).
@MainActor
@Observable
public final class BrowserModel {
    public private(set) var sections: [SidebarSection: SectionState] = [:]
    public private(set) var detail: DetailState = .noSelection
    public private(set) var cliVersion: LoadState<String> = .idle
    public private(set) var section: SidebarSection
    public var searchText = ""

    public private(set) var adapter: TracearyQuerying
    public let limits: QueryLimits

    @ObservationIgnored var listTask: Task<Void, Never>?
    @ObservationIgnored var detailTask: Task<Void, Never>?
    @ObservationIgnored var versionTask: Task<Void, Never>?
    /// Per section, so a cancelled read of one section can still put that
    /// section back to idle while another section loads.
    @ObservationIgnored private var listGenerations: [SidebarSection: Int] = [:]
    @ObservationIgnored private var listGenerationCounter = 0
    @ObservationIgnored private var detailGeneration = 0
    @ObservationIgnored private var versionGeneration = 0

    public init(adapter: TracearyQuerying, limits: QueryLimits = .standard, section: SidebarSection = .history) {
        self.adapter = adapter
        self.limits = limits
        self.section = section
    }

    // MARK: Derived state

    public func state(of section: SidebarSection) -> SectionState {
        sections[section] ?? SectionState()
    }

    public var current: SectionState { state(of: section) }

    public var selection: ListItem.ID? { current.selection }

    public var selectedItem: ListItem? {
        guard let id = current.selection else { return nil }
        return current.list.value?.items.first { $0.id == id }
    }

    // MARK: Intents

    /// Shows a section. Cancels the previous section's reads; its rows and
    /// selection stay cached and are restored when it is shown again.
    public func show(_ section: SidebarSection) {
        guard section != self.section || current.list == .idle else { return }
        cancelInFlight()
        self.section = section
        searchText = current.query ?? ""
        switch current.list {
        case .idle, .loading:
            // Rows are not there yet, so neither is the detail. Never leave
            // the previous section's detail on screen under this section.
            detail = current.selection == nil ? .noSelection : .loading
            startListLoad()
        case .empty, .loaded, .failed:
            startDetailLoad()
        }
    }

    /// First load after launch or after the adapter changed.
    public func start() {
        if cliVersion == .idle { loadVersion() }
        if current.list == .idle { startListLoad() }
    }

    /// Re-reads the current list and detail, keeping rows on screen (and the
    /// scroll position with them) until the new rows arrive.
    public func refresh() {
        cancelInFlight()
        loadVersion()
        startListLoad()
    }

    public func select(_ id: ListItem.ID?) {
        guard id != current.selection else { return }
        update(section) { $0.selection = id }
        startDetailLoad()
    }

    public func submitSearch() {
        let trimmed = searchText.trimmingCharacters(in: .whitespacesAndNewlines)
        let query: String? = trimmed.isEmpty ? nil : trimmed
        guard query != current.query || current.list == .idle else { return }
        cancelInFlight()
        update(section) { $0.query = query }
        startListLoad()
    }

    public func clearSearch() {
        searchText = ""
        guard current.query != nil else { return }
        cancelInFlight()
        update(section) { $0.query = nil }
        startListLoad()
    }

    /// Replaces the adapter (settings changed). Cached rows were read with the
    /// old settings, so every section is reset.
    public func replaceAdapter(_ adapter: TracearyQuerying) {
        cancelInFlight()
        versionTask?.cancel()
        versionTask = nil
        self.adapter = adapter
        let selections = sections.mapValues(\.selection)
        sections = [:]
        for (section, selection) in selections {
            update(section) { $0.selection = selection }
        }
        detail = .noSelection
        cliVersion = .idle
        start()
    }

    // MARK: Loading

    func cancelInFlight() {
        listTask?.cancel()
        detailTask?.cancel()
        listTask = nil
        detailTask = nil
    }

    func startListLoad() {
        listTask?.cancel()
        let section = self.section
        listGenerationCounter += 1
        let generation = listGenerationCounter
        listGenerations[section] = generation
        listTask = Task { [weak self] in
            await self?.loadList(section: section, generation: generation)
        }
    }

    func startDetailLoad() {
        detailTask?.cancel()
        detailGeneration += 1
        let generation = detailGeneration
        detailTask = Task { [weak self] in
            await self?.loadDetail(generation: generation)
        }
    }

    /// Reads the CLI version with the current adapter. A result from an
    /// earlier call (or a replaced adapter) is dropped.
    private func loadVersion() {
        versionTask?.cancel()
        let adapter = self.adapter
        versionGeneration += 1
        let generation = versionGeneration
        cliVersion = .loading
        versionTask = Task { [weak self] in
            let outcome: LoadState<String>
            do throws(QueryError) {
                outcome = .loaded(try await adapter.cliVersion())
            } catch {
                outcome = .failed(error)
            }
            guard let self, generation == self.versionGeneration, !Task.isCancelled else { return }
            self.cliVersion = outcome
        }
    }

    func loadList(section: SidebarSection, generation: Int) async {
        let query = state(of: section).query
        let source: ListSource = query.map(ListSource.search) ?? .recent
        update(section) { state in
            if state.list.value != nil {
                state.isRefreshing = true
            } else {
                state.list = .loading
            }
        }
        let outcome: Result<ListContent, QueryError>
        do throws(QueryError) {
            outcome = .success(try await fetchList(section: section, query: query, source: source))
        } catch {
            outcome = .failure(error)
        }
        let isLatest = generation == listGenerations[section]
        guard isLatest, !Task.isCancelled else {
            // Cancelled without a successor: put the section back so the
            // next visit reads again. A newer read owns the state otherwise.
            if isLatest {
                update(section) { state in
                    state.isRefreshing = false
                    if case .loading = state.list { state.list = .idle }
                }
            }
            return
        }
        update(section) { state in
            state.isRefreshing = false
            switch outcome {
            case let .success(content):
                state.list = content.items.isEmpty ? .empty(source, content.completeness) : .loaded(content)
            case let .failure(error):
                state.list = .failed(error)
            }
        }
        if section == self.section { startDetailLoad() }
    }

    private func fetchList(section: SidebarSection, query: String?, source: ListSource) async throws(QueryError) -> ListContent {
        switch (section, query) {
        case (.history, nil), (.audit, nil):
            let filter: EventFilter = section == .audit ? .commandAudits : .all
            let page = try await adapter.events(filter, limit: limits.listLimit)
            return ListContent(items: page.items.map(ListItem.event), completeness: page.completeness, source: source)
        case let (.history, query?), let (.audit, query?):
            let results = try await adapter.search(query: query, auditsOnly: section == .audit, limit: limits.searchLimit)
            let items = results.sessions.map(ListItem.session) + results.events.map(ListItem.event)
            return ListContent(
                items: items,
                completeness: .of(count: results.events.count + results.sessions.count, limit: limits.searchLimit),
                source: source
            )
        case (.memory, let query):
            let page = try await adapter.memoryCandidates(limit: limits.listLimit)
            // Memory search filters the loaded candidates locally; no other
            // CLI command is allowlisted for D1. The page's completeness is
            // kept: when the page hit its limit, later candidates were not
            // checked, so "no match" only covers the first page.
            let items = page.items
                .filter { query == nil || Self.matches($0, query: query ?? "") }
                .map(ListItem.memory)
            return ListContent(items: items, completeness: page.completeness, source: source)
        case (.quota, let query):
            // Stored snapshots only; the report is small and complete, and a
            // search filters its rows locally.
            let report = try await adapter.quotaReport()
            let items = report.rows
                .filter { query == nil || Self.matches($0, query: query ?? "") }
                .map(ListItem.quota)
            return ListContent(items: items, completeness: .complete, source: source, readAt: report.generatedAt)
        }
    }

    static func matches(_ row: QuotaRow, query: String) -> Bool {
        [row.label.title, row.label.bucket, row.host, row.window.map { QuotaLabel.window($0.windowKind) }]
            .compactMap { $0 }
            .contains { $0.localizedCaseInsensitiveContains(query) }
    }

    static func matches(_ candidate: MemoryCandidate, query: String) -> Bool {
        [candidate.fact.text, candidate.scopeValue.text, candidate.type.text, candidate.id]
            .compactMap { $0 }
            .contains { $0.localizedCaseInsensitiveContains(query) }
    }

    func loadDetail(generation: Int) async {
        guard let id = current.selection else {
            detail = .noSelection
            return
        }
        let item = selectedItem
        let adapter = self.adapter
        let sessionLimit = limits.sessionEventsLimit

        let result: Result<DetailContent, QueryError>
        switch item {
        case let .memory(candidate)?:
            result = .success(.memory(candidate))
        case let .quota(row)?:
            result = .success(.quota(row))
        case nil where !id.hasPrefix("event:"):
            // Memory candidates and session hits are only known from the list.
            if current.list.value != nil || isTerminal(current.list) {
                detail = .selectionNotInList(id)
            } else {
                detail = .loading
            }
            return
        case let .session(hit)?:
            detail = .loading
            do throws(QueryError) {
                let page = try await adapter.events(.session(hit.id), limit: sessionLimit)
                result = .success(.session(hit, events: page))
            } catch {
                result = .failure(error)
            }
        case .event?, nil:
            // Events are fetched by ID even when they scrolled out of the
            // latest page.
            let eventID = String(id.dropFirst("event:".count))
            if case .loaded(.event(let shown)) = detail, shown.event.id == eventID {
                // Keep the shown detail while it refreshes.
            } else {
                detail = .loading
            }
            do throws(QueryError) {
                result = .success(.event(try await adapter.eventDetail(id: eventID)))
            } catch {
                result = .failure(error)
            }
        }
        guard generation == detailGeneration, !Task.isCancelled else { return }
        switch result {
        case let .success(content): detail = .loaded(content)
        case let .failure(error): detail = .failed(error)
        }
    }

    private func isTerminal(_ state: LoadState<ListContent>) -> Bool {
        switch state {
        case .empty, .failed: true
        case .idle, .loading, .loaded: false
        }
    }

    private func update(_ section: SidebarSection, _ mutate: (inout SectionState) -> Void) {
        var state = sections[section] ?? SectionState()
        mutate(&state)
        sections[section] = state
    }
}
