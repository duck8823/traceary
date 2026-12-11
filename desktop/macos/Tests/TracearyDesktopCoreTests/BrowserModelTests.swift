import Foundation
import Synchronization
import Testing
@testable import TracearyDesktopCore

/// Scriptable adapter double.
final class FakeQuerying: TracearyQuerying, @unchecked Sendable {
    struct Script {
        var events: Result<[EventRecord], QueryError> = .success([])
        var detail: Result<EventDetail, QueryError>?
        var search: Result<SearchResults, QueryError> = .success(SearchResults(events: [], sessions: []))
        var memory: Result<[MemoryCandidate], QueryError> = .success([])
        var eventsDelay: Duration?
        var memoryDelay: Duration?
        var quota: Result<QuotaReport, QueryError> = .success(QuotaReport(generatedAt: .missing, staleAfterSeconds: .missing, hosts: []))
        var version = "traceary v0.0.0-fixture"
        var versionDelay: Duration?
    }

    let script: Mutex<Script>
    let calls = Mutex<[String]>([])

    init(_ script: Script = Script()) { self.script = Mutex(script) }

    func update(_ mutate: (inout Script) -> Void) { script.withLock { mutate(&$0) } }

    func events(_ filter: EventFilter, limit: Int) async throws(QueryError) -> Page<EventRecord> {
        calls.withLock { $0.append("events:\(filter)") }
        let (result, delay) = script.withLock { ($0.events, $0.eventsDelay) }
        if let delay { try? await Task.sleep(for: delay) }
        if Task.isCancelled { throw .cancelled }
        let items = try result.get()
        return Page(items: items, completeness: .of(count: items.count, limit: limit))
    }

    func eventDetail(id: String) async throws(QueryError) -> EventDetail {
        calls.withLock { $0.append("show:\(id)") }
        if let detail = script.withLock({ $0.detail }) { return try detail.get() }
        return EventDetail(event: EventRecord(id: id, kind: .value("note")), commandAudit: nil)
    }

    func search(query: String, auditsOnly: Bool, limit: Int) async throws(QueryError) -> SearchResults {
        calls.withLock { $0.append("search:\(query):\(auditsOnly)") }
        return try script.withLock { $0.search }.get()
    }

    func memoryCandidates(limit: Int) async throws(QueryError) -> Page<MemoryCandidate> {
        calls.withLock { $0.append("memory") }
        let (result, delay) = script.withLock { ($0.memory, $0.memoryDelay) }
        if let delay { try? await Task.sleep(for: delay) }
        if Task.isCancelled { throw .cancelled }
        let items = try result.get()
        return Page(items: items, completeness: .of(count: items.count, limit: limit))
    }

    func quotaReport() async throws(QueryError) -> QuotaReport {
        calls.withLock { $0.append("quota") }
        return try script.withLock { $0.quota }.get()
    }

    func cliVersion() async throws(QueryError) -> String {
        let (version, delay) = script.withLock { ($0.version, $0.versionDelay) }
        if let delay { try? await Task.sleep(for: delay) }
        return version
    }
}

@MainActor
private func settle(_ model: BrowserModel) async {
    await model.listTask?.value
    await model.detailTask?.value
}

private func event(_ id: String, _ message: String = "m") -> EventRecord {
    EventRecord(id: id, kind: .value("note"), message: .value(message))
}

@MainActor
@Suite("Browser model")
struct BrowserModelTests {
    @Test("start loads the history list")
    func startLoads() async {
        let fake = FakeQuerying(.init(events: .success([event("e1"), event("e2")])))
        let model = BrowserModel(adapter: fake)
        model.start()
        await settle(model)
        #expect(model.current.list.value?.items.map(\.id) == ["event:e1", "event:e2"])
        #expect(model.detail == .noSelection)
    }

    @Test("a successful read with no rows is the empty state, not an error")
    func emptyState() async {
        let model = BrowserModel(adapter: FakeQuerying())
        model.start()
        await settle(model)
        #expect(model.current.list == .empty(.recent, .complete))
    }

    @Test("errors become the failed state and invent no rows")
    func failedState() async {
        let fake = FakeQuerying(.init(events: .failure(.storeMissing(path: "/s"))))
        let model = BrowserModel(adapter: fake)
        model.start()
        await settle(model)
        #expect(model.current.list == .failed(.storeMissing(path: "/s")))
        #expect(model.selectedItem == nil)
    }

    @Test("selection survives refresh and the detail is re-read by ID")
    func selectionSurvivesRefresh() async {
        let fake = FakeQuerying(.init(events: .success([event("e1"), event("e2")])))
        let model = BrowserModel(adapter: fake)
        model.start()
        await settle(model)
        model.select("event:e2")
        await settle(model)
        guard case .loaded(.event(let detail)) = model.detail else {
            Issue.record("expected detail")
            return
        }
        #expect(detail.event.id == "e2")

        fake.update { $0.events = .success([event("e0"), event("e1"), event("e2")]) }
        model.refresh()
        #expect(model.current.list.value != nil, "rows stay mounted while refreshing")
        await settle(model)
        #expect(model.selection == "event:e2")
        #expect(model.current.list.value?.items.count == 3)
        #expect(model.current.isRefreshing == false)
    }

    @Test("selection is kept per section across section switches")
    func selectionPerSection() async {
        let fake = FakeQuerying(.init(
            events: .success([event("e1")]),
            memory: .success([MemoryCandidate(id: "m1", fact: .value("fact"))])
        ))
        let model = BrowserModel(adapter: fake)
        model.start()
        await settle(model)
        model.select("event:e1")
        await settle(model)

        model.show(.memory)
        await settle(model)
        model.select("memory:m1")
        await settle(model)
        #expect(model.detail == .loaded(.memory(MemoryCandidate(id: "m1", fact: .value("fact")))))

        model.show(.history)
        await settle(model)
        #expect(model.selection == "event:e1")
        model.show(.memory)
        await settle(model)
        #expect(model.selection == "memory:m1")
        #expect(fake.calls.withLock { $0.filter { $0 == "memory" }.count } == 1, "cached rows are reused")
    }

    @Test("a candidate that left the inbox keeps the selection and shows it is not in the list")
    func selectionNotInList() async {
        let fake = FakeQuerying(.init(memory: .success([MemoryCandidate(id: "m1"), MemoryCandidate(id: "m2")])))
        let model = BrowserModel(adapter: fake, section: .memory)
        model.start()
        await settle(model)
        model.select("memory:m2")
        await settle(model)
        fake.update { $0.memory = .success([MemoryCandidate(id: "m1")]) }
        model.refresh()
        await settle(model)
        #expect(model.selection == "memory:m2")
        #expect(model.detail == .selectionNotInList("memory:m2"))
    }

    @Test("audit section reads command audits; search uses the CLI and lists refinements first")
    func auditAndSearch() async {
        let hit = SessionHit(id: "s1", summary: .value("summary"))
        let fake = FakeQuerying(.init(
            events: .success([event("e1")]),
            search: .success(SearchResults(events: [event("e9")], sessions: [hit]))
        ))
        let model = BrowserModel(adapter: fake, section: .audit)
        model.start()
        await settle(model)
        #expect(fake.calls.withLock { $0.contains("events:commandAudits") })

        model.searchText = "retry"
        model.submitSearch()
        await settle(model)
        #expect(fake.calls.withLock { $0.contains("search:retry:true") })
        #expect(model.current.list.value?.source == .search("retry"))
        #expect(model.current.list.value?.items.map(\.id) == ["session:s1", "event:e9"])

        model.clearSearch()
        await settle(model)
        #expect(model.current.list.value?.source == .recent)
    }

    @Test("an empty search result is the empty state for that query")
    func emptySearch() async {
        let model = BrowserModel(adapter: FakeQuerying(.init(events: .success([event("e1")]))))
        model.start()
        await settle(model)
        model.searchText = "nothing"
        model.submitSearch()
        await settle(model)
        #expect(model.current.list == .empty(.search("nothing"), .complete))
    }

    @Test("memory search filters loaded candidates locally, including Japanese text")
    func memoryFilter() async {
        let fake = FakeQuerying(.init(memory: .success([
            MemoryCandidate(id: "m1", fact: .value("Retries use backoff")),
            MemoryCandidate(id: "m2", fact: .value("日本語の制約メモ")),
        ])))
        let model = BrowserModel(adapter: fake, section: .memory)
        model.start()
        await settle(model)
        model.searchText = "制約"
        model.submitSearch()
        await settle(model)
        #expect(model.current.list.value?.items.map(\.id) == ["memory:m2"])
        #expect(fake.calls.withLock { $0.allSatisfy { !$0.hasPrefix("search") } })
    }

    @Test("a slow read that was superseded never overwrites newer state")
    func staleResultIgnored() async {
        let fake = FakeQuerying(.init(events: .success([event("old")]), eventsDelay: .milliseconds(300)))
        let model = BrowserModel(adapter: fake)
        model.start()
        let slow = model.listTask
        fake.update {
            $0.events = .success([event("new")])
            $0.eventsDelay = nil
        }
        model.refresh()
        await settle(model)
        await slow?.value
        #expect(model.current.list.value?.items.map(\.id) == ["event:new"])
    }

    @Test("a detail error is its own state")
    func detailError() async {
        let fake = FakeQuerying(.init(events: .success([event("e1")]), detail: .failure(.recordNotFound(id: "e1"))))
        let model = BrowserModel(adapter: fake)
        model.start()
        await settle(model)
        model.select("event:e1")
        await settle(model)
        #expect(model.detail == .failed(.recordNotFound(id: "e1")))
    }

    @Test("a refinement hit shows its session's bounded events")
    func sessionDetail() async {
        let hit = SessionHit(id: "s1", summary: .value("summary"))
        let fake = FakeQuerying(.init(
            events: .success([event("e1")]),
            search: .success(SearchResults(events: [], sessions: [hit]))
        ))
        let model = BrowserModel(adapter: fake)
        model.start()
        await settle(model)
        model.searchText = "summary"
        model.submitSearch()
        await settle(model)
        model.select("session:s1")
        await settle(model)
        #expect(fake.calls.withLock { $0.contains("events:session(\"s1\")") })
        guard case .loaded(.session(let shown, let events)) = model.detail else {
            Issue.record("expected session detail")
            return
        }
        #expect(shown == hit)
        #expect(events.items.map(\.id) == ["e1"])
    }

    @Test("a filter with no match on a limit-reached page says later items were not checked")
    func memoryFilterLimitReached() async {
        let candidates = (1...3).map { MemoryCandidate(id: "m\($0)", fact: .value("fact \($0)")) }
        let fake = FakeQuerying(.init(memory: .success(candidates)))
        let model = BrowserModel(adapter: fake, limits: QueryLimits(listLimit: 3), section: .memory)
        model.start()
        await settle(model)
        model.searchText = "absent"
        model.submitSearch()
        await settle(model)
        #expect(model.current.list == .empty(.search("absent"), .limitReached(3)))
        let shown = ListStatePresentation.empty(section: .memory, source: .search("absent"), completeness: .limitReached(3))
        #expect(shown.title == "No match in the first 3")
        #expect(shown.message.contains("Later items were not checked"))
        #expect(shown != ListStatePresentation.empty(section: .memory, source: .search("absent"), completeness: .complete))
        #expect(ListStatePresentation.emptySummary(.limitReached(3)) != ListStatePresentation.emptySummary(.complete))

        model.searchText = "fact 2"
        model.submitSearch()
        await settle(model)
        #expect(model.current.list.value?.items.map(\.id) == ["memory:m2"])
        #expect(
            ListStatePresentation.footer(section: .memory, source: .search("fact 2"), completeness: .limitReached(3))
                == "Matches from the first 3 memory candidates only. Later items were not checked."
        )
    }

    @Test("switching to a section that has not loaded never shows the previous section's detail")
    func showResetsDetail() async {
        let fake = FakeQuerying(.init(
            events: .success([event("e1")]),
            memory: .success([MemoryCandidate(id: "m1", fact: .value("fact"))]),
            memoryDelay: .milliseconds(200)
        ))
        let model = BrowserModel(adapter: fake)
        model.start()
        await settle(model)
        model.select("event:e1")
        await settle(model)
        guard case .loaded(.event) = model.detail else {
            Issue.record("expected the event detail")
            return
        }
        model.show(.memory)
        #expect(model.detail == .noSelection)
        await settle(model)
        #expect(model.detail == .noSelection)
    }

    @Test("a section left mid-read is read again when shown, and keeps no stuck loading state")
    func cancelledSectionReloads() async {
        let fake = FakeQuerying(.init(events: .success([event("e1")]), eventsDelay: .milliseconds(200)))
        let model = BrowserModel(adapter: fake)
        model.start()
        let historyLoad = model.listTask
        model.show(.memory)
        await historyLoad?.value
        await settle(model)
        #expect(model.state(of: .history).list == .idle)
        fake.update { $0.eventsDelay = nil }
        model.show(.history)
        await settle(model)
        #expect(model.current.list.value?.items.map(\.id) == ["event:e1"])
    }

    @Test("a superseded refresh does not clear the newer refresh's progress")
    func staleRefreshKeepsProgress() async {
        let fake = FakeQuerying(.init(events: .success([event("e1")])))
        let model = BrowserModel(adapter: fake)
        model.start()
        await settle(model)
        fake.update { $0.eventsDelay = .milliseconds(100) }
        model.refresh()
        let first = model.listTask
        fake.update { $0.eventsDelay = .milliseconds(400) }
        model.refresh()
        await first?.value
        #expect(model.current.isRefreshing, "the second refresh is still running")
        await settle(model)
        #expect(model.current.isRefreshing == false)
    }

    @Test("a replaced adapter's slow version result never overwrites the new one")
    func versionFromReplacedAdapterIgnored() async {
        let slow = FakeQuerying(.init(version: "traceary old", versionDelay: .milliseconds(300)))
        let model = BrowserModel(adapter: slow)
        model.start()
        let oldVersion = model.versionTask
        model.replaceAdapter(FakeQuerying(.init(version: "traceary new")))
        await model.versionTask?.value
        await oldVersion?.value
        #expect(model.cliVersion == .loaded("traceary new"))
    }
}
