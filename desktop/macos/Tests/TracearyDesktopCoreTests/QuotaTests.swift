import Foundation
import Testing
@testable import TracearyDesktopCore

private func date(_ raw: String) -> Date {
    TimestampParser.parse(raw)!
}

/// The fixture was evaluated at 2026-12-11T09:00:00Z.
private let readAt = date("2026-12-11T09:00:00Z")

private func fixtureRows() throws -> [QuotaRow] {
    try ContractDecoder.quotaReport(try Fixture.data("quota_report")).rows
}

private func row(_ rows: [QuotaRow], _ id: String) throws -> QuotaRow {
    try #require(rows.first { $0.id == id })
}

@Suite("Quota read command")
struct QuotaAllowlistTests {
    let db = "/private/tmp/fixture/traceary.db"

    @Test("the quota read is `report quota --json` with the explicit store path and passes the allowlist")
    func argv() throws {
        let argv = try ReadCommand.quotaReport.arguments(dbPath: db)
        #expect(argv == ["report", "quota", "--json", "--db-path", db])
        try ReadOnlyAllowlist.check(argv)
        #expect(ReadCommand.quotaReport.requiresStore)
    }

    @Test("host refreshes, the capture hook and unbounded report shapes are refused", arguments: [
        ["report", "quota", "--json", "--refresh-codex", "--db-path", "/tmp/x.db"],
        ["report", "quota", "--json", "--codex-timeout", "1s", "--db-path", "/tmp/x.db"],
        ["report", "quota", "--json", "--refresh-codex=true", "--db-path", "/tmp/x.db"],
        ["report", "quota", "--db-path", "/tmp/x.db"],
        ["report", "quota", "--json"],
        ["report", "quota", "--json", "--db-path", "relative.db"],
        ["report", "quota", "--json", "--db-path", "/tmp/x.db", "--", "codex"],
        ["report", "--json", "--db-path", "/tmp/x.db"],
        ["hook", "quota", "claude", "--db-path", "/tmp/x.db"],
        ["hook", "quota", "antigravity", "--db-path", "/tmp/x.db"],
    ])
    func refused(argv: [String]) {
        #expect(throws: QueryError.self) { try ReadOnlyAllowlist.check(argv) }
    }
}

@Suite("Quota contract")
struct QuotaDecodingTests {
    @Test("every host and window is decoded; nulls stay not reported")
    func decodesFixture() throws {
        let report = try ContractDecoder.quotaReport(try Fixture.data("quota_report"))
        #expect(report.generatedAt == .date(readAt))
        #expect(report.staleAfterSeconds == .reported(21600))
        #expect(report.hosts.map(\.host) == ["claude", "codex", "antigravity"])
        #expect(report.hosts[0].bindingBucket == "seven_day")
        #expect(report.hosts[1].bindingBucket == nil)
        #expect(report.hosts[1].refreshError == .value("timeout"))

        let shared = try #require(report.hosts[2].windows.first { $0.bucket == "claude_gpt.shared" })
        #expect(shared.windowKind == .unclassified)
        #expect(shared.status == .partial)
        #expect(shared.remainingPercent == .reported(35))
        #expect(shared.resetsAt == .missing)

        let pool = try #require(report.hosts[2].windows.first { $0.bucket == "pool_x" })
        #expect(pool.remainingPercent == .missing)
    }

    @Test("a report without hosts or a window without a bucket is malformed, never an empty list")
    func malformed() throws {
        #expect(throws: QueryError.malformedOutput(detail: "quota report without hosts")) {
            try ContractDecoder.quotaReport(try Fixture.data("quota_report_no_hosts"))
        }
        #expect(throws: QueryError.malformedOutput(detail: "record without bucket")) {
            try ContractDecoder.quotaReport(try Fixture.data("quota_report_window_without_bucket"))
        }
    }

    @Test("unknown window kinds and statuses from a newer CLI stay visible")
    func unknownValues() {
        #expect(QuotaWindowKind.from("monthly") == .other("monthly"))
        #expect(QuotaWindowKind.from(nil) == .missing)
        #expect(QuotaReportedStatus.from("throttled") == .other("throttled"))
        #expect(QuotaReportedStatus.from("") == .missing)
    }
}

@Suite("Quota rows")
struct QuotaRowTests {
    @Test("rows keep each window and each Antigravity bucket separate, Gemini before the shared bucket")
    func rowOrder() throws {
        let rows = try fixtureRows()
        #expect(rows.map(\.id) == [
            "claude/seven_day", "claude/five_hour",
            "codex/secondary",
            "antigravity/gemini-weekly", "antigravity/gemini/flash-lite", "antigravity/claude_gpt.shared", "antigravity/pool_x",
        ])
    }

    @Test("a host with no stored window is its own not-captured row with a reason")
    func notCaptured() throws {
        let rows = try ContractDecoder.quotaReport(try Fixture.data("quota_report_missing_host")).rows
        #expect(rows.map(\.id) == ["claude", "codex", "antigravity"])
        for row in rows {
            #expect(row.state(at: readAt) == .notCaptured)
            #expect(!QuotaLabel.notCapturedReason(host: row.host).isEmpty)
        }
        #expect(QuotaLabel.notCapturedReason(host: "codex").contains("never runs Codex"))
    }

    @Test("each status is distinct at read time")
    func statesAtReadTime() throws {
        let rows = try fixtureRows()
        #expect(try row(rows, "claude/seven_day").state(at: readAt)
            == .current(remainingPercent: 36.5, resetsAt: date("2026-12-14T10:00:00Z")))
        #expect(try row(rows, "codex/secondary").state(at: readAt) == .stale(capturedAt: date("2026-12-10T20:00:00Z")))
        #expect(try row(rows, "antigravity/claude_gpt.shared").state(at: readAt) == .partial(remainingPercent: 35, resetsAt: nil))
        #expect(try row(rows, "antigravity/pool_x").state(at: readAt) == .partial(remainingPercent: nil, resetsAt: date("2026-12-12T09:00:00Z")))
        #expect(try row(rows, "antigravity/gemini/flash-lite").state(at: readAt) == .disabled)
    }

    @Test("a window that resets while the app is open becomes expired, not current")
    func expiresAfterReset() throws {
        let fiveHour = try row(try fixtureRows(), "claude/five_hour")
        #expect(fiveHour.state(at: date("2026-12-11T10:59:00Z")) == .current(remainingPercent: 58, resetsAt: date("2026-12-11T11:00:00Z")))
        #expect(fiveHour.state(at: date("2026-12-11T11:00:00Z")) == .expired(resetAt: date("2026-12-11T11:00:00Z")))
    }

    @Test("a capture that ages past the stale threshold after the read becomes stale")
    func agesIntoStale() throws {
        let weekly = try row(try fixtureRows(), "claude/seven_day")
        // Captured 08:58, threshold 6 h.
        #expect(weekly.state(at: date("2026-12-11T14:57:00Z")) == .current(remainingPercent: 36.5, resetsAt: date("2026-12-14T10:00:00Z")))
        #expect(weekly.state(at: date("2026-12-11T14:59:00Z")) == .stale(capturedAt: date("2026-12-11T08:58:00Z")))
    }

    @Test("an unknown or missing status is not shown as current")
    func unrecognized() {
        let host = QuotaHostRecord(host: "codex", status: .value("mixed"), windows: [])
        let report = QuotaReport(generatedAt: .date(readAt), staleAfterSeconds: .reported(21600), hosts: [host])
        for (status, expected) in [
            (QuotaReportedStatus.other("throttled"), QuotaRowState.unrecognized(status: "throttled")),
            (.missing, .unrecognized(status: nil)),
        ] {
            let window = QuotaWindowRecord(
                host: "codex", bucket: "primary", windowKind: .weekly, status: status,
                remainingPercent: .reported(50), resetsAt: .date(date("2026-12-14T00:00:00Z")), capturedAt: .date(readAt)
            )
            let row = QuotaRow(host: host, content: .window(window, isBinding: false), report: report)
            #expect(row.state(at: readAt) == expected)
        }
    }

    @Test("a current status with a value missing is partial, never current")
    func currentWithoutValuesIsPartial() {
        let host = QuotaHostRecord(host: "claude", status: .value("current"), windows: [])
        let report = QuotaReport(generatedAt: .date(readAt), staleAfterSeconds: .reported(21600), hosts: [host])
        let window = QuotaWindowRecord(host: "claude", bucket: "seven_day", windowKind: .weekly, status: .current,
                                       remainingPercent: .reported(10), resetsAt: .missing, capturedAt: .date(readAt))
        let row = QuotaRow(host: host, content: .window(window, isBinding: true), report: report)
        #expect(row.state(at: readAt) == .partial(remainingPercent: 10, resetsAt: nil))
        #expect(QuotaFormat.status(row.state(at: readAt)) == "Partial: reset time unknown")
    }
}

@Suite("Quota labels")
struct QuotaLabelTests {
    @Test("providers and Antigravity bucket families get plain labels without the host name")
    func titles() throws {
        let rows = try fixtureRows()
        #expect(try row(rows, "claude/seven_day").label.title == "Claude Code")
        #expect(try row(rows, "codex/secondary").label.title == "Codex CLI")
        #expect(try row(rows, "antigravity/gemini-weekly").label.title == "Gemini")
        #expect(try row(rows, "antigravity/gemini/flash-lite").label.title == "Gemini")
        #expect(try row(rows, "antigravity/claude_gpt.shared").label.title == "Claude / GPT shared")
        // An undocumented bucket keeps its own ID instead of being guessed.
        #expect(try row(rows, "antigravity/pool_x").label.title == "pool_x")
        for row in rows where row.host == "antigravity" {
            #expect(!row.label.title.localizedCaseInsensitiveContains("antigravity"))
            #expect(!row.label.title.contains("AG"))
        }
    }

    @Test("the window label is the kind the host reported, never a uniform weekly label")
    func windowLabels() {
        #expect(QuotaLabel.window(.weekly) == "Weekly window")
        #expect(QuotaLabel.window(.fiveHour) == "5-hour window")
        #expect(QuotaLabel.window(.unclassified) == "Window length not reported")
        #expect(QuotaLabel.window(.other("monthly")) == "Window: monthly")
    }

    @Test("binding is shown for Claude Code and Codex, not across Antigravity's separate pools")
    func binding() throws {
        let rows = try fixtureRows()
        #expect(try row(rows, "claude/seven_day").showsBinding(at: readAt))
        #expect(try !row(rows, "claude/five_hour").showsBinding(at: readAt))
        #expect(rows.filter { $0.host == "antigravity" }.allSatisfy { !$0.showsBinding(at: readAt) })
        // Once the binding window is stale or expired it no longer binds.
        #expect(try !row(rows, "claude/seven_day").showsBinding(at: date("2026-12-11T15:00:00Z")))
        #expect(try !row(rows, "claude/seven_day").showsBinding(at: date("2026-12-14T10:00:00Z")))
    }

    @Test("time remaining and local date-time formatting")
    func formatting() {
        let now = date("2026-12-11T09:00:00Z")
        #expect(QuotaFormat.timeRemaining(until: date("2026-12-14T13:30:00Z"), from: now) == "3d 4h")
        #expect(QuotaFormat.timeRemaining(until: date("2026-12-11T11:05:00Z"), from: now) == "2h 5m")
        #expect(QuotaFormat.timeRemaining(until: date("2026-12-11T09:07:30Z"), from: now) == "7m")
        #expect(QuotaFormat.timeRemaining(until: date("2026-12-11T09:00:30Z"), from: now) == "under 1m")
        let tokyo = QuotaFormat.localDateTime(date("2026-12-14T10:00:00Z"), timeZone: TimeZone(identifier: "Asia/Tokyo")!, locale: Locale(identifier: "en_US"))
        #expect(tokyo.contains("Dec 14, 2026"))
        #expect(tokyo.contains("7:00"))
        let posix = Locale(identifier: "en_US_POSIX")
        #expect(QuotaFormat.percent(36.5, locale: posix) == "36.5%")
        #expect(QuotaFormat.percent(0, locale: posix) == "0%")
        #expect(QuotaFormat.percent(0.04, locale: posix) == "<1%")
        #expect(QuotaFormat.percent(99.96, locale: posix) == ">99%")
        #expect(QuotaFormat.percent(100, locale: posix) == "100%")
        #expect(QuotaFormat.percent(12.34, locale: posix) == "12.3%")
    }
}

@Suite("Quota adapter and model")
struct QuotaAdapterTests {
    @Test("the adapter runs only the stored-snapshot read and refuses a missing store before launch")
    func adapter() async throws {
        let runner = RecordingRunner(stdout: try Fixture.data("quota_report"))
        let report = try await makeAdapter(runner: runner).quotaReport()
        #expect(report.hosts.count == 3)
        #expect(runner.requests.map(\.arguments) == [["report", "quota", "--json", "--db-path", TestPaths.store]])

        let idle = RecordingRunner(stdout: Data())
        await #expect(throws: QueryError.storeMissing(path: TestPaths.store)) {
            try await makeAdapter(runner: idle, storeExists: false).quotaReport()
        }
        #expect(idle.requests.isEmpty)
    }

    @MainActor
    @Test("the Quota section lists rows, filters locally, and shows the selected row")
    func model() async throws {
        let report = try ContractDecoder.quotaReport(try Fixture.data("quota_report"))
        let fake = FakeQuerying(.init(quota: .success(report)))
        let model = BrowserModel(adapter: fake, section: .quota)
        model.start()
        await model.listTask?.value
        let content = try #require(model.current.list.value)
        #expect(content.items.count == 7)
        #expect(content.completeness == .complete)
        #expect(content.readAt == .date(readAt))

        model.select("quota:antigravity/gemini-weekly")
        await model.detailTask?.value
        guard case let .loaded(.quota(selected)) = model.detail else {
            Issue.record("expected quota detail, got \(model.detail)")
            return
        }
        #expect(selected.label.title == "Gemini")

        model.searchText = "gemini"
        model.submitSearch()
        await model.listTask?.value
        await model.detailTask?.value
        #expect(model.current.list.value?.items.map(\.id) == ["quota:antigravity/gemini-weekly", "quota:antigravity/gemini/flash-lite"])
        #expect(fake.calls.withLock { $0 }.filter { $0 == "quota" }.count == 2)

        // A failed read is its own state and keeps no rows.
        fake.update { $0.quota = .failure(.timedOut(seconds: 5)) }
        model.refresh()
        await model.listTask?.value
        #expect(model.current.list == .failed(.timedOut(seconds: 5)))
    }
}
