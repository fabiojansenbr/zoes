import Foundation
import Testing
@testable import Client

@Suite("Build identity")
struct BuildIdentityTests {
    private static let ios = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()

    private static func spec() throws -> String {
        try String(contentsOf: ios.appending(path: "project.yml"), encoding: .utf8)
    }

    private static func plist(_ path: String) throws -> [String: Any] {
        let data = try Data(contentsOf: ios.appending(path: path))
        return try #require(PropertyListSerialization.propertyList(from: data, format: nil) as? [String: Any])
    }

    /// A project-wide setting of one configuration in `project.yml`.
    private static func setting(_ key: String, _ configuration: String, in spec: String) -> String? {
        let pattern = try? Regex("\(configuration):\\n(?:\\s+\\w+:.*\\n)*?\\s+\(key):\\s*(.+)")
        return spec.firstMatch(of: pattern!)?.output[1].substring.map { String($0).trimmingCharacters(in: .whitespaces) }
    }

    @Test("Debug builds are the Zoes Dev app, with its own bundle id and app group; Release keeps the original")
    func configurations() throws {
        let spec = try Self.spec()
        #expect(Self.setting("ZOES_APP_ID", "Debug", in: spec) == "dev.mingo.anywhere.dev")
        #expect(Self.setting("ZOES_APP_GROUP", "Debug", in: spec) == "group.dev.mingo.anywhere.dev")
        #expect(Self.setting("ZOES_DISPLAY_NAME", "Debug", in: spec) == "Zoes Dev")
        #expect(Self.setting("ZOES_APP_ID", "Release", in: spec) == "dev.mingo.anywhere")
        #expect(Self.setting("ZOES_APP_GROUP", "Release", in: spec) == "group.dev.mingo.anywhere")
        #expect(Self.setting("ZOES_DISPLAY_NAME", "Release", in: spec) == "Zoes")
    }

    @Test("the Dev configuration, which TestFlight's Zoes Dev app is built with, has Debug's identity and api")
    func devConfiguration() throws {
        let spec = try Self.spec()
        #expect(spec.contains("Dev: release"))
        for key in ["ZOES_APP_ID", "ZOES_APP_GROUP", "ZOES_DISPLAY_NAME", "ZOES_URL_SCHEME"] {
            #expect(Self.setting(key, "Dev", in: spec) == Self.setting(key, "Debug", in: spec), "\(key)")
        }
        #expect(spec.contains("Dev:\n          ZOES_API: https://api-dev.zoes.app"))
    }

    @Test("the app and its two extensions take their bundle ids from the build's app id")
    func bundleIDs() throws {
        let spec = try Self.spec()
        let ids = spec.matches(of: /PRODUCT_BUNDLE_IDENTIFIER:\s*(\S+)/).map { String($0.1) }
        #expect(ids == ["$(ZOES_APP_ID)", "$(ZOES_APP_ID).widgets", "$(ZOES_APP_ID).notify"])
    }

    @Test("every target's entitlements name the build's app group and keychain group, and its Info.plist hands the group to Swift")
    func entitlementsAndInfo() throws {
        for dir in [("App", "Zoes"), ("Widgets", "ZoesWidgets"), ("NotificationService", "ZoesNotify")] {
            let entitlements = try Self.plist("\(dir.0)/\(dir.1).entitlements")
            #expect(entitlements["com.apple.security.application-groups"] as? [String] == ["$(ZOES_APP_GROUP)"], "\(dir.0)")
            #expect(entitlements["keychain-access-groups"] as? [String] == ["$(AppIdentifierPrefix)$(ZOES_APP_ID)"], "\(dir.0)")
            #expect(try Self.plist("\(dir.0)/Info.plist")["ZoesAppGroup"] as? String == "$(ZOES_APP_GROUP)", "\(dir.0)")
        }
        #expect(try Self.plist("App/Info.plist")["CFBundleDisplayName"] as? String == "$(ZOES_DISPLAY_NAME)")
    }

    @Test("the app group comes from the bundle's Info.plist, and a build that names none uses the original")
    func bundledGroup() {
        #expect(Keychain.bundledAppGroup( ["ZoesAppGroup": "group.dev.mingo.anywhere.dev"]) == "group.dev.mingo.anywhere.dev")
        for info in [["ZoesAppGroup": ""], ["ZoesAppGroup": "$(ZOES_APP_GROUP)"], nil] as [[String: Any]?] {
            #expect(Keychain.bundledAppGroup( info) == "group.dev.mingo.anywhere")
        }
    }
}
