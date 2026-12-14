#!/usr/bin/env bash
# QuickCE 二进制安装脚本（Linux + systemd）
# 用法: sudo ./deploy/install.sh [server|agent|all]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PREFIX="${PREFIX:-/usr/local}"
ETC_DIR="${ETC_DIR:-/etc/quickce}"
UNIT_DIR="${UNIT_DIR:-/etc/systemd/system}"
TARGET="${1:-server}"

usage() {
  echo "用法: sudo $0 [server|agent|all]"
}

if [[ "${EUID}" -ne 0 ]]; then
  echo "请使用 root 运行（sudo）" >&2
  exit 1
fi

case "$TARGET" in
  server|agent|all) ;;
  *) usage; exit 1 ;;
esac

for b in quickce-server quickce-agent; do
  if [[ ! -x "$ROOT/bin/$b" && ! -x "$ROOT/$b" ]]; then
    echo "未找到 $b：请在项目根目录执行 make build，或在发布包解压目录中运行" >&2
    exit 1
  fi
done

# 兼容两种布局：源码仓库（bin/）与发布包（根目录）
find_bin() {
  local name="$1"
  if [[ -x "$ROOT/bin/$name" ]]; then
    echo "$ROOT/bin/$name"
  else
    echo "$ROOT/$name"
  fi
}
SERVER_BIN="$(find_bin quickce-server)"
AGENT_BIN="$(find_bin quickce-agent)"

# 创建专用运行用户与用户组（非 root）
if ! getent group quickce >/dev/null 2>&1 && ! grep -q '^quickce:' /etc/group 2>/dev/null; then
  groupadd --system quickce 2>/dev/null || addgroup -S quickce 2>/dev/null || true
fi
if ! id -u quickce >/dev/null 2>&1; then
  if command -v useradd >/dev/null 2>&1; then
    useradd --system --gid quickce --home-dir /var/lib/quickce --shell /sbin/nologin quickce
  else
    adduser -S -G quickce -H -h /var/lib/quickce -s /sbin/nologin quickce
  fi
fi

install -d -m 0755 "$PREFIX/bin" "$ETC_DIR" /var/lib/quickce
chown quickce:quickce /var/lib/quickce 2>/dev/null || true

install -m 0755 "$SERVER_BIN" "$PREFIX/bin/quickce-server"
install -m 0755 "$AGENT_BIN" "$PREFIX/bin/quickce-agent"

copy_cfg() {
  local src="$1" dst="$2"
  if [[ ! -f "$dst" ]]; then
    install -m 0644 "$src" "$dst"
    echo "已写入配置 $dst（请按需修改）"
  else
    echo "保留已有配置 $dst"
  fi
}

install_systemd() {
  if ! command -v systemctl >/dev/null 2>&1 || [[ ! -d "$UNIT_DIR" ]]; then
    echo "未检测到 systemd，二进制已安装到 $PREFIX/bin，可手动运行："
    echo "  quickce-server -config $ETC_DIR/server.json"
    echo "  quickce-agent  -config $ETC_DIR/agent.json"
    return 1
  fi
  install -m 0644 "$ROOT/deploy/systemd/quickce-server.service" "$UNIT_DIR/"
  install -m 0644 "$ROOT/deploy/systemd/quickce-agent.service" "$UNIT_DIR/"
  systemctl daemon-reload
  return 0
}

case "$TARGET" in
  server)
    copy_cfg "$ROOT/configs/server.json" "$ETC_DIR/server.json"
    if install_systemd; then
      systemctl enable --now quickce-server
      echo "QuickCE Server 已启动：systemctl status quickce-server"
    fi
    ;;
  agent)
    copy_cfg "$ROOT/configs/agent.json" "$ETC_DIR/agent.json"
    if install_systemd; then
      systemctl enable --now quickce-agent
      echo "QuickCE Agent 已启动：systemctl status quickce-agent"
    fi
    ;;
  all)
    copy_cfg "$ROOT/configs/server.json" "$ETC_DIR/server.json"
    copy_cfg "$ROOT/configs/agent.json" "$ETC_DIR/agent.json"
    if install_systemd; then
      systemctl enable --now quickce-server
      systemctl enable --now quickce-agent
      echo "QuickCE Server / Agent 已启动"
    fi
    ;;
esac
