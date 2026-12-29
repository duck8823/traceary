#!/usr/bin/env bash
# Behavior tests for the body-free post-upgrade live capture gate.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERIFY="${ROOT_DIR}/scripts/verify-post-upgrade-live-capture.sh"
REFRESH_TEST="${ROOT_DIR}/scripts/test-verify-post-upgrade-plugin-refresh.sh"
TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/traceary-live-capture-test.XXXXXX")"
trap 'rm -rf "${TMP_DIR}"' EXIT
HOSTS=(claude codex gemini antigravity grok kimi muse)

check_name_for() {
  if [[ "$1" == grok ]]; then
    printf '%s\n' 'grok-plugin'
  elif [[ "$1" == muse ]]; then
    printf '%s\n' 'muse-plugin'
  else
    printf '%s-plugin-version\n' "$1"
  fi
}

write_report() {
  local host="$1" status="$2"
  printf '{"checks":[{"name":"%s","status":"%s","message":"must not be parsed"}]}\n' "$(check_name_for "${host}")" "${status}" >"${TMP_DIR}/${host}.doctor.json"
}

# Only kind/agent labels are meaningful; message must never be parsed.
write_list() {
  local host="$1" kinds="$2" kind
  {
    printf '['
    local first=1
    for kind in ${kinds}; do
      [[ ${first} -eq 1 ]] || printf ','
      first=0
      printf '{"kind":"%s","agent":"%s","message":"must not be parsed"}' "${kind}" "${host}"
    done
    printf ']\n'
  } >"${TMP_DIR}/${host}.list.json"
}

all_reports() {
  local status="$1" host
  for host in "${HOSTS[@]}"; do write_report "${host}" "${status}"; done
}

all_lists() {
  local kinds="$1" host
  for host in "${HOSTS[@]}"; do write_list "${host}" "${kinds}"; done
}

fixture_args() {
  local host
  args=()
  for host in "${HOSTS[@]}"; do
    args+=(--doctor-json "${host}=${TMP_DIR}/${host}.doctor.json")
    args+=(--list-json "${host}=${TMP_DIR}/${host}.list.json")
  done
}

run_fixture() { TRACEARY_CAPTURE_TEST_MODE=1 "${VERIFY}" "$@"; }

# 1. Fixture inputs are rejected outside test mode.
all_reports pass
all_lists 'session_started prompt'
fixture_args
if "${VERIFY}" "${args[@]}" >/dev/null 2>&1; then
  echo 'error: list JSON fixture mode unexpectedly ran outside its test guard' >&2
  exit 1
fi
echo 'ok: restricts list JSON artifacts to fixture tests'

# 2. The v0.47.0 bug: plugin-version pass with zero captured events must fail.
all_lists ''
if run_fixture "${args[@]}" >/dev/null 2>&1; then
  echo 'error: plugin-version pass with empty capture unexpectedly passed' >&2
  exit 1
fi
echo 'ok: rejects plugin-version pass when capture kinds are missing'

# 3. session_started + prompt with no session_ended passes.
all_lists 'session_started prompt'
run_fixture "${args[@]}" >/dev/null
echo 'ok: accepts session_started and prompt without session_ended'

# 4. Identity is still required: doctor warn fails even when kinds exist.
write_report grok warn
if run_fixture "${args[@]}" >/dev/null 2>&1; then
  echo 'error: capture kinds unexpectedly passed with a failing identity gate' >&2
  exit 1
fi
echo 'ok: rejects capture when plugin-version identity fails'
write_report grok pass

# 5. Explicit unused-host skip: grok SKIP, other hosts capture, gate passes.
skip_output="$(run_fixture --skip 'grok=not installed on this machine' "${args[@]}")"
[[ "${skip_output}" == *'SKIP grok: not installed on this machine'* ]] || {
  echo 'error: expected SKIP line for grok' >&2
  exit 1
}
echo 'ok: explicit unused-host skip is accepted beside real captures'

# 6. Gemini IneligibleTierError skip is accepted and is not a silent pass.
skip_output="$(run_fixture --skip 'gemini=IneligibleTierError' "${args[@]}")"
[[ "${skip_output}" == *'SKIP gemini: IneligibleTierError'* ]] || {
  echo 'error: expected SKIP line for gemini' >&2
  exit 1
}
echo 'ok: IneligibleTierError skip is explicit, not a silent capture pass'

# 7. --require-command grok without command_executed fails; with it passes.
if run_fixture --require-command grok "${args[@]}" >/dev/null 2>&1; then
  echo 'error: missing command_executed unexpectedly passed --require-command' >&2
  exit 1
fi
echo 'ok: rejects --require-command host without command_executed'
write_list grok 'session_started prompt command_executed'
run_fixture --require-command grok "${args[@]}" >/dev/null
echo 'ok: accepts --require-command host with command_executed'

# 8. Extra kinds (session_ended, note, transcript) do not matter.
all_lists 'session_started prompt session_ended note transcript'
run_fixture "${args[@]}" >/dev/null
echo 'ok: ignores extra kinds beyond the required set'

# 9. All explicit skips without an actual capture pass fail.
all_explicit_skips=()
for host in "${HOSTS[@]}"; do all_explicit_skips+=(--skip "${host}=intentionally unused in this fixture"); done
if run_fixture "${all_explicit_skips[@]}" >/dev/null 2>&1; then
  echo 'error: all explicit skips unexpectedly passed without an actual capture' >&2
  exit 1
fi
echo 'ok: rejects all explicit skips without an actual capture pass'

# 10. The plugin-version gate keeps its own contract: empty capture is still
# fine there, because the capture script is the new gate.
all_lists ''
bash "${REFRESH_TEST}" >/dev/null
echo 'ok: plugin-version gate behavior tests still pass'

# 11. Unskipped Claude / Antigravity report capture PASS lines, not canned skips.
all_reports pass
all_lists 'session_started prompt'
fixture_args
pass_output="$(run_fixture "${args[@]}")"
[[ "${pass_output}" == *'PASS claude: session_started=1 prompt=1'* ]] || {
  echo 'error: expected PASS line for claude' >&2
  exit 1
}
[[ "${pass_output}" == *'PASS antigravity: session_started=1 prompt=1'* ]] || {
  echo 'error: expected PASS line for antigravity' >&2
  exit 1
}
echo 'ok: claude and antigravity report capture PASS lines, not documented skips'

# 12. Plugin-version pass with missing Claude kinds still fails.
write_list claude ''
if claude_missing="$(run_fixture "${args[@]}" 2>&1)"; then
  echo 'error: plugin-version pass with empty claude capture unexpectedly passed' >&2
  exit 1
fi
[[ "${claude_missing}" == *'FAIL claude: missing kinds: session_started, prompt'* ]] || {
  echo 'error: expected missing-kinds FAIL for claude' >&2
  exit 1
}
echo 'ok: rejects plugin-version pass when claude capture kinds are missing'

# 13. Plugin-version pass with missing Antigravity kinds still fails.
write_list claude 'session_started prompt'
write_list antigravity ''
if antigravity_missing="$(run_fixture "${args[@]}" 2>&1)"; then
  echo 'error: plugin-version pass with empty antigravity capture unexpectedly passed' >&2
  exit 1
fi
[[ "${antigravity_missing}" == *'FAIL antigravity: missing kinds: session_started, prompt'* ]] || {
  echo 'error: expected missing-kinds FAIL for antigravity' >&2
  exit 1
}
echo 'ok: rejects plugin-version pass when antigravity capture kinds are missing'

# 14. Explicit operator reasons remain valid skips for the newly probed hosts.
write_list antigravity 'session_started prompt'
skip_output="$(run_fixture \
  --skip 'claude=not authenticated on this machine' \
  --skip 'antigravity=intentionally unused on this machine' \
  "${args[@]}")"
[[ "${skip_output}" == *'SKIP claude: not authenticated on this machine'* ]] || {
  echo 'error: expected SKIP line for claude' >&2
  exit 1
}
[[ "${skip_output}" == *'SKIP antigravity: intentionally unused on this machine'* ]] || {
  echo 'error: expected SKIP line for antigravity' >&2
  exit 1
}
echo 'ok: an explicit operator reason is still a valid skip for claude and antigravity'

# 15. Usage text no longer advertises canned no-headless-probe skips.
help_output="$("${VERIFY}" --help)"
if printf '%s\n' "${help_output}" | grep -q 'Claude, Antigravity, and Gemini have no headless probe'; then
  echo 'error: usage still advertises no-headless-probe for Claude and Antigravity' >&2
  exit 1
fi
echo 'ok: usage text no longer advertises a canned no-headless-probe skip'

# 16. Source-string guard over the live-mode branch that fixtures cannot reach:
# "no headless probe" remains only in the Gemini sentence, never as a skip reason.
probe_mentions="$(grep -c 'no headless probe' "${VERIFY}" || true)"
[[ "${probe_mentions}" == 1 ]] || {
  echo "error: expected exactly one 'no headless probe' (Gemini sentence), got ${probe_mentions}" >&2
  exit 1
}
if grep -n 'no headless probe' "${VERIFY}" | grep -E -- '--skip claude|--skip antigravity' >/dev/null; then
  echo 'error: no-headless-probe is still advertised as a skip reason' >&2
  exit 1
fi
echo 'ok: the script no longer offers a no-headless-probe skip reason'

# 17. The live Codex probe runs a command only when one is required. Fake
# binaries stand in for the host and Traceary, so no account is needed.
FAKE_BIN="${TMP_DIR}/bin"
CODEX_CALLS="${TMP_DIR}/codex.calls"
mkdir -p "${FAKE_BIN}"
cat >"${FAKE_BIN}/codex" <<'FAKE'
#!/usr/bin/env bash
prompt="${*: -1}"
printf '%s\n' "$*" >>"${CODEX_CALLS}"
[[ -z "${TRACEARY_NO_AUDIT:-}${TRACEARY_RUNTIME_SESSION_ID:-}" ]] || exit 8
case "${prompt}" in
  *'shell command'*)
    [[ "${FAKE_CODEX_MODE:-}" == command-fails ]] && exit 9
    [[ "${FAKE_CODEX_MODE:-}" == command-unrecorded ]] || printf 'command_executed\n' >>"${TRACEARY_DB_PATH}"
    ;;
  *)
    [[ "${FAKE_CODEX_MODE:-}" == first-fails ]] && exit 9
    ;;
esac
printf 'session_started\nprompt\n' >>"${TRACEARY_DB_PATH}"
[[ "${TRACEARY_HOOK_STATE_DIR:-}" == "$(dirname "${TRACEARY_DB_PATH}")/state" ]]
FAKE
cat >"${FAKE_BIN}/traceary" <<'FAKE'
#!/usr/bin/env bash
if [[ "$1" == doctor ]]; then
  printf '{"checks":[{"name":"codex-plugin-version","status":"pass"}]}\n'
  exit 0
fi
python3 - "$2" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as store:
    print(json.dumps([{"kind": line.strip()} for line in store]))
PY
FAKE
chmod +x "${FAKE_BIN}/codex" "${FAKE_BIN}/traceary"
only_codex=()
for host in "${HOSTS[@]}"; do
  [[ "${host}" == codex ]] || only_codex+=(--skip "${host}=not part of this probe")
done
run_codex_probe() {
  local mode="$1"
  shift
  : >"${CODEX_CALLS}"
  # The settings of the calling session must not reach the probe.
  TRACEARY_NO_AUDIT=1 TRACEARY_RUNTIME_SESSION_ID=caller \
    env -u TRACEARY_CAPTURE_TEST_MODE PATH="${FAKE_BIN}:${PATH}" CODEX_CALLS="${CODEX_CALLS}" FAKE_CODEX_MODE="${mode}" \
    "${VERIFY}" --traceary "${FAKE_BIN}/traceary" "${only_codex[@]}" "$@" 2>&1
}
expect_codex_calls() {
  local want="$1" got
  got="$(wc -l <"${CODEX_CALLS}" | tr -d ' ')"
  [[ "${got}" == "${want}" ]] || { echo "error: codex ran ${got} times, want ${want}" >&2; exit 1; }
  if grep -v -- '-s read-only' "${CODEX_CALLS}" >&2; then
    echo 'error: a codex probe was not read-only' >&2
    exit 1
  fi
}
expect_codex_failure() {
  local mode="$1" want="$2" calls="$3" output
  if output="$(run_codex_probe "${mode}" --require-command codex)"; then
    echo "error: codex probe unexpectedly passed in mode ${mode}" >&2
    exit 1
  fi
  [[ "${output}" == *"${want}"* ]] || { echo "error: want '${want}' in mode ${mode}, got: ${output}" >&2; exit 1; }
  expect_codex_calls "${calls}"
}

codex_output="$(run_codex_probe '' --require-command codex)" || { echo "error: ${codex_output}" >&2; exit 1; }
[[ "${codex_output}" == *'PASS codex: session_started=2 prompt=2 command_executed=1'* ]] || {
  echo "error: expected a codex command capture, got: ${codex_output}" >&2
  exit 1
}
expect_codex_calls 2
echo 'ok: --require-command codex runs a command probe'
run_codex_probe '' >/dev/null
expect_codex_calls 1
echo 'ok: codex runs once when no command is required'
expect_codex_failure command-unrecorded 'FAIL codex: missing kinds: command_executed' 2
expect_codex_failure command-fails 'FAIL codex: headless probe failed' 2
expect_codex_failure first-fails 'FAIL codex: headless probe failed' 1
echo 'ok: a failed or unrecorded codex command probe still fails'

# 18. Hosts that cannot run a command headlessly are rejected at once.
for host in claude gemini antigravity muse; do
  status=0
  rejected="$("${VERIFY}" --require-command "${host}" 2>&1)" || status=$?
  [[ "${status}" == 64 && "${rejected}" == *"--require-command ${host} is not supported"* ]] || {
    echo "error: --require-command ${host} was not rejected: ${rejected}" >&2
    exit 1
  }
done
echo 'ok: rejects --require-command for hosts without a command probe'
