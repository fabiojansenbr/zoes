#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")"
unset WAYLAND_DISPLAY POCKETD_SOCK POCKETD_PARENT POCKETD_PTY
export FIXTURE_CHAT=perf-$2 FIXTURE_CONVERSATION=few CAPTURE_CACHED=1
fx=$(mktemp -d "$PWD/ui.XXXXXX")
echo "$fx" > "$1.$2.${BENCH_CORES:-qa}.last"
: >"$fx.log"
bun fixture.ts chat "$fx" >"$fx.log" 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null || true' EXIT
until grep -q ready "$fx.log"; do kill -0 "$pid" && [ "$SECONDS" -lt 15 ] || { tail -4 "$fx.log"; exit 1; }; sleep .15; done
mkdir "$fx/shots"
env LD_LIBRARY_PATH="$HOME/.local/opt/Zoes-dev/cef" HOME="$fx/home" POCKET_HOME="$fx/pocket" USER=dev CAPTURE_SCROLLS="830,460,0,23" timeout 120s "./desktop-$1" --capture "$fx/shots" "${SPEC:-chat=chat,bench-stream,bench-scroll}" >"$fx.log-app" 2>&1 || { tail -10 "$fx.log-app"|cut -c1-150;exit 1; }
grep -E '^STREAM|^TABS|^FIRST|^HITS|^\[bench-scroll\]' "$fx.log-app" || { tail -5 "$fx.log-app"; exit 1; }
