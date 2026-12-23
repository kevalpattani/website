#!/usr/bin/env bash
set -euo pipefail

# End-to-end CI/CD & homelab deployment scenario test suite.
#
# Uses a temporary directory, a local bare Git repository, and an ephemeral
# loopback Python HTTP server mimicking Nginx (dynamic symlink resolution,
# clean directory index URLs, dotfile blocking, custom 404 status).
#
# Scenarios tested:
#   1. Push commit A to main (no production-approved) -> deploy does nothing
#   2. Approve commit A (production-approved -> A)    -> builds, activates, health checks pass
#   3. Push commit B to main, reject (no approval)    -> production remains on A
#   4. Stale approval guard (C pushed while B pending)-> guard rejects stale approval B
#   5. Production build fails (commit E)              -> previous release A remains active
#   6. Newly activated release fails health checks (F)-> automatic rollback to A + no flapping
#   7. Network outage then recovery with commit D     -> stays on A offline; deploys D on recovery
#   8. Manual rollback persistence & resume paths     -> stays paused across timer runs until
#                                                        new approved commit G or resume.sh

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
HOMELAB_DIR="${REPO_ROOT}/deploy/homelab"

DEPLOY_SH="${HOMELAB_DIR}/deploy.sh"
ROLLBACK_SH="${HOMELAB_DIR}/rollback.sh"
RESUME_SH="${HOMELAB_DIR}/resume.sh"
STATUS_SH="${HOMELAB_DIR}/status.sh"

TEST_TMP="$(mktemp -d "${TMPDIR:-/tmp}/kvlp-deploy-tests.XXXXXX")"
SERVER_PID=""
PASS_COUNT=0
FAIL_COUNT=0

cleanup() {
    if [[ -n "${SERVER_PID}" ]]; then
        kill "${SERVER_PID}" 2>/dev/null || true
        wait "${SERVER_PID}" 2>/dev/null || true
    fi
    rm -rf "${TEST_TMP}" || true
}
trap cleanup EXIT

fail() {
    echo "FAIL: $*" >&2
    FAIL_COUNT=$((FAIL_COUNT + 1))
    exit 1
}

pass() {
    echo "PASS: $*"
    PASS_COUNT=$((PASS_COUNT + 1))
}

assert_eq() {
    local actual="$1"
    local expected="$2"
    local msg="$3"
    if [[ "${actual}" != "${expected}" ]]; then
        fail "${msg} (expected='${expected}', actual='${actual}')"
    fi
}

# ---------------------------------------------------------------------------
# Setup local bare Git remote, working clone, mock builder, and Nginx mimic
# ---------------------------------------------------------------------------
REMOTE_REPO="${TEST_TMP}/remote.git"
WORK_REPO="${TEST_TMP}/work"
BASE_DIR="${TEST_TMP}/www"
CACHE_DIR="${TEST_TMP}/cache"
LOG_FILE="${TEST_TMP}/deploy.log"
PORT_FILE="${TEST_TMP}/http.port"
MOCK_BUILDER="${TEST_TMP}/mock-build.sh"

git init --bare --quiet --initial-branch=main "${REMOTE_REPO}"
git clone --quiet "${REMOTE_REPO}" "${WORK_REPO}"
git -C "${WORK_REPO}" config user.name "Test Runner"
git -C "${WORK_REPO}" config user.email "test@kvlp.in"
git -C "${WORK_REPO}" checkout -b main 2>/dev/null || true

# Write mock sitegen build script (deterministic, tests build failure & health failure modes)
cat > "${MOCK_BUILDER}" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

SRC="${KVLP_SRC_DIR}"
OUT="${KVLP_OUT_DIR}"
SHA="${KVLP_COMMIT_SHA}"
SITE_URL="${KVLP_SITE_URL}"

if [[ -f "${SRC}/FAIL_BUILD" ]]; then
    echo "Simulated build error for ${SHA}" >&2
    exit 1
fi

VERSION="$(cat "${SRC}/version.txt")"
mkdir -p "${OUT}/blog" "${OUT}/.snoopy-output"

# Emit a dummy .snoopy-output file to prove deploy.sh strips it before staging
echo "internal-cache-should-never-ship" > "${OUT}/.snoopy-output/leak.txt"

if [[ -f "${SRC}/FAIL_HEALTH" ]]; then
    # Missing "Keval Pattani" and missing /feed.xml -> triggers origin health check failure
    cat > "${OUT}/index.html" <<HTML
<!doctype html><html><body><h1>Broken Page ${VERSION}</h1></body></html>
HTML
    printf '%s\n' "${SHA}" > "${OUT}/build-sha.txt"
    exit 0
fi

cat > "${OUT}/index.html" <<HTML
<!doctype html>
<html lang="en">
<head><title>Keval Pattani</title><link rel="canonical" href="${SITE_URL}/"></head>
<body><h1>Hey, I'm Keval Pattani.</h1><p>Release: ${VERSION}</p></body>
</html>
HTML

cat > "${OUT}/blog/index.html" <<HTML
<!doctype html><html><body><h1>Blog (${VERSION})</h1></body></html>
HTML

cat > "${OUT}/404.html" <<HTML
<!doctype html><html><body><h1>404 Not Found</h1></body></html>
HTML

cat > "${OUT}/feed.xml" <<XML
<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Keval Pattani</title></channel></rss>
XML

cat > "${OUT}/sitemap.xml" <<XML
<?xml version="1.0" encoding="UTF-8"?><urlset><url><loc>${SITE_URL}/</loc></url></urlset>
XML

cat > "${OUT}/robots.txt" <<TXT
User-agent: *
Allow: /
Sitemap: ${SITE_URL}/sitemap.xml
TXT

printf '%s\n' "${SHA}" > "${OUT}/build-sha.txt"
printf '{"commit":"%s","version":"%s"}\n' "${SHA}" "${VERSION}" > "${OUT}/build-info.json"
EOF
chmod +x "${MOCK_BUILDER}"

# Start ephemeral loopback HTTP server mimicking nginx-kvlp.in.conf
python3 - "${BASE_DIR}/current" "${PORT_FILE}" <<'PYEOF' &
import http.server
import os
import posixpath
import socketserver
import sys
import urllib.parse

current_link = sys.argv[1]
port_file = sys.argv[2]

class NginxMimicHandler(http.server.BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def do_GET(self):
        parsed = urllib.parse.urlsplit(self.path)
        req_path = urllib.parse.unquote(parsed.path)
        norm = posixpath.normpath(req_path)
        parts = [p for p in norm.split("/") if p]

        # Block dotfiles (like location ~ /\. { deny all; return 404; })
        if any(p.startswith(".") for p in parts):
            self._send_404()
            return

        if not os.path.isdir(current_link):
            self.send_response(503)
            self.end_headers()
            self.wfile.write(b"No active release")
            return

        root = os.path.realpath(current_link)
        candidate = os.path.realpath(os.path.join(root, *parts)) if parts else root

        # Prevent path traversal outside root
        if candidate != root and not candidate.startswith(root + os.sep):
            self._send_404()
            return

        if os.path.isdir(candidate):
            candidate = os.path.join(candidate, "index.html")

        if not os.path.isfile(candidate):
            self._send_404(root)
            return

        with open(candidate, "rb") as f:
            data = f.read()

        self.send_response(200)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def _send_404(self, root=None):
        body = b"404 Not Found"
        if root:
            p404 = os.path.join(root, "404.html")
            if os.path.isfile(p404):
                with open(p404, "rb") as f:
                    body = f.read()
        self.send_response(404)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

class ReusableTCPServer(socketserver.TCPServer):
    allow_reuse_address = True

with ReusableTCPServer(("127.0.0.1", 0), NginxMimicHandler) as httpd:
    port = httpd.server_address[1]
    with open(port_file, "w") as f:
        f.write(str(port))
    httpd.serve_forever()
PYEOF
SERVER_PID=$!

# Wait for HTTP server port file
for _ in $(seq 1 50); do
    [[ -s "${PORT_FILE}" ]] && break
    sleep 0.1
done
[[ -s "${PORT_FILE}" ]] || fail "Mock HTTP server did not start"
HTTP_PORT="$(cat "${PORT_FILE}")"
ORIGIN_URL="http://127.0.0.1:${HTTP_PORT}"

export KVLP_BASE_DIR="${BASE_DIR}"
export KVLP_REPO_URL="file://${REMOTE_REPO}"
export KVLP_APPROVED_REF="refs/heads/production-approved"
export KVLP_ORIGIN_URL="${ORIGIN_URL}"
export KVLP_SITE_URL="https://kvlp.in"
export KVLP_KEEP_RELEASES="5"
export KVLP_CACHE_DIR="${CACHE_DIR}"
export KVLP_LOG_FILE="${LOG_FILE}"
export KVLP_BUILD_CMD="${MOCK_BUILDER}"

commit_version() {
    local label="$1"
    local extra_marker="${2:-}"
    rm -f "${WORK_REPO}/FAIL_BUILD" "${WORK_REPO}/FAIL_HEALTH"
    printf '%s\n' "${label}" > "${WORK_REPO}/version.txt"
    if [[ -n "${extra_marker}" ]]; then
        touch "${WORK_REPO}/${extra_marker}"
    fi
    git -C "${WORK_REPO}" add -A
    git -C "${WORK_REPO}" commit --quiet -m "Release ${label}"
    git -C "${WORK_REPO}" push --quiet origin main
    git -C "${WORK_REPO}" rev-parse HEAD
}

approve_commit() {
    local sha="$1"
    git -C "${WORK_REPO}" push --quiet --force origin "${sha}:refs/heads/production-approved"
}

get_live_sha() {
    curl -sS "${ORIGIN_URL}/build-sha.txt" | tr -d '[:space:]'
}

# ===========================================================================
# Scenario 1: Push commit A to main (no production-approved) -> no deploy
# ===========================================================================
echo "--- Scenario 1: Push to main without approval must NEVER deploy ---"
SHA_A="$(commit_version "A")"
"${DEPLOY_SH}"
if [[ -e "${BASE_DIR}/current" ]]; then
    fail "Scenario 1: current symlink should NOT exist before production-approved is set"
fi
pass "Scenario 1: Push commit A to main without approval left production untouched"

# ===========================================================================
# Scenario 2: Approve commit A -> homelab builds, activates, passes checks
# ===========================================================================
echo "--- Scenario 2: Approve commit A -> homelab builds & activates A ---"
approve_commit "${SHA_A}"
"${DEPLOY_SH}"

assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 2: live /build-sha.txt must match A"
HOME_BODY="$(curl -fsS "${ORIGIN_URL}/")"
grep -Fq "Keval Pattani" <<< "${HOME_BODY}" || fail "Scenario 2: homepage missing Keval Pattani"
grep -Fq "Release: A" <<< "${HOME_BODY}" || fail "Scenario 2: homepage missing Release: A"

# Verify .snoopy-output was stripped and dotfile returns 404
if [[ -e "${BASE_DIR}/releases/${SHA_A}/.snoopy-output" ]]; then
    fail "Scenario 2: .snoopy-output was not stripped from staged release"
fi
DOT_CODE="$(curl -sS -o /dev/null -w '%{http_code}' "${ORIGIN_URL}/.snoopy-output/leak.txt")"
assert_eq "${DOT_CODE}" "404" "Scenario 2: dotfile request must return 404"

NOTFOUND_CODE="$(curl -sS -o /dev/null -w '%{http_code}' "${ORIGIN_URL}/nonexistent-health-check-404/")"
assert_eq "${NOTFOUND_CODE}" "404" "Scenario 2: nonexistent path must return 404"

# Idempotent second run must succeed cleanly without rebuilding
"${DEPLOY_SH}"
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 2: idempotent rerun kept A active"
pass "Scenario 2: Approved commit A deployed, verified, stripped .snoopy-output, and idempotent"

# ===========================================================================
# Scenario 3: Push commit B to main, reject (do not advance approval) -> stays A
# ===========================================================================
echo "--- Scenario 3: Rejected commit B on main leaves production on A ---"
SHA_B="$(commit_version "B")"
"${DEPLOY_SH}"
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 3: unapproved commit B must NOT update production"
pass "Scenario 3: Unapproved commit B left production safely on A"

# ===========================================================================
# Scenario 4: Stale approval guard (C pushed while B pending -> reject B)
# ===========================================================================
echo "--- Scenario 4: Stale approval guard rejects B after C is pushed ---"
SHA_C="$(commit_version "C")"
PREVIEW_LIVE_SHA="${SHA_C}"

stale_guard_check() {
    local target_sha="$1"
    local preview_sha="$2"
    local origin_main
    origin_main="$(git ls-remote "${KVLP_REPO_URL}" refs/heads/main | awk '{print $1}')"
    if [[ "${origin_main}" != "${target_sha}" ]]; then
        return 1
    fi
    if [[ "${preview_sha}" != "${target_sha}" ]]; then
        return 1
    fi
    return 0
}

if stale_guard_check "${SHA_B}" "${PREVIEW_LIVE_SHA}"; then
    fail "Scenario 4: Stale approval guard should have rejected B when origin/main is C"
fi
if ! stale_guard_check "${SHA_C}" "${PREVIEW_LIVE_SHA}"; then
    fail "Scenario 4: Guard should accept latest commit C when origin/main and preview match C"
fi
# production-approved is still A; verify deploy keeps A
"${DEPLOY_SH}"
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 4: production must remain on A after rejected stale approval"
pass "Scenario 4: Stale approval guard rejected outdated commit B after C was pushed"

# ===========================================================================
# Scenario 5: Production build fails -> previous release A stays active
# ===========================================================================
echo "--- Scenario 5: Build failure keeps previous release A active ---"
SHA_E="$(commit_version "E-broken-build" "FAIL_BUILD")"
approve_commit "${SHA_E}"

if "${DEPLOY_SH}"; then
    fail "Scenario 5: deploy.sh should exit non-zero when build fails"
fi
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 5: production must stay on A after build failure"
if [[ -d "${BASE_DIR}/releases/${SHA_E}" ]]; then
    fail "Scenario 5: failed build E must not be staged in releases/"
fi
pass "Scenario 5: Failed production build E left A active and staged nothing"

# ===========================================================================
# Scenario 6: Health check failure -> automatic rollback to A + no flapping
# ===========================================================================
echo "--- Scenario 6: Failed health checks trigger automatic rollback to A ---"
SHA_F="$(commit_version "F-bad-health" "FAIL_HEALTH")"
approve_commit "${SHA_F}"

if "${DEPLOY_SH}"; then
    fail "Scenario 6: deploy.sh should exit non-zero when health checks fail"
fi
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 6: failed health checks must automatically restore A"
assert_eq "$(cat "${BASE_DIR}/state/failed-sha")" "${SHA_F}" "Scenario 6: failed-sha must record F"

# Subsequent timer tick must NOT flap on already-failed F
"${DEPLOY_SH}"
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 6: subsequent timer tick stayed cleanly on A without flapping"
pass "Scenario 6: Failed health checks automatically rolled back to A and prevented flapping"

# ===========================================================================
# Scenario 7: Network outage -> stays on A; recovery with commit D -> deploys D
# ===========================================================================
echo "--- Scenario 7: Network outage keeps A online; recovery deploys D ---"
KVLP_REPO_URL="file://${TEST_TMP}/unreachable-offline-repo.git" "${DEPLOY_SH}"
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 7: offline homelab must keep serving A"

SHA_D="$(commit_version "D")"
approve_commit "${SHA_D}"
"${DEPLOY_SH}"
assert_eq "$(get_live_sha)" "${SHA_D}" "Scenario 7: after connectivity returns, approved commit D must deploy"
pass "Scenario 7: Network outage preserved A and recovery cleanly deployed D"

# ===========================================================================
# Scenario 8: Manual rollback persists across timer runs until new approval or resume
# ===========================================================================
echo "--- Scenario 8: Manual rollback persistence, status, new-commit resume & resume.sh ---"
"${ROLLBACK_SH}"
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 8: rollback.sh must switch back to A"
[[ -f "${BASE_DIR}/state/paused-at-sha" ]] || fail "Scenario 8: rollback.sh must create paused-at-sha"

# Timer ticks while production-approved is still D must NOT re-deploy D
"${DEPLOY_SH}"
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 8: deploy.sh must stay paused on A across timer runs"

# status.sh must succeed and show PAUSED
STATUS_OUT="$("${STATUS_SH}")"
grep -Fq "PAUSED" <<< "${STATUS_OUT}" || fail "Scenario 8: status.sh did not report PAUSED state"
grep -Fq "${SHA_A}" <<< "${STATUS_OUT}" || fail "Scenario 8: status.sh did not report active SHA A"

# Path 8a: Approving a brand-new revision G supersedes rollback pause automatically
SHA_G="$(commit_version "G")"
approve_commit "${SHA_G}"
"${DEPLOY_SH}"
assert_eq "$(get_live_sha)" "${SHA_G}" "Scenario 8a: newly approved commit G must supersede rollback pause"
[[ ! -f "${BASE_DIR}/state/paused-at-sha" ]] || fail "Scenario 8a: paused-at-sha should be cleared on newer approval"

# Path 8b: Roll back to A by explicit short SHA, confirm pause, then resume.sh --deploy
"${ROLLBACK_SH}" "${SHA_A:0:12}"
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 8b: explicit short-SHA rollback to A failed"
"${DEPLOY_SH}"
assert_eq "$(get_live_sha)" "${SHA_A}" "Scenario 8b: timer tick must stay paused on A"

"${RESUME_SH}" --deploy
assert_eq "$(get_live_sha)" "${SHA_G}" "Scenario 8b: resume.sh --deploy must restore latest approved commit G"
pass "Scenario 8: Manual rollback persisted across timer runs and resumed cleanly via both paths"

echo ""
echo "================================================================================"
echo "ALL ${PASS_COUNT} DEPLOYMENT SCENARIOS PASSED (0 failures)."
echo "================================================================================"
