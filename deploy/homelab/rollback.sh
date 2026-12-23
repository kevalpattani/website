#!/usr/bin/env bash
set -euo pipefail

# Manual rollback script for kvlp.in homelab production.
#
# Usage:
#   rollback.sh [--hold] [target-sha]
#
# - If [target-sha] is omitted, rolls back to the immediately previous release.
# - Switches current symlink atomically, verifies health checks against Nginx,
#   and writes state/paused-at-sha so kvlp-deploy.timer will NOT re-deploy the
#   rolled-back revision until resume.sh is run or a newer commit is approved.
# - Passing --hold writes PAUSE_UNTIL_RESUME=1 so even new approvals wait for resume.sh.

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
KVLP_CURL_TIMEOUT="${KVLP_CURL_TIMEOUT:-10}"
KVLP_GIT_TIMEOUT="${KVLP_GIT_TIMEOUT:-15}"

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

HOLD_MODE=0
TARGET_ARG=""

while [[ $# -gt 0 ]]; do
    case "$1" in
        --hold)
            HOLD_MODE=1
            shift
            ;;
        -h|--help)
            echo "Usage: $0 [--hold] [target-sha]"
            exit 0
            ;;
        -*)
            echo "Unknown option: $1" >&2
            exit 2
            ;;
        *)
            if [[ -n "${TARGET_ARG}" ]]; then
                echo "Unexpected extra argument: $1" >&2
                exit 2
            fi
            TARGET_ARG="$1"
            shift
            ;;
    esac
done

log() {
    local level="$1"
    shift
    local ts
    ts="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
    local line="[${ts}] [${level}] [rollback] $*"
    printf '%s\n' "${line}"
    if [[ -n "${KVLP_LOG_FILE}" ]]; then
        local log_dir
        log_dir="$(dirname "${KVLP_LOG_FILE}")"
        if [[ -d "${log_dir}" && -w "${log_dir}" ]]; then
            printf '%s\n' "${line}" >> "${KVLP_LOG_FILE}" 2>/dev/null || true
        fi
    fi
}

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

    local home_code
    home_code="$(curl -sS --max-time "${KVLP_CURL_TIMEOUT}" -o "${body_file}" -w '%{http_code}' "${origin}/" || echo '000')"
    if [[ "${home_code}" != "200" ]] || ! grep -Fq "Keval Pattani" "${body_file}"; then
        log "ERROR" "Health check failed for ${origin}/ (HTTP ${home_code})"
        rm -f "${body_file}"
        return 1
    fi

    check_http_status "/blog/" "200" || { rm -f "${body_file}"; return 1; }
    check_http_status "/feed.xml" "200" || { rm -f "${body_file}"; return 1; }
    check_http_status "/sitemap.xml" "200" || { rm -f "${body_file}"; return 1; }
    check_http_status "/robots.txt" "200" || { rm -f "${body_file}"; return 1; }

    local sha_code
    sha_code="$(curl -sS --max-time "${KVLP_CURL_TIMEOUT}" -o "${body_file}" -w '%{http_code}' "${origin}/build-sha.txt" || echo '000')"
    local served_sha
    served_sha="$(tr -d '[:space:]' < "${body_file}")"
    rm -f "${body_file}"
    if [[ "${sha_code}" != "200" || "${served_sha}" != "${expected_sha}" ]]; then
        log "ERROR" "Health check failed for ${origin}/build-sha.txt: HTTP ${sha_code}, served '${served_sha}', expected '${expected_sha}'"
        return 1
    fi

    check_http_status "/nonexistent-health-check-404/" "404" || return 1
    return 0
}

mkdir -p "${KVLP_RELEASES_DIR}" "${KVLP_STATE_DIR}"

exec 9>"${LOCK_FILE}"
flock 9

CURRENT_TARGET=""
CURRENT_SHA=""
if [[ -L "${KVLP_CURRENT_LINK}" ]]; then
    CURRENT_TARGET="$(readlink -f "${KVLP_CURRENT_LINK}" || true)"
    if [[ -f "${CURRENT_TARGET}/build-sha.txt" ]]; then
        CURRENT_SHA="$(tr -d '[:space:]' < "${CURRENT_TARGET}/build-sha.txt")"
    fi
fi

# Resolve target release directory
TARGET_DIR=""
if [[ -n "${TARGET_ARG}" ]]; then
    if [[ ! "${TARGET_ARG}" =~ ^[0-9a-fA-F]{4,40}$ ]]; then
        log "ERROR" "Invalid target release SHA '${TARGET_ARG}': expected 4-40 hexadecimal characters."
        exit 2
    fi
    if [[ -d "${KVLP_RELEASES_DIR}/${TARGET_ARG}" ]]; then
        TARGET_DIR="${KVLP_RELEASES_DIR}/${TARGET_ARG}"
    else
        mapfile -t MATCHES < <(find "${KVLP_RELEASES_DIR}" -mindepth 1 -maxdepth 1 -type d -name "${TARGET_ARG}*" | sort)
        if [[ ${#MATCHES[@]} -eq 1 ]]; then
            TARGET_DIR="${MATCHES[0]}"
        elif [[ ${#MATCHES[@]} -gt 1 ]]; then
            log "ERROR" "Ambiguous release prefix '${TARGET_ARG}': matches ${MATCHES[*]}"
            exit 1
        else
            log "ERROR" "Release '${TARGET_ARG}' not found under ${KVLP_RELEASES_DIR}."
            exit 1
        fi
    fi
else
    if [[ -f "${PREV_RELEASE_FILE}" ]]; then
        CANDIDATE="$(tr -d '[:space:]' < "${PREV_RELEASE_FILE}")"
        if [[ -n "${CANDIDATE}" && -d "${CANDIDATE}" && "${CANDIDATE}" != "${CURRENT_TARGET}" ]]; then
            TARGET_DIR="${CANDIDATE}"
        fi
    fi
    if [[ -z "${TARGET_DIR}" ]]; then
        while IFS= read -r dir; do
            if [[ -n "${dir}" && "${dir}" != "${CURRENT_TARGET}" ]]; then
                TARGET_DIR="${dir}"
                break
            fi
        done < <(
            find "${KVLP_RELEASES_DIR}" -mindepth 1 -maxdepth 1 -type d ! -name '.*' -printf '%T@ %p\n' 2>/dev/null \
                | sort -rn \
                | awk '{print $2}'
        )
    fi
fi

if [[ -z "${TARGET_DIR}" || ! -d "${TARGET_DIR}" ]]; then
    log "ERROR" "No previous release found to roll back to in ${KVLP_RELEASES_DIR}."
    exit 1
fi

if [[ ! -f "${TARGET_DIR}/build-sha.txt" ]]; then
    log "ERROR" "Target release ${TARGET_DIR} is missing build-sha.txt."
    exit 1
fi

TARGET_SHA="$(tr -d '[:space:]' < "${TARGET_DIR}/build-sha.txt")"
log "INFO" "Rolling back ${KVLP_CURRENT_LINK}: ${CURRENT_TARGET:-none} -> ${TARGET_DIR} (${TARGET_SHA})."

atomic_switch_symlink "${TARGET_DIR}"

if ! run_health_checks "${TARGET_SHA}"; then
    log "ERROR" "Health checks failed for rollback target ${TARGET_DIR}; restoring previous symlink!"
    if [[ -n "${CURRENT_TARGET}" && -d "${CURRENT_TARGET}" ]]; then
        atomic_switch_symlink "${CURRENT_TARGET}"
    fi
    exit 1
fi

atomic_write "${ACTIVE_SHA_FILE}" "${TARGET_SHA}"
if [[ -n "${CURRENT_TARGET}" && -d "${CURRENT_TARGET}" && "${CURRENT_TARGET}" != "${TARGET_DIR}" ]]; then
    atomic_write "${PREV_RELEASE_FILE}" "${CURRENT_TARGET}"
fi

# Persist pause marker so timer does NOT re-deploy the rolled-back revision
if [[ "${HOLD_MODE}" -eq 1 ]]; then
    atomic_write "${PAUSED_FILE}" "PAUSE_UNTIL_RESUME=1"
    log "INFO" "Rollback succeeded (${TARGET_SHA}). Auto-deployments held indefinitely (PAUSE_UNTIL_RESUME=1). Run resume.sh to resume."
else
    REMOTE_APPROVED_SHA=""
    LS_OUT="$(GIT_TERMINAL_PROMPT=0 timeout "${KVLP_GIT_TIMEOUT}" \
        git ls-remote "${KVLP_REPO_URL}" "${KVLP_APPROVED_REF}" 2>/dev/null || true)"
    if [[ -n "${LS_OUT}" ]]; then
        REMOTE_APPROVED_SHA="$(printf '%s\n' "${LS_OUT}" | awk '{print $1; exit}')"
    fi

    if [[ "${REMOTE_APPROVED_SHA}" =~ ^[0-9a-f]{40}$ ]]; then
        atomic_write "${PAUSED_FILE}" "PAUSED_APPROVED_SHA=${REMOTE_APPROVED_SHA}"
        log "INFO" "Rollback succeeded (${TARGET_SHA}). Paused at remote approved SHA ${REMOTE_APPROVED_SHA}. Timer will stay paused until resume.sh is run or a newer commit is approved."
    elif [[ "${CURRENT_SHA}" =~ ^[0-9a-f]{40}$ ]]; then
        atomic_write "${PAUSED_FILE}" "PAUSED_APPROVED_SHA=${CURRENT_SHA}"
        log "INFO" "Rollback succeeded (${TARGET_SHA}). Remote unreachable; paused at rolled-back SHA ${CURRENT_SHA}."
    else
        atomic_write "${PAUSED_FILE}" "PAUSE_UNTIL_RESUME=1"
        log "INFO" "Rollback succeeded (${TARGET_SHA}). Paused with PAUSE_UNTIL_RESUME=1; run resume.sh to resume."
    fi
fi
