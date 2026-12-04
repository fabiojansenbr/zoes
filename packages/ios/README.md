# Zoes for iPhone and iPad

The native SwiftUI phone app ([ADR 0007](../../docs/adr/0007-native-ios-app.md)). Nearly all of it is the local Swift package [`Packages/ZoesKit`](Packages/ZoesKit); the Xcode targets in `App/`, `Widgets/` and `NotificationService/` only compose it. The module map and the rules every module follows are in [`docs/mobile/plan.md`](../../docs/mobile/plan.md), and the wire contract in [`docs/mobile/protocol.md`](../../docs/mobile/protocol.md).

## Without Xcode

The package builds and tests on macOS 14 or later with a Swift 6.2 toolchain, for example from [swiftly](https://www.swift.org/install):

```sh
make build      # every module, for macOS
make test       # every test, swift-testing
make bench      # decode timings at repo scale, in release
```

Run one module with its own scratch folder so parallel builds don't share `.build`:

```sh
cd Packages/ZoesKit
swift build --scratch-path /tmp/ak-me --target Wire
swift test --scratch-path /tmp/ak-me --filter WireTests
```

Code that needs the iOS SDK (UIKit, ActivityKit, WidgetKit, SwiftTerm's view, iOS 26 glass) sits inside `#if os(iOS)` and is only compiled by Xcode. `make typecheck-ios` typechecks it, and the `App/`, `Widgets/` and `NotificationService/` sources, as Mac Catalyst against the Command Line Tools SDK; [`scripts/ios-typecheck`](scripts/ios-typecheck/typecheck.py) says what that can't see.

## With Xcode

```sh
brew install xcodegen
make gen        # writes Zoes.xcodeproj from project.yml
open Zoes.xcodeproj
```

Set your team under Signing for the three targets, then run the `Zoes` scheme. The app needs push notifications, an App Group and keychain sharing, all named in the `.entitlements` files. Release is `dev.mingo.anywhere` with the group `group.dev.mingo.anywhere`; Debug is the separate Zoes Dev app, `dev.mingo.anywhere.dev` with `group.dev.mingo.anywhere.dev`, so both install side by side. Both sets are in `project.yml`.

A push to `dev` that touches `packages/ios` uploads Zoes Dev to its TestFlight app, built with the `Dev` configuration: Debug's identity and api (`api-dev.zoes.app`) with Release's optimization, and no `DEBUG` flag, so its push tokens are production ones. `.github/workflows/release-ios.yml` runs `scripts/release.sh` with `ANYWHERE_IOS_DEV=1`.
