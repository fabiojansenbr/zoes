import DesignSystem
import Stores
import SwiftUI

/// What a Mac whose link ended for good shows instead of its screens: removed from the Mac, or a side to update.
@MainActor
public struct EndedView: View {
    let app: AppModel
    let host: HostModel
    @State private var pairing = false
    @State private var forgetting = false

    public init(app: AppModel, host: HostModel) {
        self.app = app
        self.host = host
    }

    public var body: some View {
        let reachability = host.reachability(at: .now)
        let copy = Self.copy(reachability, mac: host.name)
        let roomy = reachability == .revoked
        VStack(spacing: 0) {
            VStack(spacing: 0) {
                Mascot(.stuck, size: roomy ? 140 : 88).padding(.top, roomy ? -14 : -9)
                Text(copy.title)
                    .font(roomy ? .system(size: 22, weight: .semibold) : TextStyle.headline.font)
                    .foregroundStyle(Palette.text.color)
                    .padding(.top, roomy ? 24 : 14)
                    .accessibilityAddTraits(.isHeader)
                Text(copy.message)
                    .textStyle(roomy ? .body : .footnote)
                    .foregroundStyle(Palette.text2.color)
                    .frame(maxWidth: roomy ? 300 : nil)
                    .padding(.top, roomy ? Space.s : 6)
            }
            .multilineTextAlignment(.center)
            .padding(.horizontal, roomy ? 32 : 28)
            .fromScreenTop(roomy ? 170 : 40)
            Spacer(minLength: Space.l)
            actions(reachability)
                .padding(.horizontal, Space.l)
                .frame(maxWidth: 560)
                .fromScreenBottom(roomy ? 44 : 24)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .ditherBackground(.ended(fade: roomy ? 0.4 : 0.3), height: roomy ? 420 : 220)
        .screenBackground()
        .hidesNavigationBar()
        .sheet(isPresented: $pairing) {
            PairingView(app: app, knownHost: host.credentials.host, onPaired: { pairing = false })
        }
        .confirmationDialog("Forget \(host.name)?", isPresented: $forgetting, titleVisibility: .visible) {
            Button("Forget \(host.name)", role: .destructive) { app.forget(host.id) }
        } message: {
            Text(Self.forgetMessage)
        }
    }

    @ViewBuilder
    private func actions(_ reachability: Reachability) -> some View {
        VStack(spacing: Space.s) {
            switch reachability {
            case .revoked:
                Button("Pair again") { pairing = true }.buttonStyle(.action(.primary, fullWidth: true))
                Button("Forget this machine") { forgetting = true }.buttonStyle(.action(.destructive, fullWidth: true))
            case .updatePhone:
                Link("Open the App Store", destination: Self.appStore).buttonStyle(.action(.primary, fullWidth: true))
            default:
                Button("Try again") {
                    Haptics.tap()
                    app.restart(host.id)
                }
                .buttonStyle(.action(.primary, fullWidth: true))
            }
        }
    }

    struct Copy: Hashable {
        var title: String
        var message: String
    }

    static let forgetMessage = "This iPhone stops connecting to it. Pair again to bring it back."

    nonisolated static func copy(_ reachability: Reachability, mac: String) -> Copy {
        switch reachability {
        case .revoked:
            Copy(title: "Removed from \(mac)", message: "This iPhone was removed in Zoes on the machine. Pair again with a new code to come back.")
        case .updateMac:
            Copy(title: "Update Zoes on \(mac)", message: "The machine’s Zoes is older than this app. Update it on the machine, then try again.")
        case .updatePhone:
            Copy(title: "Update this app", message: "\(mac) runs a newer Zoes than this app speaks. Update it from the App Store.")
        default:
            Copy(title: "Disconnected from \(mac)", message: "Try connecting again.")
        }
    }

    static let appStore = URL(string: "itms-apps://")!
}
