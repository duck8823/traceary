import AppKit
import SwiftUI
import TracearyDesktopCore

@main
struct TracearyDesktopApp: App {
    @State private var model = BrowserModel(adapter: AdapterFactory.make())

    var body: some Scene {
        Window("Traceary", id: "main") {
            RootView(model: model)
                .frame(minWidth: 760, minHeight: 440)
                .task { model.start() }
        }
        .defaultSize(width: 1180, height: 760)
        .commands {
            // Standard View-menu commands: Toggle Sidebar (⌃⌘S) and Toggle
            // Inspector (⌃⌘I) come from the system.
            SidebarCommands()
            InspectorCommands()
            CommandGroup(after: .sidebar) {
                Button("Refresh") { model.refresh() }
                    .keyboardShortcut("r", modifiers: .command)
            }
            CommandGroup(replacing: .newItem) {}
        }

        Settings {
            SettingsView(model: model)
        }
    }
}

/// Builds the CLI adapter from the user's settings.
enum AdapterFactory {
    static func make(defaults: UserDefaults = .standard) -> CLIQueryAdapter {
        CLIQueryAdapter(settings: DesktopSettings.from(defaults))
    }
}
