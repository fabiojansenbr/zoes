import Client
import DesignSystem
import Fixtures
import Foundation
import Stores
import SwiftUI
import Wire

public enum PairingGallery {
    static let link = PairingLink(host: "macbook-pro.tail4b2c.ts.net", code: "q3xYq3xYq3xYq3xYq3xY_-", name: "MacBook Pro")
    static let phone = CGSize(width: 393, height: 852)

    @MainActor public static var scenes: [GalleryScene] {
        [
            GalleryScene("d0.0") { AnyView(PairingView(model: model(), intro: true)) },
        ] + OnboardingSlide.allCases.flatMap { slide in
            [false, true].map { dark in
                GalleryScene("d0.\(slide.rawValue * 2 + (dark ? 2 : 1))", dark: dark) { AnyView(stack { OnboardingView(model: model(), at: slide) }) }
            }
        } + [
            GalleryScene("d1.1") { AnyView(PairingView(model: model())) },
            GalleryScene("onboarding-cloud") { AnyView(stack { OnboardingView(model: model(), at: OnboardingSlide.allCases.last!, signIn: {}) }) },
            GalleryScene("cloud-sign-in", dark: true) { AnyView(stack { WelcomeView(model: model(), cloud: .preview(machines: nil)) }) },
            GalleryScene("d1.2", dark: true) { AnyView(stack { ScanView(model: model(), fixed: .scanning) }) },
            GalleryScene("d1.13", dark: true) { AnyView(stack { ScanView(model: model(), fixed: .notOurs) }) },
            GalleryScene("d1.14", dark: true) { AnyView(stack { ScanView(model: model(), fixed: .denied) }) },
            GalleryScene("d1.3") { AnyView(stack { EnterCodeView(model: model(knownHost: "")) }) },
            GalleryScene("d1.4") { AnyView(stack { ConfirmView(model: model(), link: link) }) },
            GalleryScene("d1.8", size: CGSize(width: 393, height: 308)) { AnyView(pairStates) },
            GalleryScene("d1.5") { AnyView(ended(.revoked)) },
            GalleryScene("d1.9") { AnyView(forgetConfirm) },
            GalleryScene("d1.10", size: CGSize(width: 393, height: 430)) { AnyView(ended(.updateMac)) },
            GalleryScene("d1.11", size: CGSize(width: 393, height: 430)) { AnyView(ended(.updatePhone)) },
            GalleryScene("d1.12", size: CGSize(width: 393, height: 430)) { AnyView(ended(.stopped)) },
            GalleryScene("pairing-pairing") { AnyView(stack { ConfirmView(model: model(phase: .pairing), link: link) }) },
            GalleryScene("pairing-unreachable") { AnyView(stack { ConfirmView(model: model(phase: .failed(.unreachable)), link: link) }) },
            GalleryScene("pairing-expired", dark: true) { AnyView(stack { ConfirmView(model: model(phase: .failed(.expired)), link: link) }) },
            GalleryScene("pairing-paired") { AnyView(stack { ConfirmView(model: model(phase: .paired("MacBook Pro")), link: link) }) },
            GalleryScene("import-pick") { AnyView(importing([:])) },
            GalleryScene("import-help", dark: true) { AnyView(importing([:], help: "nas")) },
            GalleryScene("import-adding") { AnyView(importing(["box": .added, "gpu": .adding])) },
            GalleryScene("import-failed") { AnyView(importing(["box": .unreachable])) },
            GalleryScene("import-done", dark: true) { AnyView(importing(["box": .added, "gpu": .added])) },
            GalleryScene("banner-reconnecting", size: CGSize(width: 393, height: 120)) { AnyView(banner(offlineFor: 10)) },
            GalleryScene("banner-unreachable", size: CGSize(width: 393, height: 120), dark: true) { AnyView(banner(offlineFor: 45)) },
        ]
    }

    @MainActor
    public static func sampleApp(offlineFor: TimeInterval = 0) -> AppModel {
        let app = AppModel()
        let hello = { (name: String, serverId: String) in
            var hello = Sample.hello
            hello.hostname = name
            hello.serverId = serverId
            return hello
        }
        let dropped = Date().addingTimeInterval(-offlineFor)
        let main = HostModel(credentials: credentials("d-mbp", Self.link.host, Self.link.name), now: { dropped })
        main.apply([.connected(hello(Self.link.name, Sample.mac))] + Sample.snapshot.map(ConnectionEvent.message))
        if offlineFor > 0 { main.apply([.closed(.retrying(seconds: 4))]) }
        app.add(main, start: false)
        let mini = app.add(credentials("d-mini", "100.101.4.9:4517", "Mac mini"), start: false)
        mini.apply([.connected(hello("Mac mini", "mini"))])
        let studio = app.add(credentials("d-studio", "studio.tail4a2b.ts.net:4517", "Studio"), start: false)
        studio.apply([.closed(.stopped)])
        return app
    }

    static func credentials(_ id: String, _ host: String, _ name: String) -> Credentials {
        Credentials(host: host, deviceToken: "t", deviceId: id, macName: name, clientId: "ios-gallery")
    }

    @MainActor
    static func model(phase: PairingModel.Phase = .idle, knownHost: String? = nil) -> PairingModel {
        let model = PairingModel(app: AppModel(), knownHost: knownHost, phoneName: "Mingo’s iPhone")
        model.path = []
        model.phase = phase
        return model
    }

    public static let machines = [
        Machine(id: "box", name: "build-box", hostId: "h1", online: true, tailnet: true, projects: 3),
        Machine(id: "gpu", name: "gpu-server", hostId: "h2", online: true, tailnet: true, projects: 1),
        Machine(id: "nas", name: "old-nas", hostId: "h3", online: true, tailnet: false, projects: 0),
    ]

    @MainActor
    static func importing(_ outcomes: [String: MachineImport.Outcome], help: String? = nil) -> some View {
        let adding = MachineImport(app: AppModel(), host: host([]), phoneName: "iPhone")
        adding.preview(outcomes)
        return ImportMachinesView(adding, machines: machines, help: help)
    }

    @MainActor
    static func stack<V: View>(@ViewBuilder _ view: () -> V) -> some View {
        NavigationStack { view() }
    }

    @MainActor
    static func host(_ events: [ConnectionEvent], offlineFor: TimeInterval = 0) -> HostModel {
        let start = Date().addingTimeInterval(-offlineFor)
        let host = HostModel(credentials: credentials("d1", Self.link.host, Self.link.name), now: { start })
        host.apply(events)
        return host
    }

    @MainActor
    static func ended(_ outcome: CloseOutcome) -> some View {
        EndedView(app: AppModel(), host: host([.closed(outcome)]))
    }

    @MainActor
    static func banner(offlineFor: TimeInterval) -> some View {
        VStack {
            ConnectionBanner(host: host([.closed(.retrying(seconds: 2))], offlineFor: offlineFor)).padding(.horizontal, Space.l)
            Spacer()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .screenBackground()
    }

    @MainActor
    static var pairStates: some View {
        VStack(alignment: .leading, spacing: 16) {
            ForEach([("Waiting", ProgressButton.Phase.waiting), ("Paired", .done("Paired")), ("Failed", .failed("Try again"))], id: \.0) { label, phase in
                VStack(alignment: .leading, spacing: 6) {
                    Text(label).font(.system(size: 11, design: .monospaced)).foregroundStyle(Palette.text2.color)
                    ProgressButton(phase) {}
                }
            }
        }
        .padding(25)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .background(Palette.surface.color, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
        .padding(.horizontal, 0)
        .screenBackground()
    }

    @MainActor
    static var forgetConfirm: some View {
        ZStack(alignment: .bottom) {
            ended(.revoked)
            Color.black.opacity(0.35).ignoresSafeArea()
            VStack(spacing: Space.s) {
                VStack(spacing: 0) {
                    VStack(spacing: 4) {
                        Text("Forget MacBook Pro?").font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.text2.color)
                        Text(EndedView.forgetMessage).font(.system(size: 13)).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center)
                    }
                    .padding(.vertical, Space.m).padding(.horizontal, Space.l)
                    Divider()
                    Text("Forget MacBook Pro").font(.system(size: 20)).foregroundStyle(Palette.red.color).frame(maxWidth: .infinity, minHeight: 57)
                }
                .background(Palette.menu.color, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                Text("Cancel").font(.system(size: 20, weight: .semibold)).foregroundStyle(Palette.accent.color).frame(maxWidth: .infinity, minHeight: 57)
                    .background(Palette.menu.color, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            }
            .padding(.horizontal, Space.s)
            .padding(.bottom, 34)
        }
    }
}
