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
        Point(icon: .bell, title: "Know when a session needs you"), Point(icon: .remote, title: "Reach each machine on your network"),
    ]

    var body: some View {
        GeometryReader { screen in
            ScrollView {
                welcome(height: screen.size.height)
                    .padding(.top, screen.size.height < 660 ? Space.xl : max(0, 110 - screen.safeAreaInsets.top))
                    .padding(.bottom, max(0, 34 - screen.safeAreaInsets.bottom))
                    .frame(maxWidth: 560)
                    .frame(maxWidth: .infinity, minHeight: screen.size.height)
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .modifier(WelcomeDither(on: cloud == nil || scheme == .light))
        .screenBackground()
        #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
        #endif
    }

    private func welcome(height: CGFloat) -> some View {
        VStack(spacing: 0) {
            VStack(spacing: 0) {
                Mascot(.waiting, size: min(120, height / 7))
                Text("Zoes").textStyle(.largeTitle).foregroundStyle(Palette.text.color).padding(.top, Space.s)
                Text("Watch and drive the coding agents on your \(cloud == nil ? "machine" : "machines")")
                    .textStyle(.body).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true).frame(maxWidth: 290).padding(.top, Space.s)
            }
            .padding(.horizontal, 32)
            GroupCard(cloud == nil ? Self.points : Self.cloudPoints, separatorInset: 52) { point in
                HStack(spacing: Space.m) {
                    RowIcon(point.icon)
                    Text(point.title).font(Typography.rowTitle).foregroundStyle(Palette.text.color).fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, Space.m).padding(.vertical, Space.s).frame(minHeight: RowHeight.single)
            }
            .padding(.horizontal, Space.l)
            .padding(.top, Space.l)
            Spacer(minLength: Space.l).frame(maxHeight: 100)
            Group { if let cloud { signIn(cloud) } else { actions } }
                .buttonBorderShape(.roundedRectangle(radius: Radius.card))
                .controlSize(.large)
                .tint(Palette.text.color)
        }
    }

    private var actions: some View {
        VStack(spacing: Space.s) {
            Text("On your machine, open Zoes → Settings → Phone → Pair a phone.")
                .textStyle(.meta).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true).padding(.bottom, 6)
            Button {
                Haptics.tap()
                model.path.append(.scan)
            } label: {
                Label { Text("Scan pairing code") } icon: { Icon.qr.image(size: 18) }
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            Button { model.path.append(.enter) } label: {
                Label { Text("Enter code instead") } icon: { Icon.keyboard.image(size: 18) }
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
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
                            try await web.authenticate(using: $0, callbackURLScheme: cloud.callbackScheme)
                        }
                    }
                } label: {
                    Label { Text("Continue with \(provider.title)") } icon: { BrandLogo(provider.rawValue) }
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                .disabled(cloud.state == .signingIn)
            }
            if let failure = cloud.failure { Text(failure).textStyle(.meta).foregroundStyle(Palette.red.color) }
            Text("New here? Signing in creates your account.")
                .textStyle(.meta).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center).padding(.top, 2)
            Button { model.path.append(.scan) } label: {
                Text("Pair with a QR code instead").font(Typography.rowTitle).foregroundStyle(Palette.accent.color).hitTarget()
            }
            .buttonStyle(.plain)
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

enum Tailscale {
    static let appStore = URL(string: "https://apps.apple.com/app/tailscale/id1470499037")!
}
