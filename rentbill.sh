#!/usr/bin/env bash
#
# rentbill.sh — Linux install/run/status/logs/uninstall wrapper for RentBill
#
set -euo pipefail

BINARY_NAME="rentbill"
INSTALL_DIR="/usr/local/bin"
DB_PATH="${RENTBILL_DB_PATH:-/var/lib/rentbill/rentbill.db}"
PORT="${RENTBILL_PORT:-8080}"
HOST="${RENTBILL_HOST:-127.0.0.1}"
SERVICE_NAME="rentbill"
SERVICE_FILE="/etc/systemd/system/${SERVICE_NAME}.service"
LOG_FILE="${RENTBILL_LOG_FILE:-/var/log/rentbill.log}"
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# ── Helpers ──
is_root() { [[ $EUID -eq 0 ]]; }
require_root() {
  if ! is_root; then
    echo "ERROR: This operation requires root. Run with sudo." >&2
    exit 1
  fi
}
binary_installed() { [[ -x "${INSTALL_DIR}/${BINARY_NAME}" ]]; }
service_active() { systemctl is-active --quiet "${SERVICE_NAME}" 2>/dev/null; }

# ── Commands ──
cmd_build() {
  echo "Building ${BINARY_NAME}..."
  (cd "${REPO_DIR}" && CGO_ENABLED=0 go build -o "${BINARY_NAME}" .)
  echo "Binary: ${REPO_DIR}/${BINARY_NAME}"
}

cmd_run() {
  if [[ ! -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
    echo "Binary not found. Building first..."
    cmd_build
  fi
  echo "Starting ${BINARY_NAME} on ${HOST}:${PORT} (GUI mode)..."
  CGO_ENABLED=0 "${REPO_DIR}/${BINARY_NAME}" -port "${PORT}" -host "${HOST}"
}

cmd_server() {
  if [[ ! -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
    cmd_build
  fi
  echo "Starting ${BINARY_NAME} in headless server mode on ${HOST}:${PORT}..."
  CGO_ENABLED=0 "${REPO_DIR}/${BINARY_NAME}" -server -port "${PORT}" -host "${HOST}"
}

cmd_share() {
  if [[ ! -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
    cmd_build
  fi
  echo "Starting ${BINARY_NAME} with LAN sharing on 0.0.0.0:${PORT}..."
  CGO_ENABLED=0 "${REPO_DIR}/${BINARY_NAME}" -share -port "${PORT}" -host 0.0.0.0
}

cmd_status() {
  if binary_installed && service_active; then
    echo "${BINARY_NAME} is running as a systemd service."
    systemctl status "${SERVICE_NAME}" --no-pager || true
  elif [[ -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
    echo "${BINARY_NAME} binary exists at ${REPO_DIR}/${BINARY_NAME} (not installed as service)."
  else
    echo "${BINARY_NAME} is not installed."
  fi
}

cmd_logs() {
  if [[ -f "${LOG_FILE}" ]]; then
    tail -f "${LOG_FILE}"
  elif service_active; then
    journalctl -u "${SERVICE_NAME}" -f
  else
    echo "No log file at ${LOG_FILE} and service is not active."
  fi
}

cmd_install() {
  require_root

  if [[ ! -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
    echo "Building ${BINARY_NAME}..."
    (cd "${REPO_DIR}" && CGO_ENABLED=0 go build -o "${BINARY_NAME}" .)
  fi

  echo "Installing ${BINARY_NAME} to ${INSTALL_DIR}/..."
  cp "${REPO_DIR}/${BINARY_NAME}" "${INSTALL_DIR}/${BINARY_NAME}"
  chmod 0755 "${INSTALL_DIR}/${BINARY_NAME}"

  # Create data directory
  install -d -m 0755 "$(dirname "${DB_PATH}")"

  # Create systemd service
  cat > "${SERVICE_FILE}" <<EOF
[Unit]
Description=RentBill Rental & Billing Server
After=network.target

[Service]
Type=simple
ExecStart=${INSTALL_DIR}/${BINARY_NAME} -share -port ${PORT} -host 0.0.0.0
Restart=always
RestartSec=5
Environment=RENTBILL_DB_PATH=${DB_PATH}
Environment=RENTBILL_PORT=${PORT}
Environment=RENTBILL_HOST=0.0.0.0

[Install]
WantedBy=multi-user.target
EOF

  systemctl daemon-reload
  systemctl enable "${SERVICE_NAME}"
  systemctl start "${SERVICE_NAME}"

  echo "${BINARY_NAME} installed and started."
  echo "  Binary:   ${INSTALL_DIR}/${BINARY_NAME}"
  echo "  DB path:  ${DB_PATH}"
  echo "  Port:     ${PORT}"
  echo "  URL:      http://$(hostname -I | awk '{print $1}'):${PORT}"
  echo ""
  echo "Manage with: systemctl {start|stop|status} ${SERVICE_NAME}"
}

cmd_uninstall() {
  require_root

  if service_active; then
    systemctl stop "${SERVICE_NAME}" || true
    systemctl disable "${SERVICE_NAME}" || true
  fi

  rm -f "${SERVICE_FILE}"
  systemctl daemon-reload

  if binary_installed; then
    rm -f "${INSTALL_DIR}/${BINARY_NAME}"
    echo "${BINARY_NAME} removed from ${INSTALL_DIR}/."
  fi

  echo "${BINARY_NAME} uninstalled."
}

cmd_help() {
  cat <<EOF
Usage: $0 {build|run|server|share|status|logs|install|uninstall|help}

  build    Build the rentbill static binary
  run      Run in GUI mode (Chromium app window)
  server   Run in headless server mode
  share    Run with LAN sharing (0.0.0.0)
  status   Show service status
  logs     Follow logs
  install  Install as systemd service (requires root)
  uninstall Remove systemd service and binary
  help     Show this help

Environment variables:
  RENTBILL_DB_PATH   SQLite database path (default: /var/lib/rentbill/rentbill.db)
  RENTBILL_PORT      HTTP port (default: 8080)
  RENTBILL_HOST      Bind host (default: 127.0.0.1)
  RENTBILL_LOG_FILE  Log file path (default: /var/log/rentbill.log)

Examples:
  $0 build
  $0 run
  $0 share
  sudo $0 install
  sudo $0 uninstall
EOF
}

# ── Main ──
case "${1:-help}" in
  build)   cmd_build ;;
  run)     cmd_run ;;
  server)  cmd_server ;;
  share)   cmd_share ;;
  status)  cmd_status ;;
  logs)    cmd_logs ;;
  install) cmd_install ;;
  uninstall) cmd_uninstall ;;
  help|*)  cmd_help ;;
esac
