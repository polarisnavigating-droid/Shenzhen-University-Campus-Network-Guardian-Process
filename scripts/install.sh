#!/usr/bin/env bash
# portal 一键安装脚本(适用于 Linux 用户级服务)
#
# 用法:
#   curl -fsSL <repo>/install.sh | bash
#
# 做的事:
#   1. 下载对应架构的二进制到 ~/.local/bin/portal
#   2. 安装 systemd 用户服务并启用
#   3. 提示配置账号文件
#
# 环境变量:
#   VERSION   要安装的版本(默认:最新)
#   PREFIX    安装前缀(默认 ~/.local/bin)
#   NO_SERVICE=1  只装二进制,不装服务

set -euo pipefail

REPO="${REPO:-polarisnavigating-droid/Shenzhen-University-Campus-Network-Guardian-Process}"
VERSION="${VERSION:-latest}"
PREFIX="${PREFIX:-$HOME/.local/bin}"
BIN_NAME="portal"

info() { printf '\033[0;36m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[0;33m警告:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[0;31m错误:\033[0m %s\n' "$*" >&2; exit 1; }

case "$(uname -m)" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  armv7l|arm)   ARCH="arm" ;;
  *) die "不支持的架构: $(uname -m)(目前支持 amd64 / arm64 / arm)" ;;
esac

case "$(uname -s)" in
  Linux) OS="linux" ;;
  *) die "本脚本仅支持 Linux;Windows 请下载 .exe 后手动运行 portal install" ;;
esac

OS_NAME=$(uname -s | tr '[:upper:]' '[:lower:]')
FILE="${BIN_NAME}-${OS}-${ARCH}"

if [ "$VERSION" = "latest" ]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/v${VERSION}"
fi

info "检测到平台: ${OS}-${ARCH}"
info "下载: ${BASE_URL}/${FILE}"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

if ! curl -fsSL -o "$TMP/$FILE" "${BASE_URL}/${FILE}"; then
  die "下载失败。请手动访问 https://github.com/${REPO}/releases 下载 ${FILE}"
fi

# 校验和(如果发布了)
if curl -fsSL -o "$TMP/SHA256SUMS" "${BASE_URL}/SHA256SUMS" 2>/dev/null; then
  if (cd "$TMP" && grep -q " ${FILE}\$" SHA256SUMS); then
    info "校验 SHA256 ..."
    (cd "$TMP" && grep " ${FILE}\$" SHA256SUMS | sha256sum -c -) \
      || die "校验和不匹配,文件可能已损坏"
  fi
fi

chmod +x "$TMP/$FILE"
mkdir -p "$PREFIX"
install -m 0755 "$TMP/$FILE" "$PREFIX/$BIN_NAME"
info "已安装: $PREFIX/$BIN_NAME"

case ":$PATH:" in
  *":$PREFIX:"*) ;;
  *) warn "$PREFIX 不在 PATH 中,请自行加入 shell 配置" ;;
esac

if [ "${NO_SERVICE:-0}" = "1" ]; then
  info "跳过服务安装(NO_SERVICE=1)"
else
  if ! command -v systemctl >/dev/null 2>&1; then
    warn "未检测到 systemd,跳过服务安装"
  else
    UNIT_DIR="$HOME/.config/systemd/user"
    UNIT="$UNIT_DIR/${BIN_NAME}.service"
    mkdir -p "$UNIT_DIR"
    cat > "$UNIT" <<EOF
[Unit]
Description=Shenzhen University Campus Network Auth Daemon (portal)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=$PREFIX/$BIN_NAME run
Restart=always
RestartSec=10
KillSignal=SIGTERM
TimeoutStopSec=15

[Install]
WantedBy=default.target
EOF
    info "安装 systemd 用户服务: $UNIT"
    systemctl --user daemon-reload
    systemctl --user enable --now "${BIN_NAME}.service"
    info "服务已启动。查看状态: systemctl --user status ${BIN_NAME}"
  fi
fi

ACCT_DIR="$HOME/.config/srun"
echo
info "最后一步 —— 配置账号"
cat <<EOF

  mkdir -p $ACCT_DIR
  cat > $ACCT_DIR/portal-account.txt <<'ACCT'
  {"username": "你的学号", "password": "你的密码"}
  ACCT
  chmod 600 $ACCT_DIR/portal-account.txt

  # 验证账号文件
  $PREFIX/$BIN_NAME check

  # 手动认证一次
  $PREFIX/$BIN_NAME login 'https://net.szu.edu.cn/srun_portal_pc?ac_id=2'

账号文件位置也可以放在 $PREFIX/portal-account.txt(与二进制同目录)。

EOF
