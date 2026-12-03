#!/bin/sh
# Installs the latest successful `dev` build from CI (.github/workflows/dev-mac.yml): "Zoes Dev.app" into ~/Applications
# and the pocketd beside it as the dev launchd service. Touches only the Dev channel: bundle dev.mingo.anywhere.dev, service dev.mingo.anywhere.dev.pocketd.
# Run it from a terminal outside Zoes. A service already running this pocketd path upgrades itself; any other is reloaded, which closes the Dev app's Terminals.
# Usage: scripts/install-dev.sh [--no-service]   (--no-service: only unpack, leave the running app and the service alone)
# Env: ZOES_DEV_APPS (default ~/Applications), ZOES_DEV_BIN (where pocketd lives, default ~/Library/Application Support/Zoes Dev).
set -eu
REPO=mingo023/zoes
BRANCH=dev
BUNDLE_ID=dev.mingo.anywhere.dev
LABEL=dev.mingo.anywhere.dev.pocketd
SERVICE=1
case "${1:-}" in
  --no-service) SERVICE=0 ;;
  "") ;;
  *) echo "usage: scripts/install-dev.sh [--no-service]" >&2; exit 2 ;;
esac
[ "$(uname -s)" = Darwin ] || { echo "install-dev: macOS only" >&2; exit 1; }
command -v gh >/dev/null || { echo "install-dev: needs the gh CLI, signed in" >&2; exit 1; }
APPS="${ZOES_DEV_APPS:-$HOME/Applications}"
BIN="${ZOES_DEV_BIN:-$HOME/Library/Application Support/Zoes Dev}"

# `pocketd daemon install` refuses these; the service always uses the default home and socket.
unset POCKET_HOME POCKETD_SOCK

run=$(gh run list -R "$REPO" -w dev-mac.yml -b "$BRANCH" -s success -L 1 --json databaseId,headSha -q '.[0] // empty | "\(.databaseId) \(.headSha)"')
[ -n "$run" ] || { echo "install-dev: no successful dev-mac run on $BRANCH yet" >&2; exit 1; }
id=${run% *}
sha=${run#* }
artifact=$(gh api "repos/$REPO/actions/runs/$id/artifacts" -q '.artifacts[0].id // empty')
[ -n "$artifact" ] || { echo "install-dev: run $id has no artifact (expired?)" >&2; exit 1; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
echo "install-dev: run $id ($(echo "$sha" | cut -c1-7)) from $BRANCH"
# The artifact is the build's zip itself, so the API returns it as is.
gh api "repos/$REPO/actions/artifacts/$artifact/zip" > "$work/dev.zip"
mkdir "$work/out"
ditto -x -k "$work/dev.zip" "$work/out"
app="$work/out/Zoes Dev.app"
pocketd="$work/out/pocketd"
[ -d "$app" ] && [ -f "$pocketd" ] || { echo "install-dev: the artifact lacks Zoes Dev.app or pocketd" >&2; exit 1; }

if [ "$SERVICE" = 1 ]; then
  osascript -e "if application id \"$BUNDLE_ID\" is running then tell application id \"$BUNDLE_ID\" to quit" >/dev/null 2>&1 || true
fi
mkdir -p "$APPS"
rm -rf "$APPS/Zoes Dev.app"
ditto "$app" "$APPS/Zoes Dev.app"
find "$APPS/Zoes Dev.app" -exec xattr -c {} +
echo "install-dev: $APPS/Zoes Dev.app"

mkdir -p "$BIN"
chmod +x "$pocketd"
xattr -c "$pocketd"
cp "$pocketd" "$BIN/pocketd.new"
mv -f "$BIN/pocketd.new" "$BIN/pocketd"
echo "install-dev: $BIN/pocketd"

if [ "$SERVICE" = 0 ]; then
  echo "install-dev: service untouched (--no-service)"
  exit 0
fi
uid=$(id -u)
plist="$HOME/Library/LaunchAgents/$LABEL.plist"
loaded=0
launchctl print "gui/$uid/$LABEL" >/dev/null 2>&1 && loaded=1
# Before install rewrites the plist: does launchd run this very path already?
same=0
[ "$loaded" = 1 ] && launchctl print "gui/$uid/$LABEL" | grep -qF "program = $BIN/pocketd" && same=1
"$BIN/pocketd" daemon install
# pocketd restarts itself on a changed binary; launchd keeps an old path until the label is reloaded.
if [ "$loaded" = 1 ] && [ "$same" = 0 ]; then
  launchctl bootout "gui/$uid/$LABEL"
  while launchctl print "gui/$uid/$LABEL" >/dev/null 2>&1; do sleep 1; done
  launchctl bootstrap "gui/$uid" "$plist"
  echo "install-dev: $LABEL reloaded on the new pocketd"
fi
