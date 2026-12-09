#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")" && pwd)"
DATA_DIR="${KIKOBOT_DATA_DIR:-$HOME/.kikobot}"
ADDR="${KIKOBOT_ADDR:-127.0.0.1:19090}"
NODE_TARGET_VER="v24.13.0"
MANAGED_NODE_DIR="$DATA_DIR/runtime/node"
REBUILD=0
SETUP_ONLY=0

for arg in "$@"; do
  case "$arg" in
    --rebuild) REBUILD=1 ;;
    --setup-only) SETUP_ONLY=1 ;;
    -h|--help)
      echo "用法: ./start.sh [--rebuild] [--setup-only]"
      echo "环境变量: KIKOBOT_ADDR (默认 127.0.0.1:19090), KIKOBOT_DATA_DIR (默认 ~/.kikobot)"
      exit 0
      ;;
  esac
done

node_version_ok() {
  local bin="$1"
  [ -x "$bin" ] || return 1
  local raw
  raw="$("$bin" -v 2>/dev/null || true)"
  raw="${raw#v}"
  local major="${raw%%.*}"
  local rest="${raw#*.}"
  local minor="${rest%%.*}"
  [ -n "$major" ] && [ -n "$minor" ] || return 1
  if [ "$major" -gt 22 ]; then
    return 0
  fi
  if [ "$major" -eq 22 ] && [ "$minor" -ge 19 ]; then
    return 0
  fi
  return 1
}

ensure_node() {
  if [ -n "${KIKOBOT_NODE_BIN:-}" ] && node_version_ok "$KIKOBOT_NODE_BIN"; then
    NODE_BIN="$KIKOBOT_NODE_BIN"
    return 0
  fi
  if node_version_ok "$MANAGED_NODE_DIR/bin/node"; then
    NODE_BIN="$MANAGED_NODE_DIR/bin/node"
    return 0
  fi
  local sys_node
  sys_node="$(command -v node || true)"
  if [ -n "$sys_node" ] && node_version_ok "$sys_node"; then
    NODE_BIN="$sys_node"
    return 0
  fi

  echo "[KikoBot] 当前系统 Node 版本低于 Pi 1.5.2 要求的 >= 22.19，正在安装独立 Node ${NODE_TARGET_VER} 到 ${MANAGED_NODE_DIR}（不影响系统 Node）..."
  local os arch
  case "$(uname -s)" in
    Darwin) os="darwin" ;;
    Linux)  os="linux" ;;
    *)
      echo "[KikoBot] 不支持的操作系统 $(uname -s)，请手动安装 Node >= 22.19 并设置 KIKOBOT_NODE_BIN"
      exit 1
      ;;
  esac
  case "$(uname -m)" in
    arm64|aarch64) arch="arm64" ;;
    x86_64|amd64)  arch="x64" ;;
    *)
      echo "[KikoBot] 不支持的 CPU 架构 $(uname -m)，请手动安装 Node >= 22.19"
      exit 1
      ;;
  esac

  local archive="node-${NODE_TARGET_VER}-${os}-${arch}.tar.gz"
  local url="https://nodejs.org/dist/${NODE_TARGET_VER}/${archive}"
  local tmpdir
  tmpdir="$(mktemp -d)"
  trap 'rm -rf "$tmpdir"' EXIT

  curl -fsSL "$url" -o "$tmpdir/$archive"
  mkdir -p "$MANAGED_NODE_DIR"
  tar -xzf "$tmpdir/$archive" -C "$MANAGED_NODE_DIR" --strip-components=1
  rm -rf "$tmpdir"
  trap - EXIT

  NODE_BIN="$MANAGED_NODE_DIR/bin/node"
  echo "[KikoBot] 已就绪：$("$NODE_BIN" -v) ($NODE_BIN)"
}

ensure_node
NPM_BIN="$(dirname "$NODE_BIN")/npm"
if [ ! -x "$NPM_BIN" ]; then
  NPM_BIN="$(command -v npm)"
fi

if [ ! -d "$ROOT_DIR/runtime/node_modules/@earendil-works/pi-coding-agent" ] || [ "$REBUILD" -eq 1 ]; then
  echo "[KikoBot] 安装 Pi 1.5.2 运行时依赖..."
  (cd "$ROOT_DIR/runtime" && PATH="$(dirname "$NODE_BIN"):$PATH" "$NPM_BIN" install --no-audit --no-fund)
fi

if [ ! -f "$ROOT_DIR/web/dist/index.html" ] || [ "$REBUILD" -eq 1 ]; then
  echo "[KikoBot] 构建前端界面 (web/dist)..."
  (cd "$ROOT_DIR/web" && PATH="$(dirname "$NODE_BIN"):$PATH" "$NPM_BIN" install --no-audit --no-fund && PATH="$(dirname "$NODE_BIN"):$PATH" "$NPM_BIN" run build)
fi

if [ ! -x "$ROOT_DIR/backend/bin/kikobot" ] || [ "$REBUILD" -eq 1 ]; then
  echo "[KikoBot] 构建 Go 单服务二进制..."
  mkdir -p "$ROOT_DIR/backend/bin"
  (cd "$ROOT_DIR/backend" && go build -o bin/kikobot ./cmd/kikobot)
fi

if [ "$SETUP_ONLY" -eq 1 ]; then
  echo "[KikoBot] 环境与构建全部就绪！"
  exit 0
fi

echo ""
echo "  ┌─────────────────────────────────────────────┐"
echo "  │  KikoBot 本地 AI 机器人客户端已启动          │"
echo "  │  访问地址: http://${ADDR}               │"
echo "  │  数据目录: ${DATA_DIR}"
echo "  │  Node 运行时: $("$NODE_BIN" -v)"
echo "  └─────────────────────────────────────────────┘"
echo ""

export KIKOBOT_ADDR="$ADDR"
export KIKOBOT_DATA_DIR="$DATA_DIR"
export KIKOBOT_REPO_ROOT="$ROOT_DIR"
export KIKOBOT_NODE_BIN="$NODE_BIN"
exec "$ROOT_DIR/backend/bin/kikobot"
