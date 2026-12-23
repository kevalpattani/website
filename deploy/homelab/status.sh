#!/usr/bin/env bash
set -euo pipefail

# Displays production deployment status for kvlp.in on the Ubuntu homelab.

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
KVLP_GIT_TIMEOUT="${KVLP_GIT_TIMEOUT:-15}"
KVLP_CURL_TIMEOUT="${KVLP_CURL_TIMEOUT:-5}"

if [[ -z "${KVLP_LOG_FILE:-}" ]]; then
    if [[ -f "/var/log/kvlp-deploy/deploy.log" ]]; then
        KVLP_LOG_FILE="/var/log/kvlp-deploy/deploy.log"
    else
        KVLP_LOG_FILE="${KVLP_STATE_DIR}/deploy.log"
    fi
fi

ACTIVE_SHA_FILE="${KVLP_STATE_DIR}/active-sha"
PREV_RELEASE_FILE="${KVLP_STATE_DIR}/previous-release"
PAUSED_FILE="${KVLP_STATE_DIR}/paused-at-sha"
FAILED_SHA_FILE="${KVLP_STATE_DIR}/failed-sha"

echo "=== kvlp.in Homelab Deployment Status ==="
echo "Base directory:       ${KVLP_BASE_DIR}"

if [[ -f "${ACTIVE_SHA_FILE}" ]]; then
    echo "Active SHA (state):   $(tr -d '[:space:]' < "${ACTIVE_SHA_FILE}")"
else
    echo "Active SHA (state):   <none>"
fi

CURRENT_TARGET=""
if [[ -L "${KVLP_CURRENT_LINK}" ]]; then
    CURRENT_TARGET="$(readlink -f "${KVLP_CURRENT_LINK}" || true)"
    echo "Current symlink:      ${KVLP_CURRENT_LINK} -> ${CURRENT_TARGET}"
    if [[ -f "${CURRENT_TARGET}/build-sha.txt" ]]; then
        echo "Active SHA (disk):    $(tr -d '[:space:]' < "${CURRENT_TARGET}/build-sha.txt")"
    fi
else
    echo "Current symlink:      <not set>"
fi

# Live origin probe
ORIGIN_BODY="$(mktemp)"
ORIGIN_CODE="$(curl -sS --max-time "${KVLP_CURL_TIMEOUT}" -o "${ORIGIN_BODY}" -w '%{http_code}' "${KVLP_ORIGIN_URL%/}/build-sha.txt" 2>/dev/null || echo '000')"
ORIGIN_SHA="$(tr -d '[:space:]' < "${ORIGIN_BODY}")"
rm -f "${ORIGIN_BODY}"
if [[ "${ORIGIN_CODE}" == "200" ]]; then
    echo "Live origin (${KVLP_ORIGIN_URL}): HTTP 200 (SHA ${ORIGIN_SHA})"
else
    echo "Live origin (${KVLP_ORIGIN_URL}): HTTP ${ORIGIN_CODE} (unreachable or not serving)"
fi

# Pause and failure state
if [[ -f "${PAUSED_FILE}" ]]; then
    echo "Pause status:         PAUSED ($(tr -d '[:space:]' < "${PAUSED_FILE}"))"
else
    echo "Pause status:         ACTIVE (not paused)"
fi

if [[ -f "${FAILED_SHA_FILE}" ]]; then
    echo "Last failed SHA:      $(tr -d '[:space:]' < "${FAILED_SHA_FILE}")"
fi

# Remote approved SHA
LS_OUT="$(GIT_TERMINAL_PROMPT=0 timeout "${KVLP_GIT_TIMEOUT}" \
    git ls-remote "${KVLP_REPO_URL}" "${KVLP_APPROVED_REF}" 2>/dev/null || true)"
if [[ -n "${LS_OUT}" ]]; then
    REMOTE_SHA="$(printf '%s\n' "${LS_OUT}" | awk '{print $1; exit}')"
    echo "Remote approved SHA:  ${REMOTE_SHA} (${KVLP_APPROVED_REF})"
else
    echo "Remote approved SHA:  <unreachable or unset> (${KVLP_REPO_URL} ${KVLP_APPROVED_REF})"
fi

# Available releases
echo ""
echo "--- Available Releases (${KVLP_RELEASES_DIR}) ---"
PREV_TARGET=""
if [[ -f "${PREV_RELEASE_FILE}" ]]; then
    PREV_TARGET="$(tr -d '[:space:]' < "${PREV_RELEASE_FILE}")"
fi

if [[ -d "${KVLP_RELEASES_DIR}" ]]; then
    FOUND=0
    while IFS= read -r dir; do
        [[ -z "${dir}" ]] && continue
        FOUND=1
        name="$(basename "${dir}")"
        tags=""
        [[ "${dir}" == "${CURRENT_TARGET}" ]] && tags="${tags} [active]"
        [[ -n "${PREV_TARGET}" && "${dir}" == "${PREV_TARGET}" ]] && tags="${tags} [previous]"
        printf '  %s%s\n' "${name}" "${tags}"
    done < <(
        find "${KVLP_RELEASES_DIR}" -mindepth 1 -maxdepth 1 -type d ! -name '.*' -printf '%T@ %p\n' 2>/dev/null \
            | sort -rn \
            | awk '{print $2}'
    )
    if [[ "${FOUND}" -eq 0 ]]; then
        echo "  <none>"
    fi
else
    echo "  <releases directory does not exist>"
fi

# Systemd status (when available)
echo ""
echo "--- Systemd Timer & Service ---"
if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
    systemctl status kvlp-deploy.timer --no-pager --lines=0 2>&1 || true
    echo ""
    systemctl status kvlp-deploy.service --no-pager --lines=0 2>&1 || true
else
    echo "  systemd is not active in this environment."
fi

# Recent log entries
echo ""
echo "--- Recent Log Entries (${KVLP_LOG_FILE}) ---"
if [[ -f "${KVLP_LOG_FILE}" ]]; then
    tail -n 20 "${KVLP_LOG_FILE}"
else
    echo "  <no log file yet>"
fi
