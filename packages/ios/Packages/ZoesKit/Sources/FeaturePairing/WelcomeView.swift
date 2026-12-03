import AuthenticationServices
import Client
import DesignSystem
import Stores
import SwiftUI

@MainActor
struct WelcomeView: View {
    let model: PairingModel
    /// With an account to sign in to, the screen leads with its providers and offers pairing as the other way in.
    var cloud: CloudAccount?
    @Environment(\.webAuthenticationSession) private var web
    @Environment(\.colorScheme) private var scheme

    private struct Point: Identifiable {
        let icon: Icon
        let title: String
        var id: String { title }
    }

    private static let points = [Point(icon: .bell, title: "Know when a session needs you"), Point(icon: .lock, title: "Private link over Tailscale")]
    private static let cloudPoints = [
        Point(icon: .bell, title: "Know when a session needs you"), Point(icon: .remote, title: "Reach each machine on your network or by Zoes relay"),
    ]

    var body: some View {
        VStack(spacing: 0) {
            VStack(spacing: 0) {
                Mascot(.waiting, size: 120).padding(.top, -12)
                Text("Zoes").textStyle(.largeTitle).foregroundStyle(Palette.text.color).padding(.top, 18)
                Text("Watch and drive the coding agents on your \(cloud == nil ? "Mac" : "machines"), from your iPhone")
                    .textStyle(.body).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center).frame(maxWidth: 290).padding(.top, Space.s)
            }
            .padding(.horizontal, 32)
            .fromScreenTop(110)
            GroupCard(cloud == nil ? Self.points : Self.cloudPoints, separatorInset: 52) { point in
                if cloud == nil {
                    GroupRow(point.title, leading: { RowIcon(point.icon) }, trailing: { EmptyView() })
                } else {
                    HStack(spacing: Space.m) {
                        RowIcon(point.icon)
                        Text(point.title).font(Typography.rowTitle).foregroundStyle(Palette.text.color).fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 0)
                    }
                    .padding(.horizontal, Space.m).padding(.vertical, Space.s).frame(minHeight: RowHeight.single)
                }
            }
            .padding(.horizontal, Space.l)
            .padding(.top, 28)
            Spacer(minLength: Space.l)
            Group { if let cloud { signIn(cloud) } else { actions } }.fromScreenBottom(34)
        }
        .frame(maxWidth: 560)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .modifier(WelcomeDither(on: cloud == nil || scheme == .light))
        .screenBackground()
        .hidesNavigationBar()
    }

    private var actions: some View {
        VStack(spacing: Space.s) {
            Text("On your Mac, open Zoes → Settings → Phone → Pair a phone.")
                .textStyle(.meta).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center).padding(.bottom, 6)
            Button {
                Haptics.tap()
                model.path.append(.scan)
            } label: {
                Label { Text("Scan pairing code") } icon: { Icon.qr.image(size: 18) }
            }
            .buttonStyle(.action(.primary, fullWidth: true))
            Button { model.path.append(.enter) } label: {
                Label { Text("Enter code instead") } icon: { Icon.keyboard.image(size: 18) }
            }
            .buttonStyle(.action(.secondary, fullWidth: true))
            GetTailscale()
                .padding(.top, 6)
        }
        .padding(.horizontal, Space.l)
    }
}

extension WelcomeView {
    fileprivate func signIn(_ cloud: CloudAccount) -> some View {
        VStack(spacing: Space.s) {
            ForEach(CloudProvider.allCases, id: \.self) { provider in
                Button {
                    Haptics.tap()
                    Task {
                        await cloud.signIn(provider, deviceName: PairingModel.deviceName) {
                            try await web.authenticate(using: $0, callbackURLScheme: CloudAPI.callbackScheme)
                        }
                    }
                } label: {
                    Label { Text("Continue with \(provider.title)") } icon: { ProviderMark(provider) }
                }
                .buttonStyle(.action(.secondary, fullWidth: true))
                .disabled(cloud.state == .signingIn)
            }
            if let failure = cloud.failure { Text(failure).textStyle(.meta).foregroundStyle(Palette.red.color) }
            Text("New here? Signing in creates your account.")
                .textStyle(.meta).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center).padding(.top, 2)
            Button("Pair with a QR code instead") { model.path.append(.scan) }
                .buttonStyle(.plain).font(Typography.rowTitle).foregroundStyle(Palette.accent.color).padding(.top, Space.s)
        }
        .padding(.horizontal, Space.l)
    }
}

/// The welcome's dither is drawn in light colours, so it only sits behind the sign-in in light.
private struct WelcomeDither: ViewModifier {
    let on: Bool

    @ViewBuilder func body(content: Content) -> some View {
        if on { content.ditherBackground(.welcome, height: 420) } else { content }
    }
}

private struct ProviderMark: View {
    let provider: CloudProvider

    init(_ provider: CloudProvider) {
        self.provider = provider
    }

    var body: some View {
        switch provider {
        case .apple: Image(systemName: "apple.logo").font(.system(size: 17, weight: .medium))
        case .google: Text("G").font(.system(size: 17, weight: .bold)).foregroundStyle(Color(red: 0.26, green: 0.52, blue: 0.96))
        case .github: Image(systemName: "cat.fill").font(.system(size: 16, weight: .medium))
        }
    }
}

enum Tailscale {
    static let appStore = URL(string: "https://apps.apple.com/app/tailscale/id1470499037")!
}
