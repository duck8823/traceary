import AppKit
import SpikeCore
import SwiftUI

/// 100,000 generated diff input lines, pre-split; the preview is the first 5,000.
struct DiffDocument {
    let inputLineCount: Int
    let preview: [String]

    static func load() -> DiffDocument {
        let bytes: [UInt8]
        if let url = Bundle.main.url(forResource: "diff-input", withExtension: "txt"), let data = try? Data(contentsOf: url) {
            bytes = Array(data)
        } else {
            bytes = Fixtures.diffInput() // `swift run` without a bundle
        }
        var lines = bytes.split(separator: 0x0A, omittingEmptySubsequences: false)
        if lines.last?.isEmpty == true { lines.removeLast() }
        let preview = lines.prefix(Fixtures.diffPreviewLines).map { String(decoding: $0, as: UTF8.self) }
        return DiffDocument(inputLineCount: lines.count, preview: preview)
    }

    static let rowHeight: CGFloat = 16
    static let font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)

    static func color(for line: String) -> NSColor {
        switch line.first {
        case "+": return .systemGreen
        case "-": return .systemRed
        case "@": return .systemBlue
        default: return .labelColor
        }
    }
}

/// B1: SwiftUI LazyVStack of pre-split lines in a ScrollView.
struct DiffListView: View {
    let lines: [String]

    var body: some View {
        ScrollView(.vertical) {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(lines.indices, id: \.self) { i in
                    Text(lines[i])
                        .font(Font(DiffDocument.font))
                        .foregroundStyle(Color(nsColor: DiffDocument.color(for: lines[i])))
                        .frame(maxWidth: .infinity, minHeight: DiffDocument.rowHeight, maxHeight: DiffDocument.rowHeight, alignment: .leading)
                        .padding(.horizontal, 8)
                        .accessibilityLabel("Diff line \(i + 1): \(lines[i])")
                }
            }
        }
        .onScrollGeometryChange(for: Int.self) { geo in
            Int(max(0, geo.contentOffset.y + geo.contentInsets.top) / DiffDocument.rowHeight)
        } action: { _, row in
            DiffScrollProbe.firstVisibleRowChanged(row, candidate: DiffCandidate.b1.rawValue)
        }
        .background(Color(nsColor: .textBackgroundColor))
    }
}

/// B2: AppKit NSTextView on TextKit 2 with per-line attributes.
struct DiffTextView: NSViewRepresentable {
    let lines: [String]

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true
        scroll.drawsBackground = true
        scroll.backgroundColor = .textBackgroundColor
        let text = NSTextView(usingTextLayoutManager: true)
        text.isEditable = false
        text.isSelectable = true
        text.drawsBackground = true
        text.backgroundColor = .textBackgroundColor
        text.isVerticallyResizable = true
        text.autoresizingMask = [.width]
        text.textContainer?.widthTracksTextView = true
        text.textContainerInset = NSSize(width: 8, height: 0)
        text.setAccessibilityLabel("Diff preview")

        let para = NSMutableParagraphStyle()
        para.minimumLineHeight = DiffDocument.rowHeight
        para.maximumLineHeight = DiffDocument.rowHeight
        let storage = NSMutableAttributedString()
        for line in lines {
            storage.append(NSAttributedString(string: line + "\n", attributes: [
                .font: DiffDocument.font, .foregroundColor: DiffDocument.color(for: line), .paragraphStyle: para,
            ]))
        }
        text.textStorage?.setAttributedString(storage)
        scroll.documentView = text

        scroll.contentView.postsBoundsChangedNotifications = true
        context.coordinator.observe(scroll.contentView)
        return scroll
    }

    func updateNSView(_ nsView: NSScrollView, context: Context) {}

    final class Coordinator {
        private var token: NSObjectProtocol?
        private var lastRow = -1

        func observe(_ clip: NSClipView) {
            token = NotificationCenter.default.addObserver(forName: NSView.boundsDidChangeNotification, object: clip, queue: .main) { [weak self] note in
                guard let self, let clip = note.object as? NSClipView else { return }
                let row = Int(max(0, clip.bounds.origin.y) / DiffDocument.rowHeight)
                guard row != self.lastRow else { return }
                self.lastRow = row
                MainActor.assumeIsolated {
                    DiffScrollProbe.firstVisibleRowChanged(row, candidate: DiffCandidate.b2.rawValue)
                }
            }
        }

        deinit { if let token { NotificationCenter.default.removeObserver(token) } }
    }
}
