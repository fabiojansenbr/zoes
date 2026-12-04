#!/bin/sh
# Uploads the iPhone app to TestFlight and submits it to the public external group (ADR 0007).
# Usage: packages/ios/scripts/release.sh <version>    e.g. 0.2.0-beta.1, uploaded as 0.2.0: App Store versions are numbers only.
# Needs Xcode, xcodegen, CHANGELOG.md's section for the version (its "What to Test"), and an App Store Connect API key
# with the Admin role, which cloud signing needs: ANYWHERE_ASC_KEY (path to its .p8), ANYWHERE_ASC_KEY_ID, ANYWHERE_ASC_ISSUER,
# and an Apple Development identity of the team in the keychain to sign the archive.
# ANYWHERE_TESTFLIGHT_GROUP names the group, default "Public".
# ANYWHERE_IOS_DEV=1 uploads the Zoes Dev app instead (the Dev configuration: dev.mingo.anywhere.dev on api-dev.zoes.app) to the
# internal group "Internal", with the latest commits as its "What to Test". The version is optional: the newest CHANGELOG.md section.
set -eu
IOS="$(cd "$(dirname "$0")/.." && pwd)"
if [ -n "${ANYWHERE_IOS_DEV:-}" ]; then
  CONFIG=Dev BUNDLE_ID=dev.mingo.anywhere.dev GROUP="${ANYWHERE_TESTFLIGHT_GROUP:-Internal}"
  VERSION="${1:-$(sed -n '/^## /{s/^## //p;q;}' "$IOS/../../CHANGELOG.md")}"
else
  CONFIG=Release BUNDLE_ID=dev.mingo.anywhere GROUP="${ANYWHERE_TESTFLIGHT_GROUP:-Public}"
  VERSION="${1:?usage: release.sh <version>}"
fi
MARKETING="${VERSION%%-*}"
# The UTC minute, so every upload's build number is above the last one's.
BUILD="$(date -u +%y%m%d%H%M)"
OUT="$(mktemp -d)"
: "${ANYWHERE_ASC_KEY:?}" "${ANYWHERE_ASC_KEY_ID:?}" "${ANYWHERE_ASC_ISSUER:?}"
# Without a Development identity, the API key makes Xcode mint a new certificate per archive, until the team's limit.
security find-identity -v -p codesigning | grep -q '"Apple Development: ' \
  || { echo "release-ios: no Apple Development identity in the keychain" >&2; exit 1; }

# TestFlight caps "What to Test" at 4000 characters.
if [ -n "${ANYWHERE_IOS_DEV:-}" ]; then
  git -C "$IOS" log -10 --format='- %h %s' | head -c 4000 > "$OUT/notes.md"
else
  awk -v v="## $VERSION" '$0 == v { on = 1; next } on && /^## / { exit } on' "$IOS/../../CHANGELOG.md" | sed '/./,$!d' | head -c 4000 > "$OUT/notes.md"
fi
[ -s "$OUT/notes.md" ] || { echo "release-ios: no What to Test for $VERSION (CHANGELOG.md section, or git log for a dev build)" >&2; exit 1; }

set -- -allowProvisioningUpdates -authenticationKeyPath "$ANYWHERE_ASC_KEY" \
  -authenticationKeyID "$ANYWHERE_ASC_KEY_ID" -authenticationKeyIssuerID "$ANYWHERE_ASC_ISSUER"
(cd "$IOS" && xcodegen generate)
xcodebuild archive -project "$IOS/Zoes.xcodeproj" -scheme Zoes -configuration "$CONFIG" \
  -destination 'generic/platform=iOS' -archivePath "$OUT/Zoes.xcarchive" -skipPackagePluginValidation \
  MARKETING_VERSION="$MARKETING" CURRENT_PROJECT_VERSION="$BUILD" "$@"
xcodebuild -exportArchive -archivePath "$OUT/Zoes.xcarchive" -exportOptionsPlist "$IOS/ExportOptions.plist" \
  -exportPath "$OUT/export" "$@"

swift "$IOS/scripts/testflight.swift" "$BUNDLE_ID" "$MARKETING" "$BUILD" "$GROUP" "$OUT/notes.md"
