#!/bin/sh
# One-time, per machine: installs sccache and cargo-sweep and points cargo's user config at sccache.
# Not in the repo's .cargo/config.toml: CI and machines without sccache would fail every build.
# Usage: scripts/setup-build-cache.sh
set -eu

for tool in sccache cargo-sweep; do
  command -v "$tool" >/dev/null 2>&1 || cargo install "$tool" --locked
done

SCCACHE="$(command -v sccache || echo "${CARGO_HOME:-$HOME/.cargo}/bin/sccache")"
CONFIG="${CARGO_HOME:-$HOME/.cargo}/config.toml"
mkdir -p "$(dirname "$CONFIG")"
touch "$CONFIG"

if grep -q '^rustc-wrapper' "$CONFIG"; then
  echo "$CONFIG already sets rustc-wrapper; left alone."
else
  printf '\n[build]\nrustc-wrapper = "%s"\n' "$SCCACHE" >> "$CONFIG"
  echo "Set rustc-wrapper = \"$SCCACHE\" in $CONFIG"
fi

if [ "$(uname -s)" = Linux ] && ! command -v mold >/dev/null 2>&1; then
  echo "Optional, faster links on Linux: install mold (e.g. sudo pacman -S mold), then see docs/build-speed.md."
fi
