#!/usr/bin/env bash
# portal 发行打包脚本
#
# 产出:
#   dist/portal-<version>-<os>-<arch>.tar.gz   Linux/macOS
#   dist/portal-<version>-<os>-<arch>.zip      Windows
#   dist/SHA256SUMS
#
# 每个包只含:可执行文件 + README + LICENSE + 示例账号文件
# **不包含任何本地配置**(账号文件、认证地址记忆、日志、锁文件一律排除)
#
# 用法:
#   scripts/package.sh [版本号]
#   VERSION=1.1.0 scripts/package.sh

set -euo pipefail

cd "$(dirname "$0")/.."
ROOT=$(pwd)
VERSION="${1:-${VERSION:-$(grep -oE '^VERSION[[:space:]]*\?=[[:space:]]*[0-9.]+' Makefile | grep -oE '[0-9.]+$')}}"
DIST="${DIST:-$ROOT/dist}"
BUILD="$ROOT/build"

[ -x "$BUILD/portal" ] || { echo "错误:build/portal 不存在,请先 make build" >&2; exit 1; }

echo "==> 版本 $VERSION"

# tar/zip 本身会覆盖同名产物,无需预先删除
mkdir -p "$DIST"

# 各平台产物与包格式
# 格式: os/arch:二进制名:包名后缀
TARGETS="
linux/amd64:portal-linux-amd64:tar.gz
linux/arm64:portal-linux-arm64:tar.gz
linux/arm:portal-linux-arm:tar.gz
windows/amd64:portal-windows-amd64.exe:zip
windows/386:portal-windows-386.exe:zip
"

for entry in $TARGETS; do
  os="${entry%%/*}"          # linux/amd64 → linux
  rest="${entry#*:}"
  bin="${rest%%:*}"
  fmt="${rest##*:}"
  arch="${bin##*-}"          # 二进制名末段即架构:portal-linux-amd64 → amd64
  plat="$os-$arch"

  src="$BUILD/$bin"
  [ -f "$src" ] || { echo "  跳过 $bin(不存在)"; continue; }

  # 每个包一个独立暂存目录,只放该包应有的文件
  stage="$DIST/.stage-$plat"
  rm -rf "$stage"
  mkdir -p "$stage"

  cp "$src" "$stage/"
  cp "$ROOT/README.md" "$stage/"
  cp "$ROOT/LICENSE" "$stage/"

  # 示例账号文件(占位符,不含任何真实信息)
  cat > "$stage/portal-account.txt.example" << 'EOF'
{"username": "你的学号", "password": "你的密码"}
EOF

  pkg="$DIST/portal-$VERSION-$plat.$fmt"
  case "$fmt" in
    tar.gz) tar -czf "$pkg" -C "$stage" . ;;
    zip)    (cd "$stage" && zip -qr "$pkg" .) ;;
  esac
  rm -rf "$stage"

  size=$(du -h "$pkg" | cut -f1)
  echo "  ✓ $(basename "$pkg")  ($size)"
done

# 校验和
(cd "$DIST" && sha256sum portal-*.tar.gz portal-*.zip > SHA256SUMS 2>/dev/null || \
              shasum -a 256 portal-*.tar.gz portal-*.zip > SHA256SUMS)
echo "  ✓ SHA256SUMS"

# 安全检查:确认没有本地配置混入
echo
echo "==> 敏感文件检查"
leak=0
for f in "$DIST"/portal-*.tar.gz "$DIST"/portal-*.zip; do
  [ -f "$f" ] || continue
  names=$(tar tzf "$f" 2>/dev/null || unzip -Z1 "$f" 2>/dev/null || true)
  bad=$(echo "$names" | grep -E 'portal-account\.txt$|\.srun_portal\.json$|\.log$|\.lock$' || true)
  if [ -n "$bad" ]; then
    echo "  ⚠️  $(basename "$f") 含: $bad"
    leak=1
  fi
done
[ "$leak" -eq 0 ] && echo "  ✓ 所有包均不含本地配置"

echo
echo "==> 产物在 $DIST/"
ls -la "$DIST" | grep -v '^total\|^d' | awk '{printf "  %-46s %8s\n", $9, $5}'
