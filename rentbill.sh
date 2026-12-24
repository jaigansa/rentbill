#!/usr/bin/env bash
#
# rentbill.sh — Linux install/run/status/logs/uninstall wrapper for RentBill
# Supports both single-user (--user) and system-wide (--global) installations.
#
set -euo pipefail

BINARY_NAME="rentbill"
SERVICE_NAME="rentbill"
PORT="${RENTBILL_PORT:-8080}"
HOST="${RENTBILL_HOST:-127.0.0.1}"
LOG_FILE="${RENTBILL_LOG_FILE:-/var/log/rentbill.log}"
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Scope-specific paths populated by configure_scope()
INSTALL_SCOPE=""
INSTALL_DIR=""
DB_PATH=""
SERVICE_DIR=""
SERVICE_FILE=""
DESKTOP_FILE=""
ICON_FILE=""
AUTOSTART_FILE=""
CONFIG_DB_FILE=""

# ── Helpers ──
is_root() { [[ $EUID -eq 0 ]]; }

has_system_systemd() {
  command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]
}

has_user_systemd() {
  command -v systemctl >/dev/null 2>&1 && systemctl --user list-units >/dev/null 2>&1
}

configure_scope() {
  local scope="$1"
  case "${scope}" in
    user)
      INSTALL_SCOPE="user"
      local bin_home="${XDG_BIN_HOME:-${HOME}/.local/bin}"
      local data_home="${XDG_DATA_HOME:-${HOME}/.local/share}"
      local config_home="${XDG_CONFIG_HOME:-${HOME}/.config}"
      INSTALL_DIR="${RENTBILL_INSTALL_DIR:-${bin_home}}"
      DB_PATH="${RENTBILL_DB_PATH:-${data_home}/${BINARY_NAME}/${BINARY_NAME}.db}"
      SERVICE_DIR="${config_home}/systemd/user"
      SERVICE_FILE="${SERVICE_DIR}/${SERVICE_NAME}.service"
      DESKTOP_FILE="${data_home}/applications/${BINARY_NAME}.desktop"
      ICON_FILE="${data_home}/icons/hicolor/scalable/apps/${BINARY_NAME}.svg"
      AUTOSTART_FILE="${config_home}/autostart/${BINARY_NAME}-kiosk.desktop"
      CONFIG_DB_FILE="${config_home}/${BINARY_NAME}/db_path"
      ;;
    global)
      INSTALL_SCOPE="global"
      INSTALL_DIR="${RENTBILL_INSTALL_DIR:-/usr/local/bin}"
      DB_PATH="${RENTBILL_DB_PATH:-/var/lib/${BINARY_NAME}/${BINARY_NAME}.db}"
      SERVICE_DIR="/etc/systemd/system"
      SERVICE_FILE="${SERVICE_DIR}/${SERVICE_NAME}.service"
      DESKTOP_FILE="/usr/local/share/applications/${BINARY_NAME}.desktop"
      ICON_FILE="/usr/local/share/icons/hicolor/scalable/apps/${BINARY_NAME}.svg"
      AUTOSTART_FILE="/etc/xdg/autostart/${BINARY_NAME}-kiosk.desktop"
      CONFIG_DB_FILE=""
      ;;
    *)
      echo "ERROR: Unknown install scope '${scope}'. Use 'user' or 'global'." >&2
      exit 1
      ;;
  esac
}

validate_scope_privileges() {
  local scope="$1"
  local action="${2:-install}"
  if [[ "${scope}" == "global" ]] && ! is_root; then
    echo "ERROR: Global ${action} requires root. Run with sudo:" >&2
    echo "  sudo $0 ${action} --global" >&2
    exit 1
  fi
  if [[ "${scope}" == "user" ]] && is_root; then
    echo "ERROR: Single-user ${action} must not be run as root/sudo." >&2
    echo "Run as your normal user:" >&2
    echo "  $0 ${action} --user" >&2
    exit 1
  fi
}

binary_installed() {
  [[ -n "${INSTALL_DIR}" && -x "${INSTALL_DIR}/${BINARY_NAME}" ]]
}

system_service_active() {
  has_system_systemd && systemctl is-active --quiet "${SERVICE_NAME}" 2>/dev/null
}

user_service_active() {
  has_user_systemd && systemctl --user is-active --quiet "${SERVICE_NAME}" 2>/dev/null
}

service_active() {
  if [[ "${INSTALL_SCOPE}" == "user" ]]; then
    user_service_active
  else
    system_service_active
  fi
}

resolve_abs_db_path() {
  local raw="$1"
  if [[ "${raw}" == "~" ]]; then
    raw="${HOME}"
  elif [[ "${raw}" == "~/"* ]]; then
    raw="${HOME}/${raw#~/}"
  fi

  if [[ "${raw}" == */ || -d "${raw}" ]]; then
    raw="${raw%/}/${BINARY_NAME}.db"
  fi

  local dir base
  dir="$(dirname "${raw}")"
  base="$(basename "${raw}")"
  if [[ -d "${dir}" ]]; then
    dir="$(cd "${dir}" && pwd)"
  elif [[ "${dir}" != /* ]]; then
    dir="$(pwd)/${dir}"
  fi
  echo "${dir}/${base}"
}

read_service_db_path() {
  if [[ -n "${SERVICE_FILE}" && -f "${SERVICE_FILE}" ]]; then
    sed -n 's/^Environment=RENTBILL_DB_PATH=//p' "${SERVICE_FILE}" | head -n 1
  fi
}

read_effective_db_path() {
  local svc_db
  svc_db="$(read_service_db_path)"
  if [[ -n "${svc_db}" ]]; then
    echo "${svc_db}"
    return 0
  fi
  if [[ -n "${CONFIG_DB_FILE}" && -f "${CONFIG_DB_FILE}" ]]; then
    local saved
    saved="$(tr -d '\r\n' < "${CONFIG_DB_FILE}")"
    if [[ -n "${saved}" ]]; then
      echo "${saved}"
      return 0
    fi
  fi
  echo "${DB_PATH}"
}

save_user_db_path() {
  local target_path="$1"
  if [[ -z "${CONFIG_DB_FILE}" ]]; then
    return 0
  fi
  local default_path="${XDG_DATA_HOME:-${HOME}/.local/share}/${BINARY_NAME}/${BINARY_NAME}.db"
  if [[ -z "${target_path}" || "${target_path}" == "${default_path}" ]]; then
    rm -f "${CONFIG_DB_FILE}"
  else
    install -d -m 0700 "$(dirname "${CONFIG_DB_FILE}")"
    printf '%s\n' "${target_path}" > "${CONFIG_DB_FILE}"
    chmod 0600 "${CONFIG_DB_FILE}"
  fi
}

ensure_binary() {
  local force_build="${1:-0}"
  if [[ -x "${REPO_DIR}/${BINARY_NAME}" && "${force_build}" -eq 0 ]]; then
    return 0
  fi

  if is_root && [[ -n "${SUDO_USER:-}" && "${SUDO_USER}" != "root" ]]; then
    echo "Building ${BINARY_NAME} as ${SUDO_USER}..."
    if ! sudo -u "${SUDO_USER}" env PATH="${PATH}:/usr/local/go/bin" bash -c "cd '${REPO_DIR}' && CGO_ENABLED=0 go build -o '${BINARY_NAME}' ."; then
      echo "ERROR: Failed to build binary. Build as your user first: $0 build" >&2
      exit 1
    fi
  else
    cmd_build
  fi
}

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
  "${REPO_DIR}/${BINARY_NAME}" -port "${PORT}" -host "${HOST}"
}

cmd_server() {
  local rebuild=0
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --build|-b)
        rebuild=1
        ;;
      --help|-h)
        cmd_help
        exit 0
        ;;
      *)
        echo "ERROR: Unknown server option '$1'." >&2
        echo "Usage: $0 server [--build]" >&2
        exit 1
        ;;
    esac
    shift
  done

  if [[ "${rebuild}" -eq 1 || ! -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
    cmd_build
  fi
  echo "Starting ${BINARY_NAME} in headless server mode on ${HOST}:${PORT}..."
  "${REPO_DIR}/${BINARY_NAME}" -server -port "${PORT}" -host "${HOST}"
}

cmd_share() {
  if [[ ! -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
    cmd_build
  fi
  echo "Starting ${BINARY_NAME} with LAN sharing on 0.0.0.0:${PORT}..."
  "${REPO_DIR}/${BINARY_NAME}" -share -port "${PORT}" -host 0.0.0.0
}

cmd_kiosk() {
  local share_flag=""
  local bind_host="${HOST}"

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --share)
        share_flag="-share"
        bind_host="0.0.0.0"
        ;;
      --help|-h)
        cmd_help
        exit 0
        ;;
      *)
        echo "ERROR: Unknown kiosk option '$1'." >&2
        echo "Usage: $0 kiosk [--share]" >&2
        exit 1
        ;;
    esac
    shift
  done

  if [[ ! -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
    echo "Binary not found. Building first..."
    cmd_build
  fi

  local args=(-kiosk -port "${PORT}" -host "${bind_host}")
  if [[ -n "${share_flag}" || "${bind_host}" == "0.0.0.0" ]]; then
    args+=(-share)
  fi

  echo "Starting ${BINARY_NAME} in full-screen kiosk browser on ${bind_host}:${PORT}..."
  "${REPO_DIR}/${BINARY_NAME}" "${args[@]}"
}

print_scope_status() {
  local scope="$1"
  configure_scope "${scope}"
  local label="Single-user"
  [[ "${scope}" == "global" ]] && label="Global"

  local installed="no"
  local svc_state="not configured"
  local kiosk_state="disabled"

  if binary_installed; then
    installed="yes (${INSTALL_DIR}/${BINARY_NAME})"
  fi

  if [[ -f "${SERVICE_FILE}" ]]; then
    if service_active; then
      svc_state="active"
    else
      svc_state="inactive (${SERVICE_FILE})"
    fi
  fi

  if [[ -f "${AUTOSTART_FILE}" ]]; then
    kiosk_state="enabled (${AUTOSTART_FILE})"
  fi

  echo "[${label}]"
  echo "  Binary:   ${installed}"
  echo "  Service:  ${svc_state}"
  echo "  Kiosk:    ${kiosk_state}"
  echo "  DB path:  $(read_effective_db_path)"

  if [[ -f "${SERVICE_FILE}" ]] && service_active; then
    if [[ "${scope}" == "user" ]]; then
      systemctl --user status "${SERVICE_NAME}" --no-pager || true
    else
      systemctl status "${SERVICE_NAME}" --no-pager || true
    fi
  fi
}

cmd_status() {
  local scope="${1:-}"
  case "${scope}" in
    --user|-u|user)
      print_scope_status "user"
      ;;
    --global|-g|global|--system)
      print_scope_status "global"
      ;;
    "")
      print_scope_status "global"
      echo ""
      if ! is_root; then
        print_scope_status "user"
        echo ""
      fi
      if [[ -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
        echo "[Local repo]"
        echo "  Binary:   ${REPO_DIR}/${BINARY_NAME}"
      else
        echo "[Local repo]"
        echo "  Binary:   not built"
      fi
      ;;
    *)
      echo "ERROR: Unknown status option '${scope}'. Use --user or --global." >&2
      exit 1
      ;;
  esac
}

cmd_logs() {
  local scope="${1:-}"
  case "${scope}" in
    --user|-u|user)
      if has_user_systemd; then
        journalctl --user -u "${SERVICE_NAME}" -f
      else
        echo "ERROR: systemd user session is not available." >&2
        exit 1
      fi
      ;;
    --global|-g|global|--system)
      if [[ -f "${LOG_FILE}" ]]; then
        tail -f "${LOG_FILE}"
      elif has_system_systemd; then
        journalctl -u "${SERVICE_NAME}" -f
      else
        echo "No log file at ${LOG_FILE} and systemd is not available."
      fi
      ;;
    "")
      if [[ -n "${RENTBILL_LOG_FILE:-}" && -f "${LOG_FILE}" ]]; then
        tail -f "${LOG_FILE}"
      elif ! is_root && user_service_active; then
        journalctl --user -u "${SERVICE_NAME}" -f
      elif system_service_active; then
        journalctl -u "${SERVICE_NAME}" -f
      elif [[ -f "${LOG_FILE}" ]]; then
        tail -f "${LOG_FILE}"
      else
        echo "No log file at ${LOG_FILE} and no active ${SERVICE_NAME} service found."
      fi
      ;;
    *)
      echo "ERROR: Unknown logs option '${scope}'. Use --user or --global." >&2
      exit 1
      ;;
  esac
}

install_desktop_assets() {
  local kiosk_mode="${1:-0}"
  local share_mode="${2:-0}"
  local no_service="${3:-0}"
  local src_icon="${REPO_DIR}/public/icons/icon-512x512.svg"

  if [[ -f "${src_icon}" ]]; then
    install -d -m 0755 "$(dirname "${ICON_FILE}")"
    install -m 0644 "${src_icon}" "${ICON_FILE}"
  fi

  local exec_cmd="${INSTALL_DIR}/${BINARY_NAME} -port ${PORT}"
  if [[ "${kiosk_mode}" -eq 1 ]]; then
    exec_cmd="${INSTALL_DIR}/${BINARY_NAME} -kiosk -port ${PORT}"
    if [[ "${no_service}" -eq 1 && "${share_mode}" -eq 1 ]]; then
      exec_cmd="${exec_cmd} -share -host 0.0.0.0"
    fi
  fi

  install -d -m 0755 "$(dirname "${DESKTOP_FILE}")"
  cat > "${DESKTOP_FILE}" <<EOF
[Desktop Entry]
Version=1.0
Type=Application
Name=RentBill
Comment=Monthly Rent Billing & Accounting
Exec=${exec_cmd}
Icon=${BINARY_NAME}
Terminal=false
Categories=Office;Finance;
StartupNotify=true
EOF
  chmod 0644 "${DESKTOP_FILE}"

  if [[ "${kiosk_mode}" -eq 1 ]]; then
    install -d -m 0755 "$(dirname "${AUTOSTART_FILE}")"
    cat > "${AUTOSTART_FILE}" <<EOF
[Desktop Entry]
Version=1.0
Type=Application
Name=RentBill Kiosk
Comment=RentBill Full-Screen Browser
Exec=${exec_cmd}
Icon=${BINARY_NAME}
Terminal=false
X-GNOME-Autostart-enabled=true
EOF
    chmod 0644 "${AUTOSTART_FILE}"
  else
    rm -f "${AUTOSTART_FILE}"
  fi

  if command -v update-desktop-database >/dev/null 2>&1; then
    update-desktop-database "$(dirname "${DESKTOP_FILE}")" >/dev/null 2>&1 || true
  fi
}

install_systemd_service() {
  local share_mode="$1"
  local service_host="$2"
  local lock_db_env="${3:-0}"
  local exec_args="-server -port ${PORT} -host ${service_host}"
  local wanted_by="multi-user.target"
  local db_env_line=""

  if [[ "${share_mode}" -eq 1 ]]; then
    exec_args="-server -share -port ${PORT} -host 0.0.0.0"
    service_host="0.0.0.0"
  fi

  if [[ "${INSTALL_SCOPE}" == "global" || "${lock_db_env}" -eq 1 ]]; then
    db_env_line="Environment=RENTBILL_DB_PATH=${DB_PATH}"
  fi

  if [[ "${INSTALL_SCOPE}" == "user" ]]; then
    wanted_by="default.target"
    if ! has_user_systemd; then
      echo "Note: systemd user session not available; skipping service setup."
      return 1
    fi
  else
    if ! has_system_systemd; then
      echo "Note: systemd is not running; skipping service setup."
      return 1
    fi
  fi

  install -d -m 0755 "${SERVICE_DIR}"
  {
    cat <<EOF
[Unit]
Description=RentBill Rental & Billing Server
After=network.target

[Service]
Type=simple
ExecStart=${INSTALL_DIR}/${BINARY_NAME} ${exec_args}
Restart=always
RestartSec=5
EOF
    [[ -n "${db_env_line}" ]] && echo "${db_env_line}"
    cat <<EOF
Environment=RENTBILL_PORT=${PORT}
Environment=RENTBILL_HOST=${service_host}

[Install]
WantedBy=${wanted_by}
EOF
  } > "${SERVICE_FILE}"
  chmod 0644 "${SERVICE_FILE}"

  if [[ "${INSTALL_SCOPE}" == "user" ]]; then
    systemctl --user daemon-reload
    systemctl --user enable "${SERVICE_NAME}"
    systemctl --user restart "${SERVICE_NAME}"
  else
    systemctl daemon-reload
    systemctl enable "${SERVICE_NAME}"
    systemctl restart "${SERVICE_NAME}"
  fi
  return 0
}

cmd_install() {
  local scope=""
  local share_mode=""
  local kiosk_mode=0
  local no_service=0
  local force_build=0
  local custom_db_path=""

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --user|-u|user)
        scope="user"
        ;;
      --global|-g|global|--system)
        scope="global"
        ;;
      --share)
        share_mode=1
        ;;
      --local)
        share_mode=0
        ;;
      --kiosk)
        kiosk_mode=1
        ;;
      --db-path)
        if [[ $# -lt 2 || -z "$2" ]]; then
          echo "ERROR: --db-path requires a file path." >&2
          exit 1
        fi
        custom_db_path="$2"
        shift
        ;;
      --db-path=*)
        custom_db_path="${1#--db-path=}"
        ;;
      --no-service)
        no_service=1
        ;;
      --build)
        force_build=1
        ;;
      --help|-h)
        cmd_help
        exit 0
        ;;
      *)
        echo "ERROR: Unknown install option '$1'." >&2
        echo "Usage: $0 install [--user|--global] [--share|--local] [--kiosk] [--db-path <path>] [--no-service] [--build]" >&2
        exit 1
        ;;
    esac
    shift
  done

  if [[ -z "${scope}" ]]; then
    if is_root; then
      scope="global"
    else
      scope="user"
    fi
  fi

  validate_scope_privileges "${scope}" "install"
  configure_scope "${scope}"

  local lock_db_env=0
  if [[ -n "${custom_db_path}" ]]; then
    DB_PATH="$(resolve_abs_db_path "${custom_db_path}")"
  elif [[ -n "${RENTBILL_DB_PATH:-}" ]]; then
    DB_PATH="$(resolve_abs_db_path "${RENTBILL_DB_PATH}")"
    lock_db_env=1
  else
    DB_PATH="$(read_effective_db_path)"
  fi

  if [[ "${scope}" == "user" && "${lock_db_env}" -eq 0 ]]; then
    save_user_db_path "${DB_PATH}"
  fi

  if [[ -z "${share_mode}" ]]; then
    if [[ "${scope}" == "global" || "${HOST}" == "0.0.0.0" ]]; then
      share_mode=1
    else
      share_mode=0
    fi
  fi

  local service_host="${HOST}"
  if [[ "${share_mode}" -eq 1 ]]; then
    service_host="0.0.0.0"
  fi

  ensure_binary "${force_build}"

  echo "Installing ${BINARY_NAME} (${INSTALL_SCOPE}) to ${INSTALL_DIR}/..."
  install -d -m 0755 "${INSTALL_DIR}"
  local tmp_bin="${INSTALL_DIR}/.${BINARY_NAME}.tmp.$$"
  install -m 0755 "${REPO_DIR}/${BINARY_NAME}" "${tmp_bin}"
  mv -f "${tmp_bin}" "${INSTALL_DIR}/${BINARY_NAME}"

  # Create database directory
  install -d -m 0700 "$(dirname "${DB_PATH}")"

  # Install desktop entry, icon, and optional kiosk autostart
  install_desktop_assets "${kiosk_mode}" "${share_mode}" "${no_service}"

  local service_installed=0
  if [[ "${no_service}" -eq 0 ]]; then
    if install_systemd_service "${share_mode}" "${service_host}" "${lock_db_env}"; then
      service_installed=1
    fi
  fi

  echo ""
  echo "${BINARY_NAME} (${INSTALL_SCOPE}) installed successfully."
  echo "  Binary:   ${INSTALL_DIR}/${BINARY_NAME}"
  echo "  DB path:  ${DB_PATH}"
  echo "  Desktop:  ${DESKTOP_FILE}"
  if [[ "${kiosk_mode}" -eq 1 ]]; then
    echo "  Kiosk:    enabled (${AUTOSTART_FILE})"
  fi
  if [[ "${service_installed}" -eq 1 ]]; then
    echo "  Service:  ${SERVICE_FILE}"
    echo "  Port:     ${PORT}"
    if [[ "${share_mode}" -eq 1 ]]; then
      local lan_ip
      lan_ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
      echo "  URL:      http://127.0.0.1:${PORT}"
      if [[ -n "${lan_ip}" ]]; then
        echo "  LAN URL:  http://${lan_ip}:${PORT}"
      fi
    else
      echo "  URL:      http://${service_host}:${PORT}"
    fi
    echo ""
    if [[ "${INSTALL_SCOPE}" == "user" ]]; then
      echo "Manage service: systemctl --user {start|stop|restart|status} ${SERVICE_NAME}"
    else
      echo "Manage service: systemctl {start|stop|restart|status} ${SERVICE_NAME}"
    fi
  else
    echo "  Launch:   ${INSTALL_DIR}/${BINARY_NAME}"
  fi

  if [[ "${INSTALL_SCOPE}" == "user" && ":${PATH}:" != *":${INSTALL_DIR}:"* ]]; then
    echo ""
    echo "Note: ${INSTALL_DIR} is not in your PATH. Add it to your shell profile:"
    echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
  fi
}

cmd_db_path() {
  local scope=""
  local new_path=""
  local reset_mode=0
  local copy_data=1

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --user|-u)
        scope="user"
        ;;
      --global|-g|--system)
        scope="global"
        ;;
      --reset)
        reset_mode=1
        ;;
      --no-copy)
        copy_data=0
        ;;
      --help|-h)
        cmd_help
        exit 0
        ;;
      -*)
        echo "ERROR: Unknown db-path option '$1'." >&2
        echo "Usage: $0 db-path [<new-path>|--reset] [--user|--global] [--no-copy]" >&2
        exit 1
        ;;
      *)
        if [[ -z "${new_path}" ]]; then
          new_path="$1"
        else
          echo "ERROR: Unexpected argument '$1'." >&2
          exit 1
        fi
        ;;
    esac
    shift
  done

  if [[ -z "${scope}" ]]; then
    if is_root; then
      scope="global"
    else
      configure_scope "user"
      if ! binary_installed && [[ ! -f "${SERVICE_FILE}" && ! -f "${CONFIG_DB_FILE}" ]]; then
        configure_scope "global"
        if binary_installed || [[ -f "${SERVICE_FILE}" ]]; then
          scope="global"
        else
          scope="user"
        fi
      else
        scope="user"
      fi
    fi
  fi

  configure_scope "${scope}"
  local old_path
  old_path="$(read_effective_db_path)"

  # Show current DB path if no new path or --reset given
  if [[ -z "${new_path}" && "${reset_mode}" -eq 0 ]]; then
    echo "Scope:    ${INSTALL_SCOPE}"
    echo "DB path:  ${old_path}"
    if [[ -n "$(read_service_db_path)" ]]; then
      echo "Source:   systemd unit (${SERVICE_FILE})"
    elif [[ -n "${CONFIG_DB_FILE}" && -f "${CONFIG_DB_FILE}" ]]; then
      echo "Source:   config file (${CONFIG_DB_FILE})"
    else
      echo "Source:   default"
    fi
    return 0
  fi

  validate_scope_privileges "${scope}" "db-path"

  local target_path
  if [[ "${reset_mode}" -eq 1 ]]; then
    if [[ "${scope}" == "user" ]]; then
      target_path="${XDG_DATA_HOME:-${HOME}/.local/share}/${BINARY_NAME}/${BINARY_NAME}.db"
    else
      target_path="/var/lib/${BINARY_NAME}/${BINARY_NAME}.db"
    fi
  else
    target_path="$(resolve_abs_db_path "${new_path}")"
  fi

  local was_active=0
  if service_active; then
    was_active=1
    echo "Stopping ${SERVICE_NAME} service before updating database path..."
    if [[ "${INSTALL_SCOPE}" == "user" ]]; then
      systemctl --user stop "${SERVICE_NAME}"
    else
      systemctl stop "${SERVICE_NAME}"
    fi
  fi

  install -d -m 0700 "$(dirname "${target_path}")"

  if [[ "${copy_data}" -eq 1 && "${old_path}" != "${target_path}" && -f "${old_path}" && ! -f "${target_path}" ]]; then
    echo "Copying existing database from ${old_path} to ${target_path}..."
    cp -p "${old_path}" "${target_path}"
    for suffix in -wal -shm; do
      if [[ -f "${old_path}${suffix}" ]]; then
        cp -p "${old_path}${suffix}" "${target_path}${suffix}"
      fi
    done
  fi

  if [[ "${INSTALL_SCOPE}" == "user" ]]; then
    save_user_db_path "${target_path}"
    if [[ -f "${SERVICE_FILE}" ]] && grep -q '^Environment=RENTBILL_DB_PATH=' "${SERVICE_FILE}"; then
      grep -v '^Environment=RENTBILL_DB_PATH=' "${SERVICE_FILE}" > "${SERVICE_FILE}.tmp.$$"
      mv -f "${SERVICE_FILE}.tmp.$$" "${SERVICE_FILE}"
      chmod 0644 "${SERVICE_FILE}"
      has_user_systemd && systemctl --user daemon-reload
    fi
  else
    if [[ -f "${SERVICE_FILE}" ]]; then
      if grep -q '^Environment=RENTBILL_DB_PATH=' "${SERVICE_FILE}"; then
        sed "s|^Environment=RENTBILL_DB_PATH=.*|Environment=RENTBILL_DB_PATH=${target_path}|" "${SERVICE_FILE}" > "${SERVICE_FILE}.tmp.$$"
      else
        sed "/^\[Service\]/a Environment=RENTBILL_DB_PATH=${target_path}" "${SERVICE_FILE}" > "${SERVICE_FILE}.tmp.$$"
      fi
      mv -f "${SERVICE_FILE}.tmp.$$" "${SERVICE_FILE}"
      chmod 0644 "${SERVICE_FILE}"
      has_system_systemd && systemctl daemon-reload
    else
      echo "Note: Global systemd service not found at ${SERVICE_FILE}; run 'sudo $0 install --global --db-path ${target_path}' to create it."
    fi
  fi

  if [[ "${was_active}" -eq 1 ]]; then
    echo "Restarting ${SERVICE_NAME} service..."
    if [[ "${INSTALL_SCOPE}" == "user" ]]; then
      systemctl --user start "${SERVICE_NAME}"
    else
      systemctl start "${SERVICE_NAME}"
    fi
  fi

  echo "Database path (${INSTALL_SCOPE}) updated:"
  echo "  Old: ${old_path}"
  echo "  New: ${target_path}"
}

cmd_uninstall() {
  local scope=""

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --user|-u|user)
        scope="user"
        ;;
      --global|-g|global|--system)
        scope="global"
        ;;
      --help|-h)
        cmd_help
        exit 0
        ;;
      *)
        echo "ERROR: Unknown uninstall option '$1'." >&2
        echo "Usage: $0 uninstall [--user|--global]" >&2
        exit 1
        ;;
    esac
    shift
  done

  if [[ -z "${scope}" ]]; then
    if is_root; then
      scope="global"
    else
      configure_scope "user"
      if ! binary_installed && [[ ! -f "${SERVICE_FILE}" && ! -f "${DESKTOP_FILE}" ]]; then
        configure_scope "global"
        if binary_installed || [[ -f "${SERVICE_FILE}" ]]; then
          echo "ERROR: Global installation detected. Uninstall with sudo:" >&2
          echo "  sudo $0 uninstall --global" >&2
          exit 1
        fi
      fi
      scope="user"
    fi
  fi

  validate_scope_privileges "${scope}" "uninstall"
  configure_scope "${scope}"

  if [[ "${INSTALL_SCOPE}" == "user" ]]; then
    if has_user_systemd && [[ -f "${SERVICE_FILE}" ]]; then
      systemctl --user stop "${SERVICE_NAME}" 2>/dev/null || true
      systemctl --user disable "${SERVICE_NAME}" 2>/dev/null || true
    fi
    rm -f "${SERVICE_FILE}"
    if has_user_systemd; then
      systemctl --user daemon-reload || true
    fi
  else
    if has_system_systemd && [[ -f "${SERVICE_FILE}" ]]; then
      systemctl stop "${SERVICE_NAME}" 2>/dev/null || true
      systemctl disable "${SERVICE_NAME}" 2>/dev/null || true
    fi
    rm -f "${SERVICE_FILE}"
    if has_system_systemd; then
      systemctl daemon-reload || true
    fi
  fi

  if binary_installed; then
    rm -f "${INSTALL_DIR}/${BINARY_NAME}"
    echo "${BINARY_NAME} removed from ${INSTALL_DIR}/."
  fi

  rm -f "${DESKTOP_FILE}" "${ICON_FILE}" "${AUTOSTART_FILE}"
  if command -v update-desktop-database >/dev/null 2>&1 && [[ -d "$(dirname "${DESKTOP_FILE}")" ]]; then
    update-desktop-database "$(dirname "${DESKTOP_FILE}")" >/dev/null 2>&1 || true
  fi

  echo "${BINARY_NAME} (${INSTALL_SCOPE}) uninstalled."
  if [[ -f "${DB_PATH}" ]]; then
    echo "Database preserved at: ${DB_PATH}"
  fi
}

cmd_help() {
  cat <<EOF
Usage: $0 [command]

Run without arguments in a terminal to open the interactive TUI.

Commands:
  tui                        Open the interactive terminal UI (default on TTY)
  build                      Build the rentbill static binary
  run                        Run in GUI mode (Chromium app window)
  server [--build]           Run in headless server mode (optionally rebuild first)
  share                      Run with LAN sharing (0.0.0.0)
  kiosk [--share]            Run in full-screen Chromium browser (--kiosk)
  db-path [<path>|--reset]   Show or update the database file path
  status [--user|--global]   Show installation and service status
  logs [--user|--global]     Follow service or file logs
  install [options]          Install rentbill (auto: --user if non-root, --global if root)
  uninstall [--user|--global] Remove installed binary, service, and desktop entry
  help                       Show this help

Install options:
  --user, -u                 Single-user install (~/.local/bin, ~/.config/systemd/user)
  --global, -g               Global system-wide install (/usr/local/bin, /etc/systemd/system, requires sudo)
  --share                    Enable LAN sharing (0.0.0.0) in the installed service
  --local                    Bind localhost (127.0.0.1) in the installed service
  --kiosk                    Configure desktop launcher & XDG autostart in full-screen browser
  --db-path <path>           Set database file path during install
  --no-service               Install binary and desktop entry without configuring systemd
  --build                    Rebuild the binary before installing

db-path options:
  --user, -u                 Target single-user installation
  --global, -g               Target global installation (requires sudo)
  --reset                    Reset back to the default database path
  --no-copy                  Switch path without copying the existing database file

Environment variables:
  RENTBILL_DB_PATH           SQLite database path
                             (user default: ~/.local/share/rentbill/rentbill.db)
                             (global default: /var/lib/rentbill/rentbill.db)
  RENTBILL_PORT              HTTP port (default: 8080)
  RENTBILL_HOST              Bind host (default: 127.0.0.1)
  RENTBILL_LOG_FILE          Log file path (default: /var/log/rentbill.log)
  RENTBILL_INSTALL_DIR       Override binary install directory

Examples:
  $0 build
  $0 run
  $0 kiosk                        # Launch full-screen Chromium browser
  $0 install --user               # Single-user install (no sudo)
  $0 install --user --kiosk       # Single-user install with full-screen autostart
  $0 install --user --db-path ~/Dropbox/rentbill.db
  sudo $0 install --global        # Global system-wide install
  $0 db-path                      # Show current DB path
  $0 db-path ~/Synced/rentbill.db # Move/switch single-user DB path
  sudo $0 db-path /mnt/data/rentbill.db --global
  $0 status
  $0 uninstall --user
  sudo $0 uninstall --global
EOF
}

# ── Interactive TUI ──
tui_init_colors() {
  if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
    C_RESET=$'\033[0m'
    C_BOLD=$'\033[1m'
    C_DIM=$'\033[2m'
    C_CYAN=$'\033[36m'
    C_GREEN=$'\033[32m'
    C_YELLOW=$'\033[33m'
    C_RED=$'\033[31m'
    C_REV=$'\033[7m'
  else
    C_RESET="" C_BOLD="" C_DIM="" C_CYAN="" C_GREEN="" C_YELLOW="" C_RED="" C_REV=""
  fi
}

tui_hide_cursor() { [[ -t 1 ]] && printf '\033[?25l' || true; }
tui_show_cursor() { [[ -t 1 ]] && printf '\033[?25h' || true; }
tui_clear() { [[ -t 1 ]] && printf '\033[2J\033[H' || true; }

tui_cleanup() {
  tui_show_cursor
}

tui_pause() {
  echo ""
  tui_show_cursor
  read -r -p "${C_DIM}Press Enter to return to menu...${C_RESET}" _ || true
}

tui_prompt() {
  local label="$1"
  local default_val="${2:-}"
  local reply=""
  tui_show_cursor
  if [[ -n "${default_val}" ]]; then
    read -e -r -p "${label} [${default_val}]: " reply || true
    echo "${reply:-${default_val}}"
  else
    read -e -r -p "${label}: " reply || true
    echo "${reply}"
  fi
}

tui_confirm() {
  local label="$1"
  local default_ans="${2:-y}"
  local hint="[Y/n]"
  [[ "${default_ans}" == "n" ]] && hint="[y/N]"
  local reply=""
  tui_show_cursor
  read -r -p "${label} ${hint}: " reply || true
  reply="${reply:-${default_ans}}"
  [[ "${reply}" =~ ^[Yy]$ ]]
}

tui_scope_summary() {
  local scope="$1"
  configure_scope "${scope}"
  local bin_txt="${C_DIM}not installed${C_RESET}"
  local svc_txt=""
  local kiosk_txt=""
  local db_txt
  db_txt="$(read_effective_db_path)"

  if binary_installed; then
    bin_txt="${C_GREEN}installed${C_RESET}"
  fi
  if [[ -f "${SERVICE_FILE}" ]]; then
    if service_active; then
      svc_txt=" ${C_DIM}|${C_RESET} svc: ${C_GREEN}active${C_RESET}"
    else
      svc_txt=" ${C_DIM}|${C_RESET} svc: ${C_YELLOW}stopped${C_RESET}"
    fi
  fi
  if [[ -f "${AUTOSTART_FILE}" ]]; then
    kiosk_txt=" ${C_DIM}|${C_RESET} kiosk: ${C_CYAN}on${C_RESET}"
  fi

  printf '%b%s%b  (%s)' "${bin_txt}" "${svc_txt}" "${kiosk_txt}" "${db_txt}"
}

tui_draw_header() {
  local repo_txt="${C_YELLOW}not built${C_RESET}"
  if [[ -x "${REPO_DIR}/${BINARY_NAME}" ]]; then
    repo_txt="${C_GREEN}built${C_RESET}"
  fi

  echo "${C_CYAN}${C_BOLD}╭──────────────────────────────────────────────────────────────╮${C_RESET}"
  echo "${C_CYAN}${C_BOLD}│                    RentBill Control Center                   │${C_RESET}"
  echo "${C_CYAN}${C_BOLD}╰──────────────────────────────────────────────────────────────╯${C_RESET}"
  printf "  Repo binary: %b   %bBind:%b %s:%s\n" "${repo_txt}" "${C_DIM}" "${C_RESET}" "${HOST}" "${PORT}"
  printf "  Single-user: %s\n" "$(tui_scope_summary user)"
  printf "  Global:      %s\n" "$(tui_scope_summary global)"
  echo "${C_DIM}────────────────────────────────────────────────────────────────${C_RESET}"
}

# Interactive selector supporting Up/Down/j/k, Enter, 1-9 hotkeys, and q/Esc.
# Sets global TUI_CHOICE (0-based index, or 255 on cancel).
tui_select() {
  local title="$1"
  shift
  local items=("$@")
  local count=${#items[@]}
  local idx=0
  local key="" rest=""

  tui_hide_cursor
  while true; do
    tui_clear
    tui_draw_header
    echo ""
    echo "  ${C_BOLD}${title}${C_RESET}"
    echo ""

    local i=0
    for item in "${items[@]}"; do
      local num=$((i + 1))
      if [[ "${i}" -eq "${idx}" ]]; then
        printf "  %b ❯ %d) %s %b\n" "${C_REV}${C_CYAN}" "${num}" "${item}" "${C_RESET}"
      else
        printf "    %b%d)%b %s\n" "${C_DIM}" "${num}" "${C_RESET}" "${item}"
      fi
      i=$((i + 1))
    done

    local max_key="${count}"
    (( max_key > 9 )) && max_key=9
    echo ""
    echo "  ${C_DIM}[↑/↓] Move  [Enter] Select  [1-${max_key}] Quick pick  [q] Back/Quit${C_RESET}"

    IFS= read -rsn1 key || true
    if [[ "${key}" == $'\x1b' ]]; then
      IFS= read -rsn2 -t 0.05 rest || true
      case "${rest}" in
        "[A") idx=$(( (idx - 1 + count) % count )) ;;
        "[B") idx=$(( (idx + 1) % count )) ;;
        "")
          TUI_CHOICE=255
          return 0
          ;;
      esac
    elif [[ "${key}" == "" ]]; then
      TUI_CHOICE="${idx}"
      return 0
    elif [[ "${key}" == "k" || "${key}" == "K" ]]; then
      idx=$(( (idx - 1 + count) % count ))
    elif [[ "${key}" == "j" || "${key}" == "J" ]]; then
      idx=$(( (idx + 1) % count ))
    elif [[ "${key}" == "q" || "${key}" == "Q" || "${key}" == "0" ]]; then
      TUI_CHOICE=255
      return 0
    elif [[ "${key}" =~ ^[1-9]$ ]] && [[ "${key}" -le "${count}" ]]; then
      TUI_CHOICE=$((key - 1))
      return 0
    fi
  done
}

tui_run_foreground() {
  tui_show_cursor
  tui_clear
  (
    trap 'exit 0' INT
    "$@"
  ) || true
  tui_pause
}

tui_wizard_install() {
  local scope="user"
  if is_root; then
    scope="global"
  else
    tui_select "Install RentBill — Step 1: Choose Scope" \
      "Single-user   (~/.local/bin, no sudo required)" \
      "Global        (/usr/local/bin, system-wide via sudo)" \
      "Cancel"
    case "${TUI_CHOICE}" in
      0) scope="user" ;;
      1) scope="global" ;;
      *) return 0 ;;
    esac
  fi

  local net_flag="--local"
  local net_label="Localhost (127.0.0.1)"
  if [[ "${scope}" == "global" ]]; then
    tui_select "Install RentBill — Step 2: Network Access" \
      "LAN Sharing   (0.0.0.0 — reachable on Wi-Fi/LAN) [Recommended]" \
      "Localhost     (127.0.0.1 — this machine only)" \
      "Cancel"
    case "${TUI_CHOICE}" in
      0) net_flag="--share"; net_label="LAN Sharing (0.0.0.0)" ;;
      1) net_flag="--local"; net_label="Localhost (127.0.0.1)" ;;
      *) return 0 ;;
    esac
  else
    tui_select "Install RentBill — Step 2: Network Access" \
      "Localhost     (127.0.0.1 — this machine only) [Recommended]" \
      "LAN Sharing   (0.0.0.0 — reachable on Wi-Fi/LAN)" \
      "Cancel"
    case "${TUI_CHOICE}" in
      0) net_flag="--local"; net_label="Localhost (127.0.0.1)" ;;
      1) net_flag="--share"; net_label="LAN Sharing (0.0.0.0)" ;;
      *) return 0 ;;
    esac
  fi

  tui_clear
  tui_draw_header
  echo ""
  echo "  ${C_BOLD}Install RentBill — Step 3: Options${C_RESET}"
  echo ""

  local kiosk_flag=""
  local kiosk_label="No"
  if tui_confirm "  Enable full-screen kiosk browser autostart on login?" "n"; then
    kiosk_flag="--kiosk"
    kiosk_label="Yes"
  fi

  local svc_flag=""
  local svc_label="Yes (systemd service)"
  if ! tui_confirm "  Install & enable systemd background service?" "y"; then
    svc_flag="--no-service"
    svc_label="No (binary + desktop entry only)"
  fi

  local port_input
  port_input="$(tui_prompt "  HTTP port" "${PORT}")"

  configure_scope "${scope}"
  local default_db
  default_db="$(read_effective_db_path)"
  local db_input
  db_input="$(tui_prompt "  Database file path" "${default_db}")"

  echo ""
  echo "  ${C_BOLD}Summary:${C_RESET}"
  echo "    Scope:    ${scope}"
  echo "    Network:  ${net_label}"
  echo "    Kiosk:    ${kiosk_label}"
  echo "    Service:  ${svc_label}"
  echo "    Port:     ${port_input}"
  echo "    DB path:  ${db_input}"
  echo ""

  if ! tui_confirm "  Proceed with installation?" "y"; then
    return 0
  fi

  local args=(install "--${scope}" "${net_flag}")
  [[ -n "${kiosk_flag}" ]] && args+=("${kiosk_flag}")
  [[ -n "${svc_flag}" ]] && args+=("${svc_flag}")
  if [[ -n "${db_input}" && "${db_input}" != "${default_db}" ]]; then
    args+=(--db-path "${db_input}")
  fi

  tui_clear
  local prev_port="${PORT}"
  PORT="${port_input}"
  if [[ "${scope}" == "global" ]] && ! is_root; then
    sudo env "RENTBILL_PORT=${port_input}" "$0" "${args[@]}" || true
  else
    RENTBILL_PORT="${port_input}" cmd_install "${args[@]:1}" || true
  fi
  PORT="${prev_port}"
  tui_pause
}

tui_wizard_db_path() {
  local scope="user"
  if is_root; then
    scope="global"
  else
    configure_scope "global"
    local has_global=0
    if binary_installed || [[ -f "${SERVICE_FILE}" ]]; then
      has_global=1
    fi
    if [[ "${has_global}" -eq 1 ]]; then
      tui_select "Database Path — Select Installation Scope" \
        "Single-user installation" \
        "Global installation (uses sudo)" \
        "Cancel"
      case "${TUI_CHOICE}" in
        0) scope="user" ;;
        1) scope="global" ;;
        *) return 0 ;;
      esac
    fi
  fi

  configure_scope "${scope}"
  local current_db
  current_db="$(read_effective_db_path)"

  tui_select "Database Path (${scope}) — Current: ${current_db}" \
    "Set a new database file path (copies existing data)" \
    "Set a new database file path (fresh / do not copy)" \
    "Reset back to default database path" \
    "Back"

  local args=()
  case "${TUI_CHOICE}" in
    0|1)
      tui_clear
      tui_draw_header
      echo ""
      echo "  Current (${scope}) DB path: ${C_CYAN}${current_db}${C_RESET}"
      echo ""
      local new_db
      new_db="$(tui_prompt "  New DB file or directory path")"
      if [[ -z "${new_db}" ]]; then
        return 0
      fi
      args=("${new_db}" "--${scope}")
      [[ "${TUI_CHOICE}" -eq 1 ]] && args+=(--no-copy)
      ;;
    2)
      args=(--reset "--${scope}")
      ;;
    *)
      return 0
      ;;
  esac

  tui_clear
  if [[ "${scope}" == "global" ]] && ! is_root; then
    sudo "$0" db-path "${args[@]}" || true
  else
    cmd_db_path "${args[@]}" || true
  fi
  tui_pause
}

tui_wizard_uninstall() {
  local scope="user"
  if is_root; then
    scope="global"
  else
    tui_select "Uninstall RentBill — Select Scope" \
      "Single-user installation" \
      "Global installation (uses sudo)" \
      "Cancel"
    case "${TUI_CHOICE}" in
      0) scope="user" ;;
      1) scope="global" ;;
      *) return 0 ;;
    esac
  fi

  tui_clear
  tui_draw_header
  echo ""
  echo "  ${C_YELLOW}This will remove the ${scope} binary, systemd service, and desktop entries.${C_RESET}"
  echo "  ${C_DIM}Your SQLite database file will be preserved.${C_RESET}"
  echo ""

  if ! tui_confirm "  Confirm uninstall (${scope})?" "n"; then
    return 0
  fi

  tui_clear
  if [[ "${scope}" == "global" ]] && ! is_root; then
    sudo "$0" uninstall --global || true
  else
    cmd_uninstall "--${scope}" || true
  fi
  tui_pause
}

tui_wizard_logs() {
  tui_select "View Logs — Choose Source" \
    "Auto-detect active service or log file" \
    "Single-user systemd logs (journalctl --user)" \
    "Global systemd / log file" \
    "Back"
  case "${TUI_CHOICE}" in
    0) tui_run_foreground cmd_logs ;;
    1) tui_run_foreground cmd_logs --user ;;
    2) tui_run_foreground cmd_logs --global ;;
    *) return 0 ;;
  esac
}

cmd_tui() {
  if [[ ! -t 0 || ! -t 1 ]]; then
    cmd_help
    return 0
  fi

  tui_init_colors
  trap tui_cleanup EXIT

  while true; do
    tui_select "Main Menu" \
      "Build & Start Headless Server" \
      "Launch App (GUI window)" \
      "Launch Full-Screen Browser (Chromium --kiosk)" \
      "Start Headless Server (local)" \
      "Start LAN Sharing Server (0.0.0.0)" \
      "Install / Update RentBill" \
      "Configure Database Path" \
      "View Status" \
      "Follow Logs" \
      "Build / Rebuild Binary" \
      "Uninstall RentBill" \
      "Exit"

    case "${TUI_CHOICE}" in
      0) tui_run_foreground cmd_server --build ;;
      1) tui_run_foreground cmd_run ;;
      2)
        tui_clear
        tui_draw_header
        echo ""
        if tui_confirm "  Enable LAN sharing (-share) in full-screen browser?" "n"; then
          tui_run_foreground cmd_kiosk --share
        else
          tui_run_foreground cmd_kiosk
        fi
        ;;
      3) tui_run_foreground cmd_server ;;
      4) tui_run_foreground cmd_share ;;
      5) tui_wizard_install ;;
      6) tui_wizard_db_path ;;
      7)
        tui_clear
        tui_draw_header
        echo ""
        cmd_status || true
        tui_pause
        ;;
      8) tui_wizard_logs ;;
      9)
        tui_clear
        cmd_build || true
        tui_pause
        ;;
      10) tui_wizard_uninstall ;;
      11|255)
        tui_clear
        exit 0
        ;;
    esac
  done
}

# ── Main ──
if [[ $# -eq 0 ]]; then
  if [[ -t 0 && -t 1 ]]; then
    cmd_tui
  else
    cmd_help
  fi
  exit 0
fi

CMD="$1"
shift || true

case "${CMD}" in
  tui|menu)  cmd_tui ;;
  build)     cmd_build ;;
  run)       cmd_run ;;
  server)    cmd_server "$@" ;;
  share)     cmd_share ;;
  kiosk)     cmd_kiosk "$@" ;;
  db-path)   cmd_db_path "$@" ;;
  status)    cmd_status "${1:-}" ;;
  logs)      cmd_logs "${1:-}" ;;
  install)   cmd_install "$@" ;;
  uninstall) cmd_uninstall "$@" ;;
  help|-h|--help|*) cmd_help ;;
esac
