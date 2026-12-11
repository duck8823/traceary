import AppKit
import SwiftUI

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationWillFinishLaunching(_ notification: Notification) {
        ControlClient.startIfRequested()
        InputTap.install()
        FrameHook.install()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        MainActor.assumeIsolated { SpikeModel.shared.spawnDefault() }
    }

    func applicationWillTerminate(_ notification: Notification) {
        MainActor.assumeIsolated { SpikeModel.shared.sessions.forEach { $0.terminate() } }
    }
}

struct TracearySpikeApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate

    var body: some Scene {
        Window("Traceary Spike", id: "main") {
            RootView()
        }
        .defaultSize(width: 1000, height: 760)
    }
}

TracearySpikeApp.main()
