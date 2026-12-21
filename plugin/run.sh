#!/bin/sh
export CLAUDE_PLUGIN_ROOT
CLAUDE_PLUGIN_ROOT=${CLAUDE_PLUGIN_ROOT:-$(dirname "$0")}
set -eu
case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  MSYS*|MINGW*|CYGWIN*) exec "$CLAUDE_PLUGIN_ROOT/runtime/windows-amd64.exe" "$@" ;;
  *) echo "EvalLock: unsupported OS" >&2; exit 2 ;;
esac
case "$(uname -m)" in
  arm64|aarch64) arch=arm64 ;;
  x86_64|amd64) arch=amd64 ;;
  *) echo "EvalLock: unsupported CPU" >&2; exit 2 ;;
esac
exec "$CLAUDE_PLUGIN_ROOT/runtime/$os-$arch" "$@"
