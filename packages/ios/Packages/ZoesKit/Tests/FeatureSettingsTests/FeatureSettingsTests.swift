import Stores
import Testing
import Wire
@testable import FeatureSettings

@Suite("Settings")
struct FeatureSettingsTests {
    @Test("each phone scope reads as what it lets this iPhone do, granted or not")
    func grants() {
        let grants = MacFacts.grants([.observe, .drive, .approve])
        #expect(grants.map(\.scope) == [.observe, .drive, .approve, .spawn])
        #expect(grants.map(\.allowed) == [true, true, true, false])
    }

    @Test("a Mac too old to send scopes is taken to grant every phone scope")
    func oldMac() {
        #expect(MacFacts.grants(nil).filter { !$0.allowed }.isEmpty)
    }

    @Test("a connected Mac's status carries its version; any other state stands alone")
    func status() {
        #expect(MacFacts.status(.online, version: "0.1.13") == "Connected · 0.1.13")
        #expect(MacFacts.status(.online, version: nil) == "Connected")
        #expect(MacFacts.status(.reconnecting, version: "0.1.13") == "Reconnecting…")
    }

    @Test("the appearance picks a colour scheme, or none to follow the system")
    func appearance() {
        #expect(Appearance.system.colorScheme == nil)
        #expect(Appearance.dark.colorScheme == .dark)
        #expect(Appearance(rawValue: "light")?.colorScheme == .light)
    }

    @Test("Peek restores the primary icon and the other choices use the alternate asset names")
    func appIcon() {
        #expect(AppIcon.peek.alternateName == nil)
        #expect(AppIcon.iris.alternateName == "Iris")
        #expect(AppIcon.cutout.alternateName == "Cutout")
    }
}
