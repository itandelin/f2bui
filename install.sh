#!/usr/bin/env sh
set -eu

REPO="${F2BUI_REPO:-itandelin/f2bui}"
VERSION="${F2BUI_VERSION:-latest}"
INSTALL_DIR="${F2BUI_INSTALL_DIR:-/usr/local/bin}"
STATE_DIR="${F2BUI_STATE_DIR:-/var/lib/f2bui}"
LISTEN="${F2BUI_LISTEN:-127.0.0.1:7845}"
SERVICE_NAME="${F2BUI_SERVICE_NAME:-f2bui}"
BINARY_URL="${F2BUI_BINARY_URL:-}"
DRY_RUN=0
NO_SERVICE=0

usage() {
  cat <<USAGE
Install f2bui from GitHub release binaries.

Usage:
  curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sudo sh

Options:
  --version VERSION       Release tag to install. Default: latest
  --repo OWNER/REPO       GitHub repository. Default: ${REPO}
  --install-dir DIR       Binary directory. Default: ${INSTALL_DIR}
  --state-dir DIR         f2bui state directory. Default: ${STATE_DIR}
  --listen ADDR           Listen address. Default: ${LISTEN}
  --service-name NAME     Service name. Default: ${SERVICE_NAME}
  --binary-url URL        Override binary download URL, useful for tests/mirrors.
  --no-service            Install binary only and print the run command.
  --dry-run               Print planned actions without changing the host.
  --help                  Show this help.
USAGE
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --version) VERSION="$2"; shift 2 ;;
    --repo) REPO="$2"; shift 2 ;;
    --install-dir) INSTALL_DIR="$2"; shift 2 ;;
    --state-dir) STATE_DIR="$2"; shift 2 ;;
    --listen) LISTEN="$2"; shift 2 ;;
    --service-name) SERVICE_NAME="$2"; shift 2 ;;
    --binary-url) BINARY_URL="$2"; shift 2 ;;
    --no-service) NO_SERVICE=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    --help|-h) usage; exit 0 ;;
    *) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done

need() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "required command not found: $1" >&2
    exit 1
  }
}

detect_arch() {
  if [ -n "${F2BUI_ARCH:-}" ]; then
    case "$F2BUI_ARCH" in
      amd64|arm64) echo "$F2BUI_ARCH"; return ;;
      *) echo "unsupported F2BUI_ARCH: $F2BUI_ARCH" >&2; exit 1 ;;
    esac
  fi
  os=$(uname -s | tr '[:upper:]' '[:lower:]')
  arch=$(uname -m)
  if [ "$os" != "linux" ] && [ "$DRY_RUN" -ne 1 ]; then
    echo "f2bui release installer currently supports Linux only, got: $os" >&2
    exit 1
  fi
  case "$arch" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *) echo "unsupported CPU architecture: $arch" >&2; exit 1 ;;
  esac
}

download_url() {
  arch="$1"
  if [ -n "$BINARY_URL" ]; then
    echo "$BINARY_URL"
    return
  fi
  if [ "$VERSION" = "latest" ]; then
    echo "https://github.com/${REPO}/releases/latest/download/f2bui-linux-${arch}"
  else
    echo "https://github.com/${REPO}/releases/download/${VERSION}/f2bui-linux-${arch}"
  fi
}

checksums_url() {
  if [ "$VERSION" = "latest" ]; then
    echo "https://github.com/${REPO}/releases/latest/download/checksums.txt"
  else
    echo "https://github.com/${REPO}/releases/download/${VERSION}/checksums.txt"
  fi
}

fetch() {
  url="$1"
  output="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fL "$url" -o "$output"
  elif command -v wget >/dev/null 2>&1; then
    wget -O "$output" "$url"
  else
    echo "curl or wget is required to download f2bui" >&2
    exit 1
  fi
}

verify_checksum() {
  arch="$1"
  binary="$2"
  checksums="$3"
  asset="f2bui-linux-${arch}"
  if ! grep -q "[[:space:]]${asset}$" "$checksums"; then
    echo "checksum for ${asset} not found; skipping checksum verification" >&2
    return
  fi
  expected=$(grep "[[:space:]]${asset}$" "$checksums" | awk '{print $1}' | head -n 1)
  actual=""
  if command -v sha256sum >/dev/null 2>&1; then
    actual=$(sha256sum "$binary" | awk '{print $1}')
  elif command -v shasum >/dev/null 2>&1; then
    actual=$(shasum -a 256 "$binary" | awk '{print $1}')
  else
    echo "sha256sum or shasum not found; skipping checksum verification" >&2
    return
  fi
  if [ "$expected" != "$actual" ]; then
    echo "checksum verification failed for ${asset}" >&2
    exit 1
  fi
}

service_manager() {
  if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    echo systemd
  elif command -v rc-service >/dev/null 2>&1 && command -v rc-update >/dev/null 2>&1; then
    echo openrc
  else
    echo none
  fi
}

install_systemd() {
  unit="/etc/systemd/system/${SERVICE_NAME}.service"
  cat >"$unit" <<UNIT
[Unit]
Description=f2bui Local fail2ban Management UI
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
Environment=F2BUI_STATE_DIR=${STATE_DIR}
ExecStart=${INSTALL_DIR}/f2bui serve -listen ${LISTEN}
Restart=on-failure
RestartSec=2s

[Install]
WantedBy=multi-user.target
UNIT
  systemctl daemon-reload
  systemctl enable --now "$SERVICE_NAME"
}

install_openrc() {
  init="/etc/init.d/${SERVICE_NAME}"
  cat >"$init" <<INIT
#!/sbin/openrc-run
name="f2bui"
description="f2bui Local fail2ban Management UI"
command="${INSTALL_DIR}/f2bui"
command_args="serve -listen ${LISTEN}"
command_background="yes"
pidfile="/run/${SERVICE_NAME}.pid"
directory="${STATE_DIR}"
export F2BUI_STATE_DIR="${STATE_DIR}"

depend() {
  need net
}
INIT
  chmod 0755 "$init"
  rc-update add "$SERVICE_NAME" default
  rc-service "$SERVICE_NAME" restart
}

arch=$(detect_arch)
url=$(download_url "$arch")
manager=$(service_manager)

if [ "$DRY_RUN" -eq 1 ]; then
  cat <<PLAN
f2bui install plan
repo: ${REPO}
version: ${VERSION}
asset: ${url}
install_dir: ${INSTALL_DIR}
state_dir: ${STATE_DIR}
listen: ${LISTEN}
service_name: ${SERVICE_NAME}
service_manager: ${manager}
PLAN
  exit 0
fi

if [ "$(id -u)" -ne 0 ]; then
  echo "root is required to install f2bui as a host service." >&2
  echo "Run: curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sudo sh" >&2
  exit 1
fi

tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT INT TERM
binary="$tmpdir/f2bui"
checksums="$tmpdir/checksums.txt"

echo "Downloading f2bui ${VERSION} for linux/${arch}..."
fetch "$url" "$binary"
if [ -z "$BINARY_URL" ]; then
  if fetch "$(checksums_url)" "$checksums" >/dev/null 2>&1; then
    verify_checksum "$arch" "$binary" "$checksums"
  else
    echo "checksums.txt not available; continuing without checksum verification" >&2
  fi
fi

chmod 0755 "$binary"
mkdir -p "$INSTALL_DIR" "$STATE_DIR"
install -m 0755 "$binary" "$INSTALL_DIR/f2bui"

if [ "$NO_SERVICE" -eq 1 ] || [ "$manager" = "none" ]; then
  echo "f2bui installed to ${INSTALL_DIR}/f2bui"
  echo "Run it with: F2BUI_STATE_DIR=${STATE_DIR} ${INSTALL_DIR}/f2bui serve -listen ${LISTEN}"
else
  if [ "$manager" = "systemd" ]; then
    install_systemd
  else
    install_openrc
  fi
  echo "f2bui service installed and started with ${manager}."
fi

echo ""
echo "Create the first Local Administrator with this one-time Initialization Token:"
F2BUI_STATE_DIR="$STATE_DIR" "$INSTALL_DIR/f2bui" init-token
echo ""
echo "Open http://${LISTEN}/ from this server or through your reverse proxy."
