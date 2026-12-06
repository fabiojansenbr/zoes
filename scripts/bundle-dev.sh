#!/bin/sh
# Builds a signed "Zoes Dev.app" and opens it: macOS drops notifications from a binary with no bundle id.
# The ad-hoc signature changes every build, so macOS may ask to allow notifications again.
# Usage: scripts/bundle-dev.sh [--no-open] [--update-daemon]
# --update-daemon also builds pocketd and hands the running Dev service over to it.
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ID=dev.mingo.anywhere.dev
OPEN=1
UPDATE_DAEMON=0
for arg do
  case "$arg" in
    --no-open) OPEN=0 ;;
    --update-daemon) UPDATE_DAEMON=1 ;;
    *) echo "usage: scripts/bundle-dev.sh [--no-open] [--update-daemon]" >&2; exit 2 ;;
  esac
done
if [ "$UPDATE_DAEMON" = 1 ]; then
  DAEMON="${ZOES_DEV_BIN:-$HOME/Library/Application Support/Zoes Dev}/pocketd"
  service=$(launchctl print "gui/$(id -u)/$ID.pocketd" 2>/dev/null) || service=
  program=$(printf '%s\n' "$service" | sed -n 's/^[[:space:]]*program = //p')
  pid=$(printf '%s\n' "$service" | sed -n 's/^[[:space:]]*pid = //p')
  if [ "$program" != "$DAEMON" ] || [ -z "$pid" ] || [ ! -x "$DAEMON" ]; then
    echo "bundle-dev: --update-daemon requires the Dev service running from $DAEMON" >&2
    exit 1
  fi
fi
TARGET="${CARGO_TARGET_DIR:-$ROOT/packages/desktop/target}"
(cd "$ROOT/packages/desktop" && cargo build --release -p pocket)
swift build -c release --package-path "$ROOT/packages/desktop/notch"
APP="$TARGET/release/Zoes Dev.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$TARGET/release/pocket-desktop" "$APP/Contents/MacOS/pocket-desktop"
cp "$ROOT/packages/desktop/notch/.build/release/anywhere-notch" "$APP/Contents/MacOS/anywhere-notch"
cp "$ROOT/packages/desktop/assets/AppIcon.icns" "$APP/Contents/Resources/AppIcon.icns"
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleIdentifier</key><string>$ID</string>
  <key>CFBundleName</key><string>Zoes Dev</string>
  <key>CFBundleExecutable</key><string>pocket-desktop</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>0.0.0</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>CFBundleURLTypes</key><array><dict><key>CFBundleURLName</key><string>$ID</string><key>CFBundleURLSchemes</key><array><string>zoes-dev</string></array></dict></array>
  <key>NSHighResolutionCapable</key><true/>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
</dict>
</plist>
PLIST
codesign --force --sign - "$APP/Contents/MacOS/anywhere-notch"
codesign --force --sign - "$APP"
if [ "$UPDATE_DAEMON" = 1 ]; then
  built="$TARGET/release/pocketd"
  (cd "$ROOT/packages/pocketd" && go build -o "$built" ./cmd/pocketd)
  if ! cmp -s "$built" "$DAEMON"; then
    staged=$(mktemp "$DAEMON.new.XXXXXX")
    trap 'rm -f "$staged"' EXIT
    cp "$built" "$staged"
    chmod 755 "$staged"
    mv -f "$staged" "$DAEMON"
  fi
  inode=$(stat -f '%i' "$DAEMON")
  # A handoff keeps its PID. Check the loaded executable, even if both builds report the same version.
  for attempt in $(seq 1 30); do
    loaded=$(/usr/sbin/lsof -a -p "$pid" -d txt -Fin 2>/dev/null | awk -v path="$DAEMON" '/^i/ { inode=substr($0, 2) } /^n/ && substr($0, 2) == path { print inode }')
    if [ "$loaded" = "$inode" ] && env -u POCKET_HOME -u POCKETD_SOCK "$DAEMON" status >/dev/null; then
      echo "bundle-dev: Dev pocketd is running the new build"
      break
    fi
    if [ "$attempt" = 30 ]; then
      echo "bundle-dev: Dev pocketd hasn't loaded the new build yet" >&2
      exit 1
    fi
    sleep 1
  done
fi
if [ "$OPEN" = 0 ]; then
  echo "bundle-dev: built $APP"
  exit 0
fi
osascript -e "if application id \"$ID\" is running then tell application id \"$ID\" to quit" >/dev/null 2>&1 || true
LOG="${TMPDIR:-/tmp/}pocket-dev.log"
# `open` hands the app launchd's environment, not this shell's, so a scratch pocketd is passed on.
set --
for name in POCKETD_SOCK POCKET_HOME; do
  eval "value=\${$name:-}"
  if [ -n "$value" ]; then set -- "$@" --env "$name=$value"; fi
done
open -n --stdout "$LOG" --stderr "$LOG" "$@" "$APP"
echo "bundle-dev: open $APP · log $LOG"
