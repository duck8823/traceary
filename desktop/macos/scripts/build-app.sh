#!/usr/bin/env bash
# Builds Traceary Desktop (D1, read-only shell) into an ad-hoc signed,
# hardened-runtime .app under desktop/macos/build/ (gitignored).
# Builds only: it never launches the app and never touches a Traceary store.
set -euo pipefail

PKG_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REPO_ROOT="$(cd "${PKG_DIR}/../.." && pwd)"
OUT="${PKG_DIR}/build"
APP="${OUT}/Traceary.app"
CONFIG="${CONFIG:-release}"
VERSION="$(tr -d '[:space:]' < "${REPO_ROOT}/VERSION")"

cd "${PKG_DIR}"
swift build -c "${CONFIG}" --product TracearyDesktop
BIN="$(swift build -c "${CONFIG}" --show-bin-path)"

rm -rf "${APP}"
mkdir -p "${APP}/Contents/MacOS" "${APP}/Contents/Resources"
sed "s/__VERSION__/${VERSION}/" Support/Info.plist > "${APP}/Contents/Info.plist"
plutil -lint "${APP}/Contents/Info.plist" >/dev/null
cp "${BIN}/TracearyDesktop" "${APP}/Contents/MacOS/TracearyDesktop"

# Ad-hoc signature with the hardened runtime. No App Sandbox: the app runs
# the user's installed traceary CLI, which must reach the store outside any
# container (see README "Signing and sandbox").
codesign --force --sign - --options runtime --timestamp=none "${APP}"
codesign --verify --strict --verbose=2 "${APP}"

echo "built ${APP} (version ${VERSION}, ${CONFIG})"
