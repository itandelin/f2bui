#!/usr/bin/env sh
set -eu

REPO="${F2BUI_REPO:-itandelin/f2bui}"
VERSION="${F2BUI_VERSION:-latest}"
INSTALL_DIR="${F2BUI_INSTALL_DIR:-/usr/local/bin}"
STATE_DIR="${F2BUI_STATE_DIR:-/var/lib/f2bui}"
LISTEN="${F2BUI_LISTEN:-0.0.0.0:7845}"
SERVICE_NAME="${F2BUI_SERVICE_NAME:-f2bui}"
BINARY_URL="${F2BUI_BINARY_URL:-}"
DRY_RUN=0
NO_SERVICE=0

usage() {
  cat <<USAGE
从 GitHub Release 二进制文件安装 f2bui。

用法：
  curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sudo sh

选项：
  --version VERSION       要安装的 Release 标签。默认：latest
  --repo OWNER/REPO       GitHub 仓库。默认：${REPO}
  --install-dir DIR       二进制安装目录。默认：${INSTALL_DIR}
  --state-dir DIR         f2bui 运行状态目录。默认：${STATE_DIR}
  --listen ADDR           服务监听地址。默认：${LISTEN}
  --service-name NAME     系统服务名称。默认：${SERVICE_NAME}
  --binary-url URL        覆盖二进制下载地址，常用于测试或镜像源。
  --no-service            只安装二进制文件，并打印手动运行命令。
  --dry-run               只打印安装计划，不修改当前服务器。
  --help                  显示本帮助。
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
    *) echo "未知选项：$1" >&2; usage >&2; exit 2 ;;
  esac
done

need() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "缺少必要命令：$1" >&2
    exit 1
  }
}

detect_arch() {
  if [ -n "${F2BUI_ARCH:-}" ]; then
    case "$F2BUI_ARCH" in
      amd64|arm64) echo "$F2BUI_ARCH"; return ;;
      *) echo "不支持的 F2BUI_ARCH：$F2BUI_ARCH" >&2; exit 1 ;;
    esac
  fi
  os=$(uname -s | tr '[:upper:]' '[:lower:]')
  arch=$(uname -m)
  if [ "$os" != "linux" ] && [ "$DRY_RUN" -ne 1 ]; then
    echo "f2bui Release 安装脚本目前只支持 Linux，当前系统：$os" >&2
    exit 1
  fi
  case "$arch" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *) echo "不支持的 CPU 架构：$arch" >&2; exit 1 ;;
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
    echo "下载 f2bui 需要 curl 或 wget" >&2
    exit 1
  fi
}

verify_checksum() {
  arch="$1"
  binary="$2"
  checksums="$3"
  asset="f2bui-linux-${arch}"
  if ! grep -q "[[:space:]]${asset}$" "$checksums"; then
    echo "没有找到 ${asset} 的校验和，跳过校验" >&2
    return
  fi
  expected=$(grep "[[:space:]]${asset}$" "$checksums" | awk '{print $1}' | head -n 1)
  actual=""
  if command -v sha256sum >/dev/null 2>&1; then
    actual=$(sha256sum "$binary" | awk '{print $1}')
  elif command -v shasum >/dev/null 2>&1; then
    actual=$(shasum -a 256 "$binary" | awk '{print $1}')
  else
    echo "没有找到 sha256sum 或 shasum，跳过校验" >&2
    return
  fi
  if [ "$expected" != "$actual" ]; then
    echo "${asset} 校验失败" >&2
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

access_url_hint() {
  host="${LISTEN%:*}"
  port="${LISTEN##*:}"
  case "$host" in
    0.0.0.0|\[::\])
      echo "http://[当前服务器地址]:${port}/"
      ;;
    *)
      echo "http://${LISTEN}/"
      ;;
  esac
}

install_systemd() {
  unit="/etc/systemd/system/${SERVICE_NAME}.service"
  cat >"$unit" <<UNIT
[Unit]
Description=f2bui 本机 fail2ban 管理界面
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
description="f2bui 本机 fail2ban 管理界面"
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

host_os=$(uname -s | tr '[:upper:]' '[:lower:]')
host_machine=$(uname -m)
arch=$(detect_arch)
url=$(download_url "$arch")
manager=$(service_manager)
access_url=$(access_url_hint)

if [ "$DRY_RUN" -eq 1 ]; then
  cat <<PLAN
f2bui 安装计划
仓库：${REPO}
版本：${VERSION}
当前系统：${host_os}
当前处理器：${host_machine}
Release 架构：linux/${arch}
下载地址：${url}
安装目录：${INSTALL_DIR}
状态目录：${STATE_DIR}
监听地址：${LISTEN}
访问地址：${access_url}
服务名称：${SERVICE_NAME}
服务管理器：${manager}
PLAN
  exit 0
fi

if [ "$(id -u)" -ne 0 ]; then
  echo "安装 f2bui 为本机服务需要 root 权限。" >&2
  echo "请运行：curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sudo sh" >&2
  exit 1
fi

tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT INT TERM
binary="$tmpdir/f2bui"
checksums="$tmpdir/checksums.txt"

echo "正在下载 f2bui ${VERSION}，目标平台 linux/${arch}..."
fetch "$url" "$binary"
if [ -z "$BINARY_URL" ]; then
  if fetch "$(checksums_url)" "$checksums" >/dev/null 2>&1; then
    verify_checksum "$arch" "$binary" "$checksums"
  else
    echo "未找到 checksums.txt，将在没有校验和验证的情况下继续" >&2
  fi
fi

chmod 0755 "$binary"
mkdir -p "$INSTALL_DIR" "$STATE_DIR"
install -m 0755 "$binary" "$INSTALL_DIR/f2bui"

if [ "$NO_SERVICE" -eq 1 ] || [ "$manager" = "none" ]; then
  echo "f2bui 已安装到 ${INSTALL_DIR}/f2bui"
  echo "可用以下命令手动启动：F2BUI_STATE_DIR=${STATE_DIR} ${INSTALL_DIR}/f2bui serve -listen ${LISTEN}"
else
  if [ "$manager" = "systemd" ]; then
    install_systemd
  else
    install_openrc
  fi
  echo "f2bui 服务已通过 ${manager} 安装并启动。"
fi

echo ""
echo "请使用下面的一次性初始化令牌创建第一个本地管理员："
F2BUI_STATE_DIR="$STATE_DIR" "$INSTALL_DIR/f2bui" init-token
echo ""
echo "请打开 ${access_url}，或通过你自己的反向代理访问。"
