// swift-tools-version: 6.2
// Traceary Desktop (D1, #2430): native, read-only macOS shell.
// The app reads the store only through allowlisted `traceary` CLI read
// commands; it never opens SQLite itself. See README.md.
import PackageDescription

let package = Package(
    name: "TracearyDesktop",
    platforms: [.macOS("26.0")],
    products: [
        .executable(name: "TracearyDesktop", targets: ["TracearyDesktop"]),
        .library(name: "TracearyDesktopCore", targets: ["TracearyDesktopCore"]),
    ],
    targets: [
        .target(
            name: "TracearyDesktopCore",
            swiftSettings: [.swiftLanguageMode(.v6)]
        ),
        .executableTarget(
            name: "TracearyDesktop",
            dependencies: ["TracearyDesktopCore"],
            swiftSettings: [.swiftLanguageMode(.v6)]
        ),
        .testTarget(
            name: "TracearyDesktopCoreTests",
            dependencies: ["TracearyDesktopCore"],
            resources: [.copy("Fixtures")],
            swiftSettings: [.swiftLanguageMode(.v6)]
        ),
    ]
)
