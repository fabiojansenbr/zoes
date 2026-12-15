#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")"
case "$3" in
  find) export FIND=1 ;;
  tabs) export EXTRA=1 SPEC=chat=chat,bench-stream ;;
  normal) ;;
  snapshot) export SPEC=chat=chat ;;
esac
taskset -c "${BENCH_CORES:-0-5}" xvfb-run -a -s '-screen 0 1680x1050x24' bash frame.sh "$1" "$2"
