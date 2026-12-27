#!/bin/sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
# A mise shim is on PATH even when no version is set for it, and then only fails: run each tool to know.
runs() { "$@" > /dev/null 2>&1; }
runs cargo --version || PATH="$HOME/.cargo/bin:$PATH"
if runs bun --version; then exec bun "$here/run.ts" "$@"; fi
exec mise x bun -- bun "$here/run.ts" "$@"
