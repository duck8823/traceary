import Foundation

/// The sidebar sections of the read-only shell.
public enum SidebarSection: String, CaseIterable, Identifiable, Sendable {
    case history
    case audit
    case memory
    case quota

    public var id: String { rawValue }

    public var title: String {
        switch self {
        case .history: "History"
        case .audit: "Audit"
        case .memory: "Memory candidates"
        case .quota: "Quota"
        }
    }

    public var systemImage: String {
        switch self {
        case .history: "clock.arrow.circlepath"
        case .audit: "terminal"
        case .memory: "tray.full"
        case .quota: "gauge.with.dots.needle.33percent"
        }
    }
}

/// One row of the list column.
public enum ListItem: Identifiable, Equatable, Sendable {
    case event(EventRecord)
    case session(SessionHit)
    case memory(MemoryCandidate)
    case quota(QuotaRow)

    public var id: String {
        switch self {
        case let .event(event): "event:\(event.id)"
        case let .session(session): "session:\(session.id)"
        case let .memory(memory): "memory:\(memory.id)"
        case let .quota(row): "quota:\(row.id)"
        }
    }
}

/// Where the list rows came from.
public enum ListSource: Equatable, Sendable {
    case recent
    case search(String)
}

public struct ListContent: Equatable, Sendable {
    public let items: [ListItem]
    public let completeness: Completeness
    public let source: ListSource
    /// When the CLI evaluated the read, for reads that report it (Quota).
    public let readAt: Timestamp

    public init(items: [ListItem], completeness: Completeness, source: ListSource, readAt: Timestamp = .missing) {
        self.items = items
        self.completeness = completeness
        self.source = source
        self.readAt = readAt
    }
}

/// A load's lifecycle. `empty` is its own state: a successful read that
/// returned no rows is never shown as an error, and an error never as empty.
/// It carries the completeness of the read, because "nothing in the first N
/// records" is not "nothing at all".
public enum LoadState<Value: Equatable & Sendable>: Equatable, Sendable {
    case idle
    case loading
    case empty(ListSource, Completeness)
    case loaded(Value)
    case failed(QueryError)

    public var value: Value? {
        if case let .loaded(value) = self { return value }
        return nil
    }
}

/// Per-section list state. Kept per section so switching sections, collapsing
/// columns or refreshing never loses the selection.
public struct SectionState: Equatable, Sendable {
    public var list: LoadState<ListContent> = .idle
    public var isRefreshing = false
    public var selection: ListItem.ID?
    /// The submitted search; `nil` shows recent records.
    public var query: String?

    public init() {}
}

public enum DetailContent: Equatable, Sendable {
    case event(EventDetail)
    /// A refinement hit plus a bounded page of the session's events.
    case session(SessionHit, events: Page<EventRecord>)
    case memory(MemoryCandidate)
    case quota(QuotaRow)
}

public enum DetailState: Equatable, Sendable {
    case noSelection
    case loading
    case loaded(DetailContent)
    case failed(QueryError)
    /// The selected row is not in the latest list (it may have been accepted,
    /// rejected or aged out). The selection is kept; nothing is invented.
    case selectionNotInList(ListItem.ID)
}
