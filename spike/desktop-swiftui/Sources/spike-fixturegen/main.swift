// Fixture generator: writes every fixture input into an output directory and
// prints the SHA-256 of each, for the run header. Deterministic.
//
//   spike-fixturegen <output-dir>
import Foundation
import SpikeCore

let outDir = URL(fileURLWithPath: CommandLine.arguments.dropFirst().first ?? "build/fixtures", isDirectory: true)
try FileManager.default.createDirectory(at: outDir, withIntermediateDirectories: true)

var manifest: [String: String] = [:]

func emit(_ name: String, _ bytes: [UInt8]) throws {
    try Data(bytes).write(to: outDir.appendingPathComponent(name))
    let digest = sha256Hex(bytes)
    manifest[name] = digest
    print("\(digest)  \(name)  (\(bytes.count) bytes)")
}

try emit("paste.bin", Fixtures.pasteBytes)
try emit("tui.bin", Fixtures.tuiBytes)
try emit("osc52.bin", Fixtures.osc52Bytes)
let expected = try JSONEncoder.sorted.encode(Fixtures.tuiExpected)
try emit("tui-expected.json", Array(expected))
let diff = Fixtures.diffInput()
try emit("diff-input.txt", diff)
let lines = diff.split(separator: 0x0A, omittingEmptySubsequences: false).dropLast()
precondition(lines.count == Fixtures.diffInputLines, "diff input has \(lines.count) lines")

// The load streams are 60 MiB each; they are generated in the fixture child
// on the fly, so only their digests are recorded here.
for t in 0..<3 {
    let name = "load-terminal-\(t + 1).stream"
    let digest = LoadGenerator.streamDigest(terminal: t)
    manifest[name] = digest
    print("\(digest)  \(name)  (\(LoadGenerator.totalBytes) bytes, 1 MiB/s x \(LoadGenerator.durationSeconds) s, generated)")
}

let manifestData = try JSONEncoder.sorted.encode(manifest)
try manifestData.write(to: outDir.appendingPathComponent("fixture-hashes.json"))
print("manifest: \(outDir.appendingPathComponent("fixture-hashes.json").path)")

extension JSONEncoder {
    static var sorted: JSONEncoder {
        let e = JSONEncoder()
        e.outputFormatting = [.sortedKeys, .prettyPrinted]
        return e
    }
}
