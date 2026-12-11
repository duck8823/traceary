// swift-tools-version: 6.2
// SwiftUI Desktop spike (branch spike/desktop-swiftui, never merged).
// Protocol: docs/research/desktop-swiftui-spike-protocol.md (baseline 717bf5e2).
import PackageDescription

let package = Package(
    name: "TracearyDesktopSpike",
    platforms: [.macOS("26.0")],
    products: [
        .executable(name: "TracearySpike", targets: ["TracearySpikeApp"]),
        .executable(name: "spike-fixture", targets: ["spike-fixture"]),
        .executable(name: "spike-fixturegen", targets: ["spike-fixturegen"]),
        .executable(name: "spike-harness", targets: ["spike-harness"]),
    ],
    dependencies: [
        // Maintainer-approved for this spike only (MIT). Pinned exactly: a new
        // resolved version starts a new cohort.
        .package(url: "https://github.com/migueldeicaza/SwiftTerm", exact: "1.99.6"),
    ],
    targets: [
        .target(name: "SpikeCore", swiftSettings: [.swiftLanguageMode(.v6)]),
        .executableTarget(
            name: "TracearySpikeApp",
            dependencies: ["SpikeCore", .product(name: "SwiftTerm", package: "SwiftTerm")],
            swiftSettings: [.swiftLanguageMode(.v5)]
        ),
        .executableTarget(name: "spike-fixture", dependencies: ["SpikeCore"], swiftSettings: [.swiftLanguageMode(.v5)]),
        .executableTarget(name: "spike-fixturegen", dependencies: ["SpikeCore"], swiftSettings: [.swiftLanguageMode(.v5)]),
        .executableTarget(name: "spike-harness", dependencies: ["SpikeCore"], swiftSettings: [.swiftLanguageMode(.v5)]),
        .testTarget(name: "SpikeCoreTests", dependencies: ["SpikeCore"], swiftSettings: [.swiftLanguageMode(.v6)]),
    ]
)
