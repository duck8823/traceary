import Testing
@testable import SpikeCore

@Suite("DrawWait")
struct DrawWaitTests {
    @Test("an echo whose draw already ran resolves at registration (run 1 and 3 race)")
    func drawBeforeRegistration() {
        var w = DrawWait<Int>()
        // Count read before feed was 4; the echo's draw ran (5) before the
        // main thread registered it, so the registration-time check resolves it.
        w.add(1, rendersBeforeFeed: 4)
        #expect(w.resolve(renders: 5) == [1])
        #expect(w.count == 0)
    }

    @Test("an echo not yet drawn waits for the next render")
    func waitsForDraw() {
        var w = DrawWait<Int>()
        w.add(1, rendersBeforeFeed: 4)
        #expect(w.resolve(renders: 4).isEmpty)
        #expect(w.count == 1)
        #expect(w.resolve(renders: 5) == [1])
    }

    @Test("only items fed before the draw resolve, in arrival order")
    func partial() {
        var w = DrawWait<Int>()
        w.add(1, rendersBeforeFeed: 2)
        w.add(2, rendersBeforeFeed: 3)
        w.add(3, rendersBeforeFeed: 5)
        #expect(w.resolve(renders: 4) == [1, 2])
        #expect(w.resolve(renders: 6) == [3])
    }
}
