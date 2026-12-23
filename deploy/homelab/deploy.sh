#!/usr/bin/env bash
set -euo pipefail

# Pull-based Ubuntu homelab production deployment script for kvlp.in.
#
# Pulls ONLY from refs/heads/production-approved (read-only outbound HTTPS).
# Never opens inbound ports, never runs as root, and never exposes partial builds.
#
# Configurable environment variables:
#   KVLP_BASE_DIR       Base web root dir         (default: /var/www/kvlp.in)
#   KVLP_REPO_URL       Read-only Git repo URL    (default: https://github.com/kevalpattani/website.git)
#   KVLP_APPROVED_REF   Approved Git ref          (default: refs/heads/production-approved)
#   KVLP_ORIGIN_URL     Local Nginx origin URL    (default: http://127.0.0.1:8085)
#   KVLP_SITE_URL       Production canonical URL  (default: https://kvlp.in)
#   KVLP_KEEP_RELEASES  Number of releases kept   (default: 5)
#   KVLP_CACHE_DIR      Shared build cache dir    (default: /var/lib/kvlp-deploy/cache)
#   KVLP_LOG_FILE       Persistent log file       (default: /var/log/kvlp-deploy/deploy.log)
#   KVLP_BUILD_CMD      Optional build override   (for simulation/testing)

# Load optional /etc/kvlp-deploy/env without overriding caller-supplied environment variables.
load_env_defaults() {
    local env_file="${KVLP_ENV_FILE:-/etc/kvlp-deploy/env}"
    [[ -r "${env_file}" ]] || return 0
    while IFS= read -r line || [[ -n "${line}" ]]; do
        [[ -z "${line}" || "${line}" =~ ^[[:space:]]*# ]] && continue
        if [[ "${line}" =~ ^([A-Za-z_][A-Za-z0-9_]*)=(.*)$ ]]; then
            local k="${BASH_REMATCH[1]}"
            local v="${BASH_REMATCH[2]}"
            v="${v%\"}"; v="${v#\"}"
            v="${v%\'}"; v="${v#\'}"
            if [[ -z "${!k+x}" ]]; then
                export "${k}=${v}"
            fi
        fi
    done < "${env_file}"
}
load_env_defaults

KVLP_BASE_DIR="${KVLP_BASE_DIR:-/var/www/kvlp.in}"
KVLP_RELEASES_DIR="${KVLP_RELEASES_DIR:-${KVLP_BASE_DIR}/releases}"
KVLP_STATE_DIR="${KVLP_STATE_DIR:-${KVLP_BASE_DIR}/state}"
KVLP_CURRENT_LINK="${KVLP_CURRENT_LINK:-${KVLP_BASE_DIR}/current}"
KVLP_REPO_URL="${KVLP_REPO_URL:-https://github.com/kevalpattani/website.git}"
KVLP_APPROVED_REF="${KVLP_APPROVED_REF:-refs/heads/production-approved}"
KVLP_ORIGIN_URL="${KVLP_ORIGIN_URL:-http://127.0.0.1:8085}"
KVLP_SITE_URL="${KVLP_SITE_URL:-https://kvlp.in}"
KVLP_KEEP_RELEASES="${KVLP_KEEP_RELEASES:-5}"
KVLP_CURL_TIMEOUT="${KVLP_CURL_TIMEOUT:-10}"
KVLP_GIT_TIMEOUT="${KVLP_GIT_TIMEOUT:-60}"
KVLP_SKIP_FAILED_SHA="${KVLP_SKIP_FAILED_SHA:-1}"
KVLP_BUILD_CMD="${KVLP_BUILD_CMD:-}"

if [[ -z "${KVLP_CACHE_DIR:-}" ]]; then
    if [[ -d "/var/lib/kvlp-deploy" && -w "/var/lib/kvlp-deploy" ]]; then
        KVLP_CACHE_DIR="/var/lib/kvlp-deploy/cache"
    else
        KVLP_CACHE_DIR="${KVLP_STATE_DIR}/cache"
    fi
fi

if [[ -z "${KVLP_LOG_FILE:-}" ]]; then
    if [[ -d "/var/log/kvlp-deploy" && -w "/var/log/kvlp-deploy" ]]; then
        KVLP_LOG_FILE="/var/log/kvlp-deploy/deploy.log"
    else
        KVLP_LOG_FILE="${KVLP_STATE_DIR}/deploy.log"
    fi
fi

LOCK_FILE="${KVLP_STATE_DIR}/deploy.lock"
ACTIVE_SHA_FILE="${KVLP_STATE_DIR}/active-sha"
PREV_RELEASE_FILE="${KVLP_STATE_DIR}/previous-release"
PAUSED_FILE="${KVLP_STATE_DIR}/paused-at-sha"
FAILED_SHA_FILE="${KVLP_STATE_DIR}/failed-sha"

BUILD_TMP=""
STAGE_TMP=""

log() {
    local level="$1"
    shift
    local ts
    ts="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
    local line="[${ts}] [${level}] $*"
    printf '%s\n' "${line}"
    if [[ -n "${KVLP_LOG_FILE}" ]]; then
        local log_dir
        log_dir="$(dirname "${KVLP_LOG_FILE}")"
        if [[ -d "${log_dir}" && -w "${log_dir}" ]]; then
            printf '%s\n' "${line}" >> "${KVLP_LOG_FILE}" 2>/dev/null || true
        fi
    fi
}

cleanup() {
    if [[ -n "${BUILD_TMP}" && -d "${BUILD_TMP}" ]]; then
        rm -rf "${BUILD_TMP}" || true
    fi
    if [[ -n "${STAGE_TMP}" && -d "${STAGE_TMP}" ]]; then
        rm -rf "${STAGE_TMP}" || true
    fi
}
trap cleanup EXIT

atomic_write() {
    local target="$1"
    local value="$2"
    local tmp="${target}.tmp.$$"
    printf '%s\n' "${value}" > "${tmp}"
    mv -f "${tmp}" "${target}"
}

atomic_switch_symlink() {
    local target_dir="$1"
    local next_link="${KVLP_CURRENT_LINK}.next.$$"
    ln -sfn "${target_dir}" "${next_link}"
    mv -Tf "${next_link}" "${KVLP_CURRENT_LINK}"
}

check_http_status() {
    local path="$1"
    local expected_code="$2"
    local url="${KVLP_ORIGIN_URL%/}${path}"
    local code
    code="$(curl -sS --max-time "${KVLP_CURL_TIMEOUT}" -o /dev/null -w '%{http_code}' "${url}" || echo '000')"
    if [[ "${code}" != "${expected_code}" ]]; then
        log "ERROR" "Health check failed for ${url}: expected HTTP ${expected_code}, got ${code}"
        return 1
    fi
    return 0
}

run_health_checks() {
    local expected_sha="$1"
    local origin="${KVLP_ORIGIN_URL%/}"
    local body_file
    body_file="$(mktemp)"

    # 1. Homepage: HTTP 200 and contains "Keval Pattani"
    local home_code
    home_code="$(curl -sS --max-time "${KVLP_CURL_TIMEOUT}" -o "${body_file}" -w '%{http_code}' "${origin}/" || echo '000')"
    if [[ "${home_code}" != "200" ]]; then
        log "ERROR" "Health check failed for ${origin}/: expected HTTP 200, got ${home_code}"
        rm -f "${body_file}"
        return 1
    fi
    if ! grep -Fq "Keval Pattani" "${body_file}"; then
        log "ERROR" "Health check failed for ${origin}/: body does not contain 'Keval Pattani'"
        rm -f "${body_file}"
        return 1
    fi

    # 2. Core routes and feeds
    check_http_status "/blog/" "200" || { rm -f "${body_file}"; return 1; }
    check_http_status "/feed.xml" "200" || { rm -f "${body_file}"; return 1; }
    check_http_status "/sitemap.xml" "200" || { rm -f "${body_file}"; return 1; }
    check_http_status "/robots.txt" "200" || { rm -f "${body_file}"; return 1; }

    # 3. Exact build-sha.txt match
    local sha_code
    sha_code="$(curl -sS --max-time "${KVLP_CURL_TIMEOUT}" -o "${body_file}" -w '%{http_code}' "${origin}/build-sha.txt" || echo '000')"
    local served_sha
    served_sha="$(tr -d '[:space:]' < "${body_file}")"
    rm -f "${body_file}"
    if [[ "${sha_code}" != "200" || "${served_sha}" != "${expected_sha}" ]]; then
        log "ERROR" "Health check failed for ${origin}/build-sha.txt: HTTP ${sha_code}, served '${served_sha}', expected '${expected_sha}'"
        return 1
    fi

    # 4. Nonexistent path must return HTTP 404
    check_http_status "/nonexistent-health-check-404/" "404" || return 1

    log "INFO" "All production health checks passed against ${origin} for ${expected_sha}."
    return 0
}

prune_old_releases() {
    local active_dir="$1"
    local prev_dir="$2"
    local keep="${KVLP_KEEP_RELEASES}"

    if ! [[ "${keep}" =~ ^[0-9]+$ ]] || (( keep < 1 )); then
        keep=5
    fi

    local -a releases=()
    while IFS= read -r dir; do
        [[ -n "${dir}" ]] && releases+=("${dir}")
    done < <(
        find "${KVLP_RELEASES_DIR}" -mindepth 1 -maxdepth 1 -type d ! -name '.*' -printf '%T@ %p\n' 2>/dev/null \
            | sort -rn \
            | awk '{print $2}'
    )

    local count=0
    local dir
    for dir in "${releases[@]}"; do
        count=$((count + 1))
        if (( count <= keep )); then
            continue
        fi
        if [[ "${dir}" == "${active_dir}" || ( -n "${prev_dir}" && "${dir}" == "${prev_dir}" ) ]]; then
            continue
        fi
        log "INFO" "Pruning old release: ${dir}"
        rm -rf "${dir}" || true
    done
}

# ---------------------------------------------------------------------------
# Step 1: Prepare directories and acquire exclusive flock lock
# ---------------------------------------------------------------------------
mkdir -p "${KVLP_RELEASES_DIR}" "${KVLP_STATE_DIR}"

exec 9>"${LOCK_FILE}"
if ! flock -n 9; then
    log "INFO" "Another deployment or rollback holds ${LOCK_FILE}; exiting cleanly."
    exit 0
fi

# ---------------------------------------------------------------------------
# Step 2 (pre-check): Check explicit manual hold before network activity
# ---------------------------------------------------------------------------
PAUSED_VALUE=""
if [[ -f "${PAUSED_FILE}" ]]; then
    PAUSED_VALUE="$(tr -d '[:space:]' < "${PAUSED_FILE}")"
    if [[ "${PAUSED_VALUE}" == "PAUSE_UNTIL_RESUME=1" ]]; then
        log "INFO" "Deployments are paused (PAUSE_UNTIL_RESUME=1 in ${PAUSED_FILE}). Run resume.sh to resume."
        exit 0
    fi
fi

# ---------------------------------------------------------------------------
# Step 3: Fetch refs/heads/production-approved from read-only remote
# ---------------------------------------------------------------------------
LS_REMOTE_OUT=""
if ! LS_REMOTE_OUT="$(GIT_TERMINAL_PROMPT=0 timeout "${KVLP_GIT_TIMEOUT}" \
        git ls-remote "${KVLP_REPO_URL}" "${KVLP_APPROVED_REF}" 2>&1)"; then
    log "WARN" "Unable to reach remote ${KVLP_REPO_URL} (${LS_REMOTE_OUT}); leaving active production site untouched."
    exit 0
fi

if [[ -z "${LS_REMOTE_OUT}" ]]; then
    log "INFO" "Remote ref ${KVLP_APPROVED_REF} does not exist yet on ${KVLP_REPO_URL}; nothing to deploy."
    exit 0
fi

# ---------------------------------------------------------------------------
# Step 4: Parse and validate exact approved commit SHA
# ---------------------------------------------------------------------------
APPROVED_SHA="$(printf '%s\n' "${LS_REMOTE_OUT}" | awk '{print $1; exit}')"
if [[ ! "${APPROVED_SHA}" =~ ^[0-9a-f]{40}$ ]]; then
    log "ERROR" "Invalid approved SHA '${APPROVED_SHA}' returned for ${KVLP_APPROVED_REF}."
    exit 1
fi

# ---------------------------------------------------------------------------
# Step 2 (continued): Enforce manual rollback pause unless a newer SHA arrived
# ---------------------------------------------------------------------------
if [[ -n "${PAUSED_VALUE}" ]]; then
    PAUSED_SHA="${PAUSED_VALUE#PAUSED_APPROVED_SHA=}"
    if [[ "${APPROVED_SHA}" == "${PAUSED_SHA}" ]]; then
        log "INFO" "Deployments paused after manual rollback (remote ${KVLP_APPROVED_REF} is still ${APPROVED_SHA}). Run resume.sh or approve a newer revision."
        exit 0
    fi
    log "INFO" "New approved revision ${APPROVED_SHA} supersedes paused revision ${PAUSED_SHA}; clearing pause marker."
    rm -f "${PAUSED_FILE}"
fi

# Prevent repeated flapping on a commit that already failed health checks
if [[ "${KVLP_SKIP_FAILED_SHA}" == "1" && -f "${FAILED_SHA_FILE}" ]]; then
    LAST_FAILED_SHA="$(tr -d '[:space:]' < "${FAILED_SHA_FILE}")"
    if [[ "${LAST_FAILED_SHA}" == "${APPROVED_SHA}" ]]; then
        log "WARN" "Skipping previously failed approved revision ${APPROVED_SHA} to prevent flapping. Fix & approve a new commit or run resume.sh to retry."
        exit 0
    fi
fi

# ---------------------------------------------------------------------------
# Step 5: Compare against active SHA; skip cleanly if already active
# ---------------------------------------------------------------------------
CURRENT_STATE_SHA=""
CURRENT_FILE_SHA=""
if [[ -f "${ACTIVE_SHA_FILE}" ]]; then
    CURRENT_STATE_SHA="$(tr -d '[:space:]' < "${ACTIVE_SHA_FILE}")"
fi
if [[ -f "${KVLP_CURRENT_LINK}/build-sha.txt" ]]; then
    CURRENT_FILE_SHA="$(tr -d '[:space:]' < "${KVLP_CURRENT_LINK}/build-sha.txt")"
fi

if [[ -L "${KVLP_CURRENT_LINK}" && -d "${KVLP_CURRENT_LINK}" \
      && "${CURRENT_STATE_SHA}" == "${APPROVED_SHA}" \
      && "${CURRENT_FILE_SHA}" == "${APPROVED_SHA}" ]]; then
    log "INFO" "Production is already serving approved revision ${APPROVED_SHA}; no action needed."
    exit 0
fi

log "INFO" "Starting production deployment for approved revision ${APPROVED_SHA} (active: ${CURRENT_STATE_SHA:-none})."

# ---------------------------------------------------------------------------
# Step 6: Clean temporary build workspace & verified detached checkout
# ---------------------------------------------------------------------------
BUILD_TMP="$(mktemp -d "${TMPDIR:-/tmp}/kvlp-build.XXXXXX")"
SRC_DIR="${BUILD_TMP}/src"
OUT_DIR="${BUILD_TMP}/dist"
mkdir -p "${SRC_DIR}" "${OUT_DIR}"

git -C "${SRC_DIR}" init --quiet
if ! GIT_TERMINAL_PROMPT=0 timeout "${KVLP_GIT_TIMEOUT}" \
        git -C "${SRC_DIR}" fetch --quiet --depth 1 "${KVLP_REPO_URL}" "${KVLP_APPROVED_REF}"; then
    log "ERROR" "Failed to fetch ${KVLP_APPROVED_REF} from ${KVLP_REPO_URL}; leaving active site untouched."
    exit 1
fi
git -C "${SRC_DIR}" checkout --quiet --detach FETCH_HEAD

CHECKED_OUT_SHA="$(git -C "${SRC_DIR}" rev-parse HEAD)"
if [[ "${CHECKED_OUT_SHA}" != "${APPROVED_SHA}" ]]; then
    log "WARN" "Checked out SHA ${CHECKED_OUT_SHA} differs from fetched approved SHA ${APPROVED_SHA} (ref moved concurrently); aborting for next tick."
    exit 0
fi

# ---------------------------------------------------------------------------
# Step 7: Build using pinned Snoopy + sitegen with production URL & validation
# ---------------------------------------------------------------------------
mkdir -p "${KVLP_CACHE_DIR}/go-build" "${KVLP_CACHE_DIR}/go-mod" "${KVLP_CACHE_DIR}/npm" "${KVLP_CACHE_DIR}/tools"

if [[ -n "${KVLP_BUILD_CMD}" ]]; then
    log "INFO" "Running custom KVLP_BUILD_CMD for ${APPROVED_SHA}..."
    if ! (
        export KVLP_SRC_DIR="${SRC_DIR}"
        export KVLP_OUT_DIR="${OUT_DIR}"
        export KVLP_COMMIT_SHA="${APPROVED_SHA}"
        export KVLP_SITE_URL="${KVLP_SITE_URL}"
        export KVLP_CACHE_DIR="${KVLP_CACHE_DIR}"
        cd "${SRC_DIR}"
        bash -c "${KVLP_BUILD_CMD}"
    ); then
        log "ERROR" "Production build failed for ${APPROVED_SHA}; active site remains untouched."
        exit 1
    fi
else
    log "INFO" "Building ${APPROVED_SHA} for ${KVLP_SITE_URL} using pinned Snoopy + sitegen..."
    if ! (
        export GOCACHE="${KVLP_CACHE_DIR}/go-build"
        export GOMODCACHE="${KVLP_CACHE_DIR}/go-mod"
        export npm_config_cache="${KVLP_CACHE_DIR}/npm"
        cd "${SRC_DIR}"

        # Seed pinned Snoopy cache if available to avoid unnecessary rebuilds
        if [[ -x "${KVLP_CACHE_DIR}/tools/bin/snoopy" && -f "${KVLP_CACHE_DIR}/tools/snoopy.commit" ]]; then
            mkdir -p .tools/bin
            cp -a "${KVLP_CACHE_DIR}/tools/bin/snoopy" .tools/bin/snoopy
            cp -a "${KVLP_CACHE_DIR}/tools/snoopy.commit" .tools/snoopy.commit
        fi

        ./scripts/install-snoopy.sh

        # Update Snoopy cache atomically on rebuild
        mkdir -p "${KVLP_CACHE_DIR}/tools/bin"
        cp -a .tools/bin/snoopy "${KVLP_CACHE_DIR}/tools/bin/snoopy.tmp.$$"
        mv -f "${KVLP_CACHE_DIR}/tools/bin/snoopy.tmp.$$" "${KVLP_CACHE_DIR}/tools/bin/snoopy"
        cp -a .tools/snoopy.commit "${KVLP_CACHE_DIR}/tools/snoopy.commit.tmp.$$"
        mv -f "${KVLP_CACHE_DIR}/tools/snoopy.commit.tmp.$$" "${KVLP_CACHE_DIR}/tools/snoopy.commit"

        npm ci --prefer-offline --no-audit --no-fund
        go build -trimpath -o .tools/bin/sitegen ./cmd/sitegen
        .tools/bin/sitegen build -root . -output "${OUT_DIR}" -base-url "${KVLP_SITE_URL}" -commit "${APPROVED_SHA}" -validate
    ); then
        log "ERROR" "Production build/validation failed for ${APPROVED_SHA}; active site remains untouched."
        exit 1
    fi
fi

# ---------------------------------------------------------------------------
# Step 8: Stage built output atomically and strip .snoopy-output
# ---------------------------------------------------------------------------
rm -rf "${OUT_DIR}/.snoopy-output"

if [[ ! -f "${OUT_DIR}/index.html" || ! -f "${OUT_DIR}/build-sha.txt" ]]; then
    log "ERROR" "Build output for ${APPROVED_SHA} is missing index.html or build-sha.txt; aborting."
    exit 1
fi

BUILT_SHA="$(tr -d '[:space:]' < "${OUT_DIR}/build-sha.txt")"
if [[ "${BUILT_SHA}" != "${APPROVED_SHA}" ]]; then
    log "ERROR" "Build output build-sha.txt ('${BUILT_SHA}') does not match approved SHA '${APPROVED_SHA}'; aborting."
    exit 1
fi

RELEASE_DIR="${KVLP_RELEASES_DIR}/${APPROVED_SHA}"
STAGE_TMP="${KVLP_RELEASES_DIR}/.${APPROVED_SHA}.staging.$$"
cp -a "${OUT_DIR}" "${STAGE_TMP}"
chmod -R a+rX "${STAGE_TMP}"

PREV_RELEASE=""
if [[ -L "${KVLP_CURRENT_LINK}" ]]; then
    PREV_RELEASE="$(readlink -f "${KVLP_CURRENT_LINK}" || true)"
fi

if [[ -d "${RELEASE_DIR}" ]]; then
    if [[ "${RELEASE_DIR}" == "${PREV_RELEASE}" ]]; then
        # Unusual edge case: re-building an already-linked dir; keep unique directory name
        RELEASE_DIR="${KVLP_RELEASES_DIR}/${APPROVED_SHA}-$(date -u '+%Y%m%d%H%M%S')"
        mv "${STAGE_TMP}" "${RELEASE_DIR}"
    else
        OLD_DIR="${KVLP_RELEASES_DIR}/.${APPROVED_SHA}.old.$$"
        mv "${RELEASE_DIR}" "${OLD_DIR}"
        mv "${STAGE_TMP}" "${RELEASE_DIR}"
        rm -rf "${OLD_DIR}" || true
    fi
else
    mv "${STAGE_TMP}" "${RELEASE_DIR}"
fi
STAGE_TMP=""

# ---------------------------------------------------------------------------
# Step 9: Recheck remote production-approved SHA before activation
# ---------------------------------------------------------------------------
RECHECK_OUT="$(GIT_TERMINAL_PROMPT=0 timeout "${KVLP_GIT_TIMEOUT}" \
    git ls-remote "${KVLP_REPO_URL}" "${KVLP_APPROVED_REF}" 2>/dev/null || true)"
if [[ -n "${RECHECK_OUT}" ]]; then
    LATEST_SHA="$(printf '%s\n' "${RECHECK_OUT}" | awk '{print $1; exit}')"
    if [[ -n "${LATEST_SHA}" && "${LATEST_SHA}" != "${APPROVED_SHA}" ]]; then
        log "INFO" "Notice: ${KVLP_APPROVED_REF} advanced to ${LATEST_SHA} while building ${APPROVED_SHA}; activating verified ${APPROVED_SHA} now and next timer run will deploy ${LATEST_SHA}."
    fi
fi

# ---------------------------------------------------------------------------
# Step 10: Atomic symlink switch
# ---------------------------------------------------------------------------
log "INFO" "Atomically switching ${KVLP_CURRENT_LINK} -> ${RELEASE_DIR} (previous: ${PREV_RELEASE:-none})."
atomic_switch_symlink "${RELEASE_DIR}"

# ---------------------------------------------------------------------------
# Step 11 & 12: Production health checks with automatic rollback on failure
# ---------------------------------------------------------------------------
if ! run_health_checks "${APPROVED_SHA}"; then
    log "ERROR" "Health checks FAILED for ${APPROVED_SHA}; initiating automatic rollback!"
    atomic_write "${FAILED_SHA_FILE}" "${APPROVED_SHA}"

    if [[ -n "${PREV_RELEASE}" && -d "${PREV_RELEASE}" ]]; then
        atomic_switch_symlink "${PREV_RELEASE}"
        log "WARN" "Automatically rolled back ${KVLP_CURRENT_LINK} -> ${PREV_RELEASE}."
    else
        rm -f "${KVLP_CURRENT_LINK}"
        log "WARN" "No previous release available; removed broken ${KVLP_CURRENT_LINK} symlink."
    fi
    exit 1
fi

# ---------------------------------------------------------------------------
# Step 13: Record active state, clear failed marker, and prune old releases
# ---------------------------------------------------------------------------
atomic_write "${ACTIVE_SHA_FILE}" "${APPROVED_SHA}"
if [[ -n "${PREV_RELEASE}" && -d "${PREV_RELEASE}" && "${PREV_RELEASE}" != "${RELEASE_DIR}" ]]; then
    atomic_write "${PREV_RELEASE_FILE}" "${PREV_RELEASE}"
fi
rm -f "${FAILED_SHA_FILE}"

prune_old_releases "${RELEASE_DIR}" "${PREV_RELEASE}"

log "INFO" "Production deployment SUCCEEDED: kvlp.in is now serving ${APPROVED_SHA} (${RELEASE_DIR})."
