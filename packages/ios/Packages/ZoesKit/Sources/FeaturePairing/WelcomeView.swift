import DesignSystem
import SwiftUI

@MainActor
struct WelcomeView: View {
    let model: PairingModel
    var signIn: (@MainActor () -> Void)?

    private struct Point: Identifiable {
        let icon: Icon
        let title: String
        var id: String { title }
    }

    private static let points = [Point(icon: .bell, title: "Know when a session needs you"), Point(icon: .lock, title: "Private link over Tailscale")]

    var body: some View {
        VStack(spacing: 0) {
            VStack(spacing: 0) {
                Mascot(.waiting, size: 120).padding(.top, -12)
                Text("Zoes").textStyle(.largeTitle).foregroundStyle(Palette.text.color).padding(.top, 18)
                Text("Watch and drive the coding agents on your Mac, from your iPhone")
                    .textStyle(.body).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center).frame(maxWidth: 290).padding(.top, Space.s)
            }
            .padding(.horizontal, 32)
            .fromScreenTop(110)
            GroupCard(Self.points, separatorInset: 52) { point in
                GroupRow(point.title, leading: { RowIcon(point.icon) }, trailing: { EmptyView() })
            }
            .padding(.horizontal, Space.l)
            .padding(.top, 28)
            Spacer(minLength: Space.l)
            actions.fromScreenBottom(34)
        }
        .frame(maxWidth: 560)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .ditherBackground(.welcome, height: 420)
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
            if let signIn {
                Button("Sign in to Zoes Cloud") { signIn() }
                    .font(Typography.meta).foregroundStyle(Palette.accent.color).padding(.top, 6)
            }
            GetTailscale()
                .padding(.top, 6)
        }
        .padding(.horizontal, Space.l)
    }
}

enum Tailscale {
    static let appStore = URL(string: "https://apps.apple.com/app/tailscale/id1470499037")!
}
