#!/usr/bin/env bash
set -euo pipefail

# Idempotent Ubuntu homelab setup script for kvlp.in pull-based deployments.
#
# Run with sudo:
#   sudo ./deploy/homelab/install.sh
#
# Optional environment overrides:
#   KVLP_PORT          Loopback Nginx listen port  (default: 8085)
#   KVLP_BASE_DIR      Web root base directory     (default: /var/www/kvlp.in)
#   KVLP_REPO_URL      Read-only Git repo URL      (default: https://github.com/kevalpattani/website.git)
#   KVLP_KEEP_RELEASES Retained release count      (default: 5)
#
# Safety guarantees:
# - Never opens inbound firewall ports.
# - Never modifies unrelated Nginx configs.
# - Never modifies /etc/cloudflared/config.yml (prints exact manual ingress snippet).

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

KVLP_PORT="${KVLP_PORT:-8085}"
KVLP_BASE_DIR="${KVLP_BASE_DIR:-/var/www/kvlp.in}"
KVLP_REPO_URL="${KVLP_REPO_URL:-https://github.com/kevalpattani/website.git}"
KVLP_KEEP_RELEASES="${KVLP_KEEP_RELEASES:-5}"

DEPLOY_USER="kvlp-deploy"
WEB_GROUP="www-data"
LIB_DIR="/usr/local/lib/kvlp-deploy"
CACHE_BASE="/var/lib/kvlp-deploy"
LOG_DIR="/var/log/kvlp-deploy"
ETC_DIR="/etc/kvlp-deploy"
ENV_FILE="${ETC_DIR}/env"
NGINX_AVAIL="/etc/nginx/sites-available/kvlp.in.conf"
NGINX_ENABLED="/etc/nginx/sites-enabled/kvlp.in.conf"
SYSTEMD_DIR="/etc/systemd/system"

if [[ "${EUID}" -ne 0 ]]; then
    echo "ERROR: Please run this installer as root (e.g., sudo $0)." >&2
    exit 1
fi

if ! [[ "${KVLP_PORT}" =~ ^[0-9]+$ ]] || (( KVLP_PORT < 1024 || KVLP_PORT > 65535 )); then
    echo "ERROR: KVLP_PORT must be an unprivileged port between 1024 and 65535 (got '${KVLP_PORT}')." >&2
    exit 1
fi

echo "==> Checking prerequisites..."
for cmd in git curl flock nginx ss systemctl; do
    if ! command -v "${cmd}" >/dev/null 2>&1; then
        echo "ERROR: Required tool '${cmd}' is not installed." >&2
        exit 1
    fi
done

for build_cmd in go node npm; do
    if ! command -v "${build_cmd}" >/dev/null 2>&1 && [[ ! -x "/usr/local/go/bin/${build_cmd}" ]]; then
        echo "WARNING: Build tool '${build_cmd}' was not found on PATH. Install Go (1.26+) and Node.js (22+) before the first production deploy." >&2
    fi
done

echo "==> Checking port 127.0.0.1:${KVLP_PORT} availability..."
PORT_LISTENERS="$(ss -tlnp 2>/dev/null | grep -E "127\.0\.0\.1:${KVLP_PORT}\b|\*:${KVLP_PORT}\b|\[::\]:${KVLP_PORT}\b" || true)"
if [[ -n "${PORT_LISTENERS}" ]]; then
    if [[ -f "${NGINX_AVAIL}" ]] && printf '%s\n' "${PORT_LISTENERS}" | grep -q 'nginx'; then
        echo "    Port ${KVLP_PORT} is already bound by Nginx (existing kvlp.in install); continuing idempotently."
    else
        echo "ERROR: Port ${KVLP_PORT} is already in use by another process:" >&2
        printf '%s\n' "${PORT_LISTENERS}" >&2
        echo "Re-run with a free port, e.g.: sudo KVLP_PORT=8086 $0" >&2
        exit 1
    fi
fi

echo "==> Ensuring group '${WEB_GROUP}' and system user '${DEPLOY_USER}' exist..."
if ! getent group "${WEB_GROUP}" >/dev/null 2>&1; then
    groupadd --system "${WEB_GROUP}"
fi
if ! id -u "${DEPLOY_USER}" >/dev/null 2>&1; then
    useradd \
        --system \
        --gid "${WEB_GROUP}" \
        --home-dir "${CACHE_BASE}" \
        --create-home \
        --shell /usr/sbin/nologin \
        --comment "Unprivileged kvlp.in pull deployer" \
        "${DEPLOY_USER}"
fi

echo "==> Creating directories with least-privilege ownership (${DEPLOY_USER}:${WEB_GROUP})..."
install -d -m 0755 -o "${DEPLOY_USER}" -g "${WEB_GROUP}" \
    "${KVLP_BASE_DIR}" \
    "${KVLP_BASE_DIR}/releases" \
    "${KVLP_BASE_DIR}/state" \
    "${CACHE_BASE}" \
    "${CACHE_BASE}/cache" \
    "${LOG_DIR}"
install -d -m 0755 -o root -g root "${LIB_DIR}" "${ETC_DIR}"

echo "==> Installing deployment scripts into ${LIB_DIR}..."
for script in deploy.sh rollback.sh resume.sh status.sh; do
    install -m 0755 -o root -g root "${SCRIPT_DIR}/${script}" "${LIB_DIR}/${script}"
done

# Convenience operator symlinks on PATH
ln -sfn "${LIB_DIR}/deploy.sh"   /usr/local/bin/kvlp-deploy
ln -sfn "${LIB_DIR}/rollback.sh" /usr/local/bin/kvlp-rollback
ln -sfn "${LIB_DIR}/resume.sh"   /usr/local/bin/kvlp-resume
ln -sfn "${LIB_DIR}/status.sh"   /usr/local/bin/kvlp-status

if [[ ! -f "${ENV_FILE}" ]]; then
    echo "==> Writing default environment configuration to ${ENV_FILE}..."
    cat > "${ENV_FILE}" <<EOF
# Configuration for kvlp-deploy.service
KVLP_BASE_DIR=${KVLP_BASE_DIR}
KVLP_REPO_URL=${KVLP_REPO_URL}
KVLP_APPROVED_REF=refs/heads/production-approved
KVLP_ORIGIN_URL=http://127.0.0.1:${KVLP_PORT}
KVLP_SITE_URL=https://kvlp.in
KVLP_KEEP_RELEASES=${KVLP_KEEP_RELEASES}
KVLP_CACHE_DIR=${CACHE_BASE}/cache
KVLP_LOG_FILE=${LOG_DIR}/deploy.log
EOF
    chmod 0644 "${ENV_FILE}"
    chown root:root "${ENV_FILE}"
else
    echo "==> Preserving existing ${ENV_FILE} (already exists)."
fi

echo "==> Installing Nginx vhost (${NGINX_AVAIL}) without modifying unrelated sites..."
TMP_NGINX="$(mktemp)"
sed \
    -e "s|127\.0\.0\.1:8085|127.0.0.1:${KVLP_PORT}|g" \
    -e "s|/var/www/kvlp\.in|${KVLP_BASE_DIR}|g" \
    "${SCRIPT_DIR}/nginx-kvlp.in.conf" > "${TMP_NGINX}"

install -m 0644 -o root -g root "${TMP_NGINX}" "${NGINX_AVAIL}"
rm -f "${TMP_NGINX}"
ln -sfn "${NGINX_AVAIL}" "${NGINX_ENABLED}"

echo "==> Validating and reloading Nginx..."
nginx -t
systemctl reload nginx

echo "==> Installing systemd service and timer..."
TMP_SVC="$(mktemp)"
sed \
    -e "s|ReadWritePaths=/var/www/kvlp\.in|ReadWritePaths=${KVLP_BASE_DIR}|g" \
    "${SCRIPT_DIR}/kvlp-deploy.service" > "${TMP_SVC}"
install -m 0644 -o root -g root "${TMP_SVC}" "${SYSTEMD_DIR}/kvlp-deploy.service"
rm -f "${TMP_SVC}"
install -m 0644 -o root -g root "${SCRIPT_DIR}/kvlp-deploy.timer" "${SYSTEMD_DIR}/kvlp-deploy.timer"

systemctl daemon-reload
systemctl enable --now kvlp-deploy.timer

cat <<EOF

================================================================================
kvlp.in Homelab Setup Complete!
================================================================================

Installed components:
  - Nginx vhost:      ${NGINX_AVAIL} (listening on 127.0.0.1:${KVLP_PORT})
  - Web root:         ${KVLP_BASE_DIR}/current
  - Systemd service:  kvlp-deploy.service (user: ${DEPLOY_USER})
  - Systemd timer:    kvlp-deploy.timer (every 1 minute, enabled & active)
  - Operator tools:   kvlp-status, kvlp-deploy, kvlp-rollback, kvlp-resume
  - Config file:      ${ENV_FILE}

MANUAL NEXT STEP — Cloudflare Tunnel Ingress (NOT modified automatically):
Add the following ingress rule to your existing /etc/cloudflared/config.yml
(above the catch-all http_status:404 rule), then reload cloudflared:

  ingress:
    - hostname: kvlp.in
      service: http://127.0.0.1:${KVLP_PORT}
    - hostname: www.kvlp.in
      service: http://127.0.0.1:${KVLP_PORT}
    # ... keep your existing services and final catch-all rule intact ...

Verify after reloading cloudflared:
  sudo -u ${DEPLOY_USER} kvlp-status
  systemctl list-timers kvlp-deploy.timer
  curl -i http://127.0.0.1:${KVLP_PORT}/build-sha.txt
================================================================================
EOF
