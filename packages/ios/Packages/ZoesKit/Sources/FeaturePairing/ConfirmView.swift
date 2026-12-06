import Client
import DesignSystem
import SwiftUI

/// "Pair with <Mac>?": what the phone will be able to do, the attempt, and why it failed.
@MainActor
struct ConfirmView: View {
    let model: PairingModel
    let link: PairingLink

    private struct Point: Identifiable {
        let icon: Icon
        let title: String
        let detail: String
        var id: String { title }
    }

    private static let points = [
        Point(icon: .eye, title: "See sessions", detail: "Chats, changes and files on this machine."),
        Point(icon: .hand, title: "Drive them", detail: "Send prompts, answer permissions and start new sessions."),
        Point(icon: .shieldCheck, title: "Remove it any time", detail: "On the machine, in Zoes → Settings → Phone."),
    ]

    var body: some View {
        VStack(spacing: 0) {
            PairingBar(.chevronLeft, label: "Back") { model.path = [] }.fromScreenTop(54)
            ScrollView {
                VStack(spacing: 0) {
                    LaptopOutline(size: 48).foregroundStyle(Palette.text.color)
                        .frame(width: 88, height: 88)
                        .cardBackground(radius: 24)
                        .accessibilityHidden(true)
                    Text("Pair with \(link.name)?")
                        .font(.system(size: 26, weight: .semibold)).foregroundStyle(Palette.text.color)
                        .multilineTextAlignment(.center).padding(.top, 20)
                        .accessibilityAddTraits(.isHeader)
                    Text(link.host).font(.system(size: 13, weight: .medium, design: .monospaced)).foregroundStyle(Palette.text2.color)
                        .textSelection(.enabled).padding(.top, 6)
                    GroupCard(Self.points) { point in
                        HStack(spacing: Space.m) {
                            RowIcon(point.icon)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(point.title).font(Typography.rowTitle).foregroundStyle(Palette.text.color)
                                Text(point.detail).textStyle(.meta).foregroundStyle(Palette.text2.color).fixedSize(horizontal: false, vertical: true)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .padding(.horizontal, Space.m)
                        .padding(.vertical, Space.s)
                    }
                    .padding(.top, 28)
                    if case .failed(let failure) = model.phase {
                        FailureCard(copy: failure.copy(mac: link.name))
                            .padding(.top, Space.l)
                            .transition(.opacity.combined(with: .move(edge: .bottom)))
                    }
                }
                .padding(.horizontal, Space.l)
                .padding(.top, 20)
                .frame(maxWidth: 560)
                .frame(maxWidth: .infinity)
            }
            ProgressButton(Self.phase(model.phase)) { Task { await model.pair(link) } }
                .padding(.horizontal, Space.l)
                .frame(maxWidth: 560)
                .fromScreenBottom(44)
        }
        .animation(.snappy, value: model.phase)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .ditherBackground(.confirm, height: 300)
        .screenBackground()
        .hidesNavigationBar()
    }

    nonisolated static func phase(_ phase: PairingModel.Phase) -> ProgressButton.Phase {
        switch phase {
        case .idle: .ready("Pair")
        case .pairing: .waiting
        case .paired: .done("Paired")
        case .failed: .failed("Try again")
        }
    }
}

/// Why pairing failed and what to try, with Tailscale's App Store page when the Mac can't be reached.
@MainActor
struct FailureCard: View {
    let copy: PairingFailure.Copy

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s) {
            Label(copy.title, systemImage: "exclamationmark.triangle.fill")
                .textStyle(.headline)
                .foregroundStyle(Palette.red.color)
            Text(copy.message).textStyle(.body).foregroundStyle(Palette.text.color).fixedSize(horizontal: false, vertical: true)
            if copy.suggestsTailscale {
                Link(destination: Tailscale.appStore) {
                    Label("Tailscale in the App Store", systemImage: "arrow.up.forward.app")
                }
                .textStyle(.body)
                .foregroundStyle(Palette.accent.color)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(Space.l)
        .background(Palette.redBackground.color, in: RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
        .accessibilityElement(children: .combine)
    }
}
