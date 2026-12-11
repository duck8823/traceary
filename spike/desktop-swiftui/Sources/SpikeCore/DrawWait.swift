/// Echoed input waiting for the terminal draw that shows it. An item is drawn
/// once the view's render count exceeds the count read *before* its echo was
/// fed. The check runs on every frame hook and also right when the echo is
/// registered, because the draw may already have happened by then (the frame
/// hook fired while nothing was waiting); an idle terminal makes no later draw,
/// so waiting for the next one lost the sample (self-check "noReply" in runs 1
/// and 3).
public struct DrawWait<Item> {
    private var waiting: [(item: Item, rendersBeforeFeed: Int)] = []

    public init() {}

    public var count: Int { waiting.count }

    public mutating func add(_ item: Item, rendersBeforeFeed: Int) {
        waiting.append((item, rendersBeforeFeed))
    }

    /// Removes and returns the items drawn by `renders`, in arrival order.
    public mutating func resolve(renders: Int) -> [Item] {
        let drawn = waiting.filter { renders > $0.rendersBeforeFeed }.map(\.item)
        waiting.removeAll { renders > $0.rendersBeforeFeed }
        return drawn
    }

    public mutating func removeAll() { waiting.removeAll() }
}
