#!/bin/sh
# One-time, per machine: installs mr boxington (mbx) and the cargo shim that sends plain cargo builds through it.
# Usage: scripts/setup-build-cache.sh
set -eu

command -v mbx >/dev/null 2>&1 || cargo install mbx --locked
MBX="$(command -v mbx || echo "${CARGO_HOME:-$HOME/.cargo}/bin/mbx")"

# mbx caches nothing while cargo's config sets another rustc-wrapper, and doesn't warn.
CONFIG="${CARGO_HOME:-$HOME/.cargo}/config.toml"
if grep -Eq '^rustc-wrapper = ".*sccache"$' "$CONFIG" 2>/dev/null; then
  sed -i.before-mbx -E '/^rustc-wrapper = ".*sccache"$/d' "$CONFIG"
  echo "Removed sccache from $CONFIG (the old file is $CONFIG.before-mbx)."
fi

# With no terminal, setup installs the shim and leaves mise's config alone.
"$MBX" setup < /dev/null
"$MBX" doctor

if [ "$(uname -s)" = Linux ] && ! command -v mold >/dev/null 2>&1; then
  echo "Optional, faster links on Linux: install mold (e.g. sudo pacman -S mold), then see docs/build-speed.md."
fi
