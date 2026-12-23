#!/usr/bin/env bash
set -euo pipefail

# Clears manual rollback pause (and any failed-sha skip marker) for kvlp.in.
#
# Usage:
#   resume.sh [--deploy]
#
# Options:
#   --deploy, -d   Immediately run deploy.sh after clearing the pause marker.

SCRIPT_DIR="$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" && pwd)"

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
KVLP_STATE_DIR="${KVLP_STATE_DIR:-${KVLP_BASE_DIR}/state}"

if [[ -z "${KVLP_LOG_FILE:-}" ]]; then
    if [[ -d "/var/log/kvlp-deploy" && -w "/var/log/kvlp-deploy" ]]; then
        KVLP_LOG_FILE="/var/log/kvlp-deploy/deploy.log"
    else
        KVLP_LOG_FILE="${KVLP_STATE_DIR}/deploy.log"
    fi
fi

LOCK_FILE="${KVLP_STATE_DIR}/deploy.lock"
PAUSED_FILE="${KVLP_STATE_DIR}/paused-at-sha"
FAILED_SHA_FILE="${KVLP_STATE_DIR}/failed-sha"

TRIGGER_DEPLOY=0

while [[ $# -gt 0 ]]; do
    case "$1" in
        --deploy|-d)
            TRIGGER_DEPLOY=1
            shift
            ;;
        -h|--help)
            echo "Usage: $0 [--deploy]"
            exit 0
            ;;
        *)
            echo "Unknown argument: $1" >&2
            exit 2
            ;;
    esac
done

log() {
    local ts
    ts="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
    local line="[${ts}] [INFO] [resume] $*"
    printf '%s\n' "${line}"
    if [[ -n "${KVLP_LOG_FILE}" ]]; then
        local log_dir
        log_dir="$(dirname "${KVLP_LOG_FILE}")"
        if [[ -d "${log_dir}" && -w "${log_dir}" ]]; then
            printf '%s\n' "${line}" >> "${KVLP_LOG_FILE}" 2>/dev/null || true
        fi
    fi
}

mkdir -p "${KVLP_STATE_DIR}"

(
    exec 9>"${LOCK_FILE}"
    flock 9

    WAS_PAUSED=0
    if [[ -f "${PAUSED_FILE}" ]]; then
        PREV_PAUSE="$(tr -d '[:space:]' < "${PAUSED_FILE}")"
        rm -f "${PAUSED_FILE}"
        log "Cleared rollback pause marker (${PREV_PAUSE})."
        WAS_PAUSED=1
    fi

    if [[ -f "${FAILED_SHA_FILE}" ]]; then
        PREV_FAILED="$(tr -d '[:space:]' < "${FAILED_SHA_FILE}")"
        rm -f "${FAILED_SHA_FILE}"
        log "Cleared failed-SHA marker (${PREV_FAILED})."
        WAS_PAUSED=1
    fi

    if [[ "${WAS_PAUSED}" -eq 0 ]]; then
        log "Deployments were not paused."
    fi
)

if [[ "${TRIGGER_DEPLOY}" -eq 1 ]]; then
    log "Triggering deploy.sh now..."
    exec "${SCRIPT_DIR}/deploy.sh"
fi
