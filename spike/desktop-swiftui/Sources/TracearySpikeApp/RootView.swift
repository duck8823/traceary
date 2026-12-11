import AppKit
import SwiftTerm
import SwiftUI

/// Shell: NavigationSplitView + toolbar. Liquid Glass is applied only to the
/// control layer (sidebar and toolbar get the system glass on macOS 26; the
/// sidebar status pill uses `glassEffect`). Terminal and diff content is opaque.
struct RootView: View {
    @ObservedObject var model = SpikeModel.shared

    var body: some View {
        NavigationSplitView {
            List(Pane.allCases, selection: $model.pane) { pane in
                Label(pane.rawValue, systemImage: pane == .terminals ? "terminal" : "doc.text.magnifyingglass")
                    .tag(pane)
            }
            .navigationSplitViewColumnWidth(min: 160, ideal: 180)
            .safeAreaInset(edge: .bottom) {
                GlassEffectContainer {
                    Text("\(model.sessions.filter(\.connected).count)/3 PTYs")
                        .font(.caption.monospacedDigit())
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .glassEffect(.regular, in: .capsule)
                        .accessibilityLabel("\(model.sessions.filter(\.connected).count) of 3 terminals connected")
                }
                .padding(10)
            }
        } detail: {
            Group {
                switch model.pane ?? .terminals {
                case .terminals: TerminalsPane(model: model)
                case .diff: DiffPane(model: model)
                }
            }
            .background(Color(nsColor: .textBackgroundColor)) // opaque content layer
        }
        .toolbar {
            ToolbarItem(placement: .principal) {
                Picker("Diff view", selection: $model.diffCandidate) {
                    ForEach(DiffCandidate.allCases) { Text($0.title).tag($0) }
                }
                .pickerStyle(.segmented)
                .disabled(model.pane != .diff)
            }
            ToolbarItem(placement: .primaryAction) {
                Button("Respawn", systemImage: "arrow.clockwise") { model.spawnDefault() }
                    .help("Restart the fixture children")
            }
        }
        .navigationTitle("Traceary Spike")
        .onAppear { StartupProbe.rootAppeared() }
        .background(WindowAccessor { SpikeModel.shared.window = $0 })
    }
}

struct TerminalsPane: View {
    @ObservedObject var model: SpikeModel

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(model.sessions, id: \.index) { s in
                VStack(alignment: .leading, spacing: 2) {
                    HStack {
                        Text("Terminal \(s.index + 1)").font(.caption).foregroundStyle(.secondary)
                        if !s.connected {
                            Text(s.spawnError ?? "disconnected: \(s.disconnectReason ?? "not started")")
                                .font(.caption).foregroundStyle(.red)
                                .accessibilityLabel("Terminal \(s.index + 1) disconnected")
                        }
                    }
                    TerminalHost(view: s.view)
                        .frame(width: model.terminalSize.width, height: model.terminalSize.height)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(12)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

struct DiffPane: View {
    @ObservedObject var model: SpikeModel

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("Preview \(model.diff.preview.count) of \(model.diff.inputLineCount) lines — \(model.diffCandidate.title)")
                .font(.caption).foregroundStyle(.secondary).padding(8)
            switch model.diffCandidate {
            case .b1: DiffListView(lines: model.diff.preview).background(DiffFrameAnchor(candidate: "B1")).id("B1")
            case .b2: DiffTextView(lines: model.diff.preview).background(DiffFrameAnchor(candidate: "B2")).id("B2")
            }
        }
        .onAppear { DiffScrollProbe.activeCandidate = model.diffCandidate.rawValue }
        .onChange(of: model.diffCandidate) { _, c in DiffScrollProbe.activeCandidate = c.rawValue }
        .onDisappear { DiffScrollProbe.activeCandidate = nil }
    }
}

/// Hosts an existing TerminalView; sessions own the views so switching panes
/// never recreates a terminal.
struct TerminalHost: NSViewRepresentable {
    let view: TerminalView
    func makeNSView(context: Context) -> TerminalView { view }
    func updateNSView(_ nsView: TerminalView, context: Context) {}
}

struct WindowAccessor: NSViewRepresentable {
    let onWindow: (NSWindow) -> Void
    func makeNSView(context: Context) -> NSView {
        let v = NSView()
        DispatchQueue.main.async { if let w = v.window { onWindow(w) } }
        return v
    }
    func updateNSView(_ nsView: NSView, context: Context) {
        if let w = nsView.window { onWindow(w) }
    }
}

/// A plain view behind a diff candidate, sharing its frame, so the readiness
/// handshake can report whether that candidate is mounted and where it is on
/// screen (for the scroll event location).
struct DiffFrameAnchor: NSViewRepresentable {
    let candidate: String

    final class Anchor: NSView {
        var candidate = ""
        override func hitTest(_ point: NSPoint) -> NSView? { nil } // never takes events
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            MainActor.assumeIsolated {
                if window != nil {
                    SpikeModel.shared.diffAnchors[candidate] = WeakView(self)
                } else if SpikeModel.shared.diffAnchors[candidate]?.view === self {
                    SpikeModel.shared.diffAnchors[candidate] = nil
                }
            }
        }
    }

    func makeNSView(context: Context) -> Anchor {
        let v = Anchor()
        v.candidate = candidate
        return v
    }

    func updateNSView(_ nsView: Anchor, context: Context) {}
}

struct WeakView {
    weak var view: NSView?
    init(_ view: NSView) { self.view = view }
}
