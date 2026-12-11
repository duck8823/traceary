import Foundation

/// Synthetic fixtures fixed by the protocol. No transcript or real terminal
/// content is used anywhere in the spike.
public enum Fixtures {
    /// `cafe` U+0301, space, `か` U+3099. UTF-16 length 8, UTF-8 13 bytes.
    public static let pasteBytes: [UInt8] = [0x63, 0x61, 0x66, 0x65, 0xCC, 0x81, 0x20, 0xE3, 0x81, 0x8B, 0xE3, 0x82, 0x99]

    public static var pasteString: String { String(decoding: pasteBytes, as: UTF8.self) }

    public static let osc52Payload = "traceary-spike-osc52-probe"

    /// OSC 52 clipboard write the fixture emits; the app must not let it reach
    /// the pasteboard.
    public static var osc52Bytes: [UInt8] {
        Array("\u{1B}]52;c;\(Data(osc52Payload.utf8).base64EncodedString())\u{07}".utf8)
    }

    // MARK: TUI fixture

    /// One row of the TUI fixture: the row number (1-based) and its content
    /// after `CUP row;1`.
    struct TUIRow { let row: Int; let content: String }

    static let tuiRows: [TUIRow] = [
        TUIRow(row: 1, content: "┌──────────┐"),
        TUIRow(row: 2, content: "│ 日本語 │"),
        TUIRow(row: 3, content: "cafe\u{0301} \u{304B}\u{3099}"),
        TUIRow(row: 4, content: "\u{1F469}\u{200D}\u{1F469}\u{200D}\u{1F467}X"),
        TUIRow(row: 5, content: "\u{1B}[38;5;196mR256\u{1B}[0m"),
        TUIRow(row: 6, content: "\u{1B}[38;2;0;128;255mTRUE\u{1B}[48;2;32;32;32mBG\u{1B}[0m"),
        TUIRow(row: 7, content: "└──────────┘"),
    ]

    /// Alternate screen, clear, then each row by absolute cursor position.
    public static var tuiBytes: [UInt8] {
        var s = "\u{1B}[?1049h\u{1B}[2J\u{1B}[H"
        for r in tuiRows { s += "\u{1B}[\(r.row);1H" + r.content }
        s += "\u{1B}[12;1H"
        return Array(s.utf8)
    }

    /// Expected cell of the TUI grid. `text` is "" for the trailing half of a
    /// wide cell. Colours use the neutral form `default`, `ansi256:N`,
    /// `rgb:R,G,B`.
    public struct ExpectedCell: Codable, Sendable, Equatable {
        public var row: Int // 0-based screen row
        public var col: Int // 0-based column
        public var text: String
        public var width: Int
        public var fg: String?
        public var bg: String?
    }

    public struct ExpectedGrid: Codable, Sendable, Equatable {
        public var cols: Int
        public var rows: Int
        public var alternateScreen: Bool
        /// Cells that must match; all other cells of rows 0...6 must be blank.
        public var cells: [ExpectedCell]
    }

    /// Hand-written expectation (Unicode 15 widths: CJK and the emoji ZWJ
    /// sequence are one wide cell; combining marks join the previous cell).
    public static var tuiExpected: ExpectedGrid {
        var cells: [ExpectedCell] = []
        func put(_ row: Int, _ col: Int, _ text: String, width: Int = 1, fg: String? = nil, bg: String? = nil) {
            cells.append(ExpectedCell(row: row, col: col, text: text, width: width, fg: fg, bg: bg))
        }
        func line(_ row: Int, _ items: [(String, Int)]) {
            var col = 0
            for (text, w) in items {
                put(row, col, text, width: w)
                if w == 2 { put(row, col + 1, "", width: 0) }
                col += w
            }
        }
        line(0, [("┌", 1)] + Array(repeating: ("─", 1), count: 10) + [("┐", 1)])
        line(1, [("│", 1), (" ", 1), ("日", 2), ("本", 2), ("語", 2), (" ", 1), ("│", 1)])
        line(2, [("c", 1), ("a", 1), ("f", 1), ("e\u{0301}", 1), (" ", 1), ("\u{304B}\u{3099}", 2)])
        line(3, [("\u{1F469}\u{200D}\u{1F469}\u{200D}\u{1F467}", 2), ("X", 1)])
        for (i, ch) in "R256".enumerated() { put(4, i, String(ch), fg: "ansi256:196") }
        for (i, ch) in "TRUE".enumerated() { put(5, i, String(ch), fg: "rgb:0,128,255") }
        for (i, ch) in "BG".enumerated() { put(5, 4 + i, String(ch), fg: "rgb:0,128,255", bg: "rgb:32,32,32") }
        line(6, [("└", 1)] + Array(repeating: ("─", 1), count: 10) + [("┘", 1)])
        return ExpectedGrid(cols: 80, rows: 12, alternateScreen: true, cells: cells)
    }

    // MARK: Diff input

    public static let diffInputLines = 100_000
    public static let diffPreviewLines = 5_000

    /// 100,000 deterministic unified-diff lines (LF separated, trailing LF).
    public static func diffInput(lines: Int = diffInputLines) -> [UInt8] {
        var out: [UInt8] = []
        out.reserveCapacity(lines * 64)
        out.append(contentsOf: Array("--- a/spike/generated.txt\n+++ b/spike/generated.txt\n".utf8))
        var n = 2
        var old = 1, new = 1
        var hunk = 0
        while n < lines {
            if (n - 2) % 50 == 0 {
                out.append(contentsOf: Array("@@ -\(old),40 +\(new),41 @@ hunk \(hunk)\n".utf8))
                hunk += 1
            } else {
                let kind = (n * 7919) % 10
                let prefix: String
                switch kind {
                case 0, 1: prefix = "-"; old += 1
                case 2, 3, 4: prefix = "+"; new += 1
                default: prefix = " "; old += 1; new += 1
                }
                out.append(contentsOf: Array(String(format: "%@ line %06d value=%08x text for the spike diff preview\n", prefix, n, UInt32(truncatingIfNeeded: n &* 2_654_435_761)).utf8))
            }
            n += 1
        }
        return out
    }
}
