#!/usr/bin/env bash
# Builds the spike: Release SwiftPM products, fixtures (with hashes), and an
# ad-hoc signed, hardened-runtime, App Sandbox .app bundle under build/.
# Builds only; it never launches the app or runs the harness.
set -euo pipefail

SPIKE_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${SPIKE_DIR}"
OUT="${SPIKE_DIR}/build"
APP="${OUT}/TracearySpike.app"

# SwiftPM honours only the last --product flag, so build each product in turn.
for product in TracearySpike spike-fixture spike-fixturegen spike-harness; do
  swift build -c release --arch arm64 --product "${product}"
done
BIN="$(swift build -c release --arch arm64 --show-bin-path)"

echo "== fixtures"
rm -rf "${OUT}/fixtures"
"${BIN}/spike-fixturegen" "${OUT}/fixtures"

echo "== bundle"
rm -rf "${APP}"
mkdir -p "${APP}/Contents/MacOS" "${APP}/Contents/Resources"
cp Support/Info.plist "${APP}/Contents/Info.plist"
cp "${BIN}/TracearySpike" "${APP}/Contents/MacOS/TracearySpike"
cp "${BIN}/spike-fixture" "${APP}/Contents/MacOS/spike-fixture"
cp "${OUT}/fixtures/diff-input.txt" "${APP}/Contents/Resources/diff-input.txt"
# SwiftPM resource bundles of dependencies, if any were produced.
for b in "${BIN}"/*.bundle; do
  [ -e "$b" ] && cp -R "$b" "${APP}/Contents/Resources/"
done
cp "${BIN}/spike-harness" "${OUT}/spike-harness"

echo "== sign (ad-hoc, hardened runtime, App Sandbox)"
codesign --force --sign - --options runtime --timestamp=none \
  --entitlements Support/Fixture.entitlements "${APP}/Contents/MacOS/spike-fixture"
codesign --force --sign - --options runtime --timestamp=none \
  --entitlements Support/App.entitlements "${APP}"
codesign --verify --strict --verbose=2 "${APP}"
codesign -d --entitlements - --xml "${APP}" >/dev/null

echo "== Package.resolved"
shasum -a 256 Package.resolved
echo "built ${APP}"
