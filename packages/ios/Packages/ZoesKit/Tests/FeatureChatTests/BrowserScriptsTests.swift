import Foundation
import Testing
@testable import FeatureChat

@Suite("Agent browser scripts")
struct BrowserScriptsTests {
    /// The desktop's page scripts, beside this package in the repo.
    static let desktop = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appendingPathComponent("desktop/crates/web/src/page")

    @Test("the phone runs the very scripts the desktop runs in an agent's page", arguments: BrowserScripts.names)
    func same(_ name: String) throws {
        let desktop = try String(contentsOf: Self.desktop.appendingPathComponent("\(name).js"), encoding: .utf8)
        #expect(!BrowserScripts.text(name).isEmpty)
        #expect(BrowserScripts.text(name) == desktop, "copy packages/desktop/crates/web/src/page/\(name).js to Sources/FeatureChat/Resources/browser")
    }
}
