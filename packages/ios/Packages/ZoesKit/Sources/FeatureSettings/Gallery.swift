import Client
import DesignSystem
import Fixtures
import Foundation
import Stores
import SwiftUI
import Wire

public enum SettingsGallery {
    @MainActor public static var scenes: [GalleryScene] {
        func screen(scrolled: Bool) -> AnyView {
            let app = designApp()
            let rows = app.hosts.map { NotificationsSection.Row(id: $0.id, name: $0.name, state: .registered, test: {}) }
            return AnyView(
                NavigationStack { SettingsView(app: app, center: NotificationsGallery.center(allowed: true), alerts: rows, scrolled: scrolled) }
                    .screenBackground())
        }
        return [
            GalleryScene("d15.1", size: CGSize(width: 393, height: 852)) { screen(scrolled: false) },
            GalleryScene("d15.3", size: CGSize(width: 393, height: 852)) { screen(scrolled: true) },
            GalleryScene("settings-cloud", size: CGSize(width: 393, height: 852)) {
                AnyView(NavigationStack { SettingsView(app: designApp(cloud: .preview(machines: nil)), pair: {}) })
            },
            GalleryScene("d15.2", size: CGSize(width: 393, height: 890)) {
                let app = designApp()
                return AnyView(NavigationStack { MacSettingsView(app: app, host: app.hosts[0]) }.screenBackground())
            },
        ] + cloudScenes + [false, true].flatMap { dark in
            let suffix = dark ? "-dark" : ""
            return [
                GalleryScene("settings\(suffix)", dark: dark) {
                    AnyView(NavigationStack { SettingsView(app: sampleApp(), pair: {}) })
                },
                GalleryScene("settings-machines\(suffix)", dark: dark) {
                    let app = sampleApp()
                    app.hosts[0].preview(machines: [
                        Machine(id: "gpu", name: "gpu-server", hostId: "h2", online: true, tailnet: true, projects: 1),
                        Machine(id: "nas", name: "old-nas", hostId: "h3", online: true, tailnet: false, projects: 0),
                        Machine(id: "pi", name: "lab-pi", online: false, tailnet: false, projects: 0),
                    ])
                    return AnyView(NavigationStack { SettingsView(app: app, pair: {}) })
                },
                GalleryScene("settings-machine-named\(suffix)", dark: dark) {
                    let app = sampleApp()
                    app.rename(app.hosts[0], to: "Work laptop")
                    return AnyView(NavigationStack { MacSettingsView(app: app, host: app.hosts[0]) })
                },
                GalleryScene("settings-mac-offline\(suffix)", dark: dark) {
                    let app = sampleApp()
                    return AnyView(NavigationStack { MacSettingsView(app: app, host: app.hosts[1]) })
                },
            ]
        }
    }

    @MainActor
    static func designApp(cloud: CloudAccount? = nil) -> AppModel {
        let app = AppModel(cloud: cloud)
        func mac(_ id: String, _ name: String, _ address: String, scopes: [Scope]) {
            let hello = HelloOk(
                serverId: id, hostname: name, protocolVersion: 3, caps: Caps.phone, protocol: .phone, scopes: scopes,
                host: HostState(tailnet: true, keepingAwake: true), version: "0.1.13")
            app.add(credentials(id, address, name), start: false).apply([.connected(hello)])
        }
        mac("d-mbp", "MacBook Pro", "100.84.12.7", scopes: [.observe, .drive, .approve])
        mac("d-mini", "Mac mini", "100.84.12.8", scopes: [.observe, .drive, .approve, .spawn])
        return app
    }

    /// Three Macs: one online with the sample snapshot, one dropped 12 s ago, one that revoked this phone.
    @MainActor
    public static func sampleApp() -> AppModel {
        let app = AppModel()
        let online = app.add(credentials("d-mbp", "100.77.122.82:4517", Sample.hello.hostname), start: false)
        online.apply([.connected(Sample.hello)] + Sample.snapshot.map(ConnectionEvent.message))

        let studioHello = HelloOk(
            serverId: "studio", hostname: "Studio", protocolVersion: 3, caps: Caps.phone, protocol: .phone,
            scopes: [.observe, .drive, .approve], host: HostState(tailnet: true, keepingAwake: false, terminals: false, upgradeFailed: "0.1.14"), version: "0.1.12")
        let dropped = Date().addingTimeInterval(-12)
        let studio = HostModel(credentials: credentials("d-studio", "studio.tail4a2b.ts.net:4517", "Studio"), now: { dropped })
        studio.apply([.connected(studioHello), .closed(.retrying(seconds: 4))])
        app.add(studio, start: false)

        let mini = app.add(credentials("d-mini", "100.101.4.9:4517", "Mac mini"), start: false)
        mini.apply([.closed(.revoked)])
        return app
    }

    static func credentials(_ id: String, _ host: String, _ name: String) -> Credentials {
        Credentials(host: host, deviceToken: "t", deviceId: id, macName: name, clientId: "ios-gallery")
    }
}
