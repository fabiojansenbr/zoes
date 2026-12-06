import Client
import DesignSystem
import Fixtures
import Foundation
import Stores
import SwiftUI
import Wire

/// The account's machines as the design has them. Fake names throughout.
enum CloudSample {
    static let lena = CloudProfile(login: "lena-okafor", provider: "github")

    static func machine(_ id: String, _ route: CloudRoute?, os: String? = nil, seen: TimeInterval? = nil) -> CloudMachine {
        CloudMachine(
            hostId: id, name: id, publicKey: "", addresses: ["100.84.12.9:4518"], os: os,
            lastSeenAt: seen.map { Date().addingTimeInterval(-$0) }, route: route)
    }

    static var machines: [CloudMachine] {
        [
            machine("Lena's MacBook Pro", .network, os: "macOS 15.1"), machine("studio-mini", .network, os: "macOS 15.1"),
            machine("home-imac", .network, os: "macOS 15.1"), machine("office-mini", .network, os: "macOS 14.7", seen: 3 * 3600 + 60),
            machine("devbox-2", nil, os: "Ubuntu 24.04", seen: 2 * 86400),
        ]
    }

    static let connected = ["Lena's MacBook Pro", "studio-mini", "home-imac"]

    /// An app whose account lists `machines`, with `connected` of them on a live link.
    @MainActor
    static func app(_ machines: [CloudMachine], connected: [String]) -> AppModel {
        let app = SettingsGallery.designApp(cloud: .preview(machines: machines, profile: lena))
        for machine in machines where connected.contains(machine.hostId) {
            let hello = HelloOk(serverId: machine.hostId, hostname: machine.name, protocolVersion: 3, caps: Caps.phone, protocol: .phone, scopes: [.observe], version: "0.1.13")
            app.previewLink(of: machine, events: [.connected(hello)] + Sample.snapshot.map(ConnectionEvent.message))
        }
        return app
    }

    static var phone: CGSize { CGSize(width: 393, height: 852) }
}

extension SettingsGallery {
    @MainActor static var cloudScenes: [GalleryScene] {
        [
            GalleryScene("cloud-machines", size: CloudSample.phone, dark: true) {
                let app = CloudSample.app(CloudSample.machines, connected: CloudSample.connected)
                return AnyView(NavigationStack { SettingsView(app: app, pair: {}) })
            },
            GalleryScene("cloud-machine-detail", size: CloudSample.phone, dark: true) {
                let app = CloudSample.app(CloudSample.machines, connected: CloudSample.connected)
                return AnyView(NavigationStack { CloudMachineView(app: app, account: app.cloud!, hostId: "studio-mini") })
            },
            GalleryScene("cloud-machine-detail-last-seen", size: CloudSample.phone, dark: true) {
                let app = CloudSample.app(CloudSample.machines, connected: CloudSample.connected)
                return AnyView(NavigationStack { CloudMachineView(app: app, account: app.cloud!, hostId: "office-mini") })
            },
        ]
    }
}
