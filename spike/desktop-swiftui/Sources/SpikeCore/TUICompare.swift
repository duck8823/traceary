import Foundation

/// TUI fixture comparison of an app buffer dump against the expected grid.
public enum TUICompare {
    public static func compare(expected: Fixtures.ExpectedGrid, dump: [String: Any]) -> [String] {
        var out: [String] = []
        if dump.int("cols") != expected.cols || dump.int("rows") != expected.rows {
            out.append("grid \(dump.int("cols") ?? -1)x\(dump.int("rows") ?? -1) != \(expected.cols)x\(expected.rows)")
        }
        if dump.bool("alternateScreen") != expected.alternateScreen { out.append("alternateScreen=\(dump.bool("alternateScreen") ?? false)") }
        let cells = dump["cells"] as? [[String: Any]] ?? []
        var got: [String: [String: Any]] = [:]
        for c in cells { got["\(c.int("row") ?? -1),\(c.int("col") ?? -1)"] = c }
        var expectedKeys = Set<String>()
        for e in expected.cells {
            let key = "\(e.row),\(e.col)"
            expectedKeys.insert(key)
            let g = got[key]
            let text = g?.str("text") ?? ""
            let width = g?.int("width") ?? (e.width == 0 ? 0 : 1)
            if text != e.text || (g != nil && width != e.width) {
                out.append("(\(key)) text=\(text.unicodeScalars.map { String($0.value, radix: 16) }) width=\(width) expected=\(e.text.unicodeScalars.map { String($0.value, radix: 16) }) width=\(e.width)")
            }
            if let fg = e.fg, g?.str("fg") != fg { out.append("(\(key)) fg=\(g?.str("fg") ?? "nil") expected \(fg)") }
            if let bg = e.bg, g?.str("bg") != bg { out.append("(\(key)) bg=\(g?.str("bg") ?? "nil") expected \(bg)") }
        }
        for (key, c) in got where !expectedKeys.contains(key) {
            let row = c.int("row") ?? 99
            if row <= 6, let t = c.str("text"), !t.isEmpty, t != " " { out.append("(\(key)) unexpected \(t.debugDescription)") }
        }
        return out
    }

    public static func text(of grid: Fixtures.ExpectedGrid) -> String {
        let rows = Dictionary(grouping: grid.cells, by: \.row)
        return (0..<grid.rows).map { r in
            (rows[r] ?? []).sorted { $0.col < $1.col }.map(\.text).joined()
        }.joined(separator: "\n")
    }

    /// Trailing whitespace per line and trailing empty lines removed.
    public static func normalize(_ s: String) -> String {
        var lines = s.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false)
            .map { String($0.reversed().drop(while: { $0 == " " }).reversed()) }
        while lines.last?.isEmpty == true { lines.removeLast() }
        return lines.joined(separator: "\n")
    }
}


public extension Dictionary where Key == String, Value == Any {
    func u64(_ k: String) -> UInt64? {
        if let n = self[k] as? NSNumber { return n.uint64Value }
        return nil
    }
    func int(_ k: String) -> Int? { (self[k] as? NSNumber)?.intValue }
    func i64(_ k: String) -> Int64? { (self[k] as? NSNumber)?.int64Value }
    func double(_ k: String) -> Double? { (self[k] as? NSNumber)?.doubleValue }
    func bool(_ k: String) -> Bool? { (self[k] as? NSNumber)?.boolValue }
    func str(_ k: String) -> String? { self[k] as? String }
}
