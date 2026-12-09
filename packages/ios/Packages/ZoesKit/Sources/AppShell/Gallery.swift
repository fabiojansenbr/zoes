import DesignSystem
import Domain
import FeaturePairing
import FeatureSettings
import Fixtures
import Foundation
import Stores
import SwiftUI

public enum AppShellGallery {
    static let phone = CGSize(width: 393, height: 852)
    static let pad = CGSize(width: 1180, height: 820)

    @MainActor public static var scenes: [GalleryScene] {
        designScenes + [false, true].flatMap { dark in
            let suffix = dark ? "-dark" : ""
            return [
                GalleryScene("root-phone\(suffix)", size: phone, dark: dark) { AnyView(root(.phone, tab: .sessions)) },
                GalleryScene("root-phone-settings\(suffix)", size: phone, dark: dark) { AnyView(root(.phone, tab: .settings)) },
                GalleryScene("root-phone-reconnecting\(suffix)", size: phone, dark: dark) { AnyView(root(.phone, tab: .sessions, mac: 1)) },
                GalleryScene("root-phone-revoked\(suffix)", size: phone, dark: dark) { AnyView(root(.phone, tab: .sessions, mac: 2)) },
                GalleryScene("root-phone-unpaired\(suffix)", size: phone, dark: dark) { AnyView(RootView(app: AppModel(), layout: .phone)) },
                GalleryScene("root-phone-held\(suffix)", size: phone, dark: dark) {
                    AnyView(root(.phone, tab: .sessions, mac: 1) { navigator, app in
                        navigator.open(.agent(mac: app.hosts[1].mac, agentId: "a1"), macs: [MacRef(id: app.hosts[1].id, serverId: app.hosts[1].mac, online: false)])
                    })
                },
                GalleryScene("root-phone-reconnecting-pushed\(suffix)", size: phone, dark: dark) {
                    AnyView(root(.phone, tab: .sessions, mac: 1) { navigator, app in
                        navigator.sessionsPath = [.project(mac: app.hosts[1].mac, path: "/Users/mingo/code/zoes")]
                    })
                },
                GalleryScene("root-phone-ended-pushed\(suffix)", size: phone, dark: dark) {
                    AnyView(root(.phone, tab: .sessions, mac: 2) { navigator, app in
                        navigator.sessionsPath = [.project(mac: app.hosts[2].mac, path: "/Users/mingo/code/zoes")]
                    })
                },
                // A chat whose turns pocketd keeps: the chip under an answer opens what its turn changed.
                GalleryScene("root-phone-turns\(suffix)", size: phone, dark: dark) { AnyView(turns()) },
                GalleryScene("root-phone-turn\(suffix)", size: phone, dark: dark) { AnyView(turns(opened: 2)) },
                GalleryScene("root-phone-edit-from\(suffix)", size: phone, dark: dark) { AnyView(turns(editing: true)) },
                GalleryScene("root-pad\(suffix)", size: pad, dark: dark) { AnyView(root(.pad, tab: .sessions)) },
                GalleryScene("root-pad-tree\(suffix)", size: pad, dark: dark) {
                    AnyView(root(.pad, tab: .sessions, tree: .worktree(mac: Sample.mac, path: "/Users/mingo/.worktrees/zoes/fix-login")))
                },
                GalleryScene("root-pad-settings\(suffix)", size: pad, dark: dark) { AnyView(root(.pad, tab: .settings)) },
            ]
        }
    }

    @MainActor
    static var designScenes: [GalleryScene] {
        [
            GalleryScene("d2.1-shell", size: phone) { AnyView(designRoot(offlineFor: 0)) },
            GalleryScene("d1.6", size: phone) { AnyView(designRoot(offlineFor: 10)) },
            GalleryScene("d1.7", size: phone) { AnyView(designRoot(offlineFor: 45)) },
        ]
    }

    @MainActor
    static func designRoot(offlineFor: TimeInterval) -> some View {
        let app = PairingGallery.sampleApp(offlineFor: offlineFor)
        let navigator = Navigator()
        navigator.select(mac: app.hosts[0].id)
        return RootView(app: app, layout: .phone, navigator: navigator)
    }

    /// `SampleTurns`' chat on the first sample Mac, pushed; with `opened`, that turn's changes over it, and with `editing`,
    /// Edit from here's confirmation up.
    @MainActor
    static func turns(opened: Int? = nil, editing: Bool = false) -> some View {
        root(.phone, tab: .sessions) { navigator, app in
            let host = app.hosts[0]
            let chat = host.chat(SampleTurns.agentId)
            host.apply(SampleTurns.messages.map { .message($0) })
            for page in SampleTurns.compares { host.git.take(page) }
            for (diff, range) in SampleTurns.diffs { host.git.take(diff, at: .base(rev: range)) }
            if editing { chat.take(SampleTurns.preview) }
            navigator.sessionsPath = [.chat(mac: host.mac, agentId: SampleTurns.agentId)]
            if let opened {
                navigator.sessionsPath.append(.turn(mac: host.mac, tree: SampleTurns.tree, range: SampleTurns.range(opened), title: "Turn \(opened + 1)", chat: SampleTurns.agentId))
            }
        }
    }

    /// The sample Macs from Settings' gallery, with the `mac`th one selected.
    @MainActor
    static func root(
        _ layout: RootView.Layout, tab: Tab, mac: Int = 0, tree: Route? = nil, then: (Navigator, AppModel) -> Void = { _, _ in }
    ) -> some View {
        let app = SettingsGallery.sampleApp()
        let navigator = Navigator()
        navigator.select(mac: app.hosts[mac].id)
        navigator.tab = tab
        navigator.tree = tree
        then(navigator, app)
        return RootView(app: app, layout: layout, navigator: navigator)
    }
}
