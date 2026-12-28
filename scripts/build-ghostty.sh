#!/bin/sh
# libghostty's C API has no stable version yet, so the commit is pinned.
# Usage: build-ghostty.sh [linux-arm64|linux-amd64|windows-arm64|windows-amd64]; no target builds the macOS lib.
set -eu
REV=c7f68a7f48c6a5b357689eb8c2328bc2dab5d8ed
# The aro commit that REV's translate_c names; bump the two together.
ARO=d0c8c4d9c55daa7ef6e40cf0f630a5b5e900989b
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DIR="$ROOT/third_party/ghostty"
TARGET="${1:-}"
case "$TARGET" in
  "")
    OUT="$DIR/zig-out"
    LIB="$OUT/lib/ghostty-vt.xcframework/macos-arm64_x86_64/libghostty-vt.a"
    ;;
  linux-arm64|linux-amd64)
    OUT="$DIR/zig-out-$TARGET"
    LIB="$OUT/lib/libghostty-vt.a"
    ;;
  windows-arm64|windows-amd64)
    OUT="$DIR/zig-out-$TARGET"
    LIB="$OUT/lib/ghostty-vt-static.lib"
    ;;
  *)
    echo "build-ghostty: unknown target $TARGET (want linux-arm64, linux-amd64, windows-arm64 or windows-amd64)" >&2
    exit 2
    ;;
esac
STAMP="$OUT/.rev"
SHORT=$(echo "$REV" | cut -c1-7)
if [ -f "$LIB" ] && [ "$(cat "$STAMP" 2>/dev/null)" = "$REV" ]; then
  echo "ghostty ok (cached $SHORT)"
  exit 0
fi
# A linked third_party belongs to another checkout whose lib others link against: read it, never rebuild it.
if [ -L "$ROOT/third_party" ]; then
  if [ -f "$LIB" ] && [ "$(git -C "$DIR" rev-parse HEAD 2>/dev/null)" = "$REV" ]; then
    echo "ghostty ok (shared $SHORT)"
    exit 0
  fi
  echo "build-ghostty: $(readlink "$ROOT/third_party")/ghostty isn't built at $SHORT; run scripts/build-ghostty.sh $TARGET in that checkout" >&2
  exit 1
fi
if [ ! -d "$DIR/.git" ]; then
  git clone https://github.com/ghostty-org/ghostty.git "$DIR"
fi
git -C "$DIR" checkout --quiet "$REV"
cd "$DIR"
# translate_c takes aro from codeberg.org, whose outages failed the build. Zig looks packages up by hash, so it uses this copy.
# A failure isn't fatal: offline, the build can still find aro in Zig's cache.
zig fetch "git+https://github.com/Vexu/arocc#$ARO" || true
case "$TARGET" in
  # The xcframework's macOS lib is universal (arm64 + x86_64); it needs xcodebuild.
  "") zig build -Demit-lib-vt -Demit-xcframework=true -Doptimize=ReleaseFast ;;
  linux-arm64) zig build -Demit-lib-vt -Doptimize=ReleaseFast -Dtarget=aarch64-linux-gnu --prefix "$OUT" ;;
  linux-amd64) zig build -Demit-lib-vt -Doptimize=ReleaseFast -Dtarget=x86_64-linux-gnu --prefix "$OUT" ;;
  windows-arm64) zig build -Demit-lib-vt -Doptimize=ReleaseFast -Dtarget=aarch64-windows-gnu --prefix "$OUT" ;;
  windows-amd64) zig build -Demit-lib-vt -Doptimize=ReleaseFast -Dtarget=x86_64-windows-gnu --prefix "$OUT" ;;
esac
echo "$REV" > "$STAMP"
