import AuthenticationServices
import Client
import DesignSystem
import Stores
import SwiftUI

/// Zoes Cloud in Settings: the providers to sign in with, or the account's machines and Sign out.
@MainActor
struct CloudSection: View {
    let account: CloudAccount
    @State private var signingOut = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader("Zoes Cloud")
            if account.state == .signedIn { signedIn } else { CloudSignIn(account: account) }
            if let failure = account.failure {
                Text(failure).font(Typography.meta).foregroundStyle(Palette.text2.color).padding(.top, Space.s).padding(.horizontal, Space.m)
            }
        }
        .confirmationDialog("Sign out of Zoes Cloud?", isPresented: $signingOut, titleVisibility: .visible) {
            Button("Sign Out", role: .destructive) { Task { await account.signOut() } }
        } message: {
            Text("This iPhone stops reaching the account's Macs. Macs paired by QR code stay.")
        }
    }

    private enum Row: Identifiable {
        case machine(CloudMachine)
        case signOut

        var id: String {
            switch self {
            case .machine(let machine): machine.hostId
            case .signOut: "sign-out"
            }
        }
    }

    private var signedIn: some View {
        GroupCard(account.machines.map(Row.machine) + [.signOut]) { row in
            switch row {
            case .machine(let machine):
                GroupRow(machine.name, leading: { MacTile() }, meta: {
                    Text(machine.addresses.isEmpty ? "No address yet" : "Direct, pinned to its key")
                        .font(Typography.meta).foregroundStyle(Palette.text2.color)
                }, trailing: { EmptyView() })
            case .signOut:
                Button {
                    signingOut = true
                } label: {
                    Text("Sign Out").font(Typography.rowTitle).foregroundStyle(Palette.red.color)
                        .padding(.horizontal, Space.m).frame(maxWidth: .infinity, minHeight: RowHeight.single, alignment: .leading)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
    }
}

/// GitHub, Google and Apple, each opening the `api`'s sign-in in a browser session that returns to `zoes://auth`.
@MainActor
public struct CloudSignIn: View {
    let account: CloudAccount
    @Environment(\.webAuthenticationSession) private var web

    public init(account: CloudAccount) {
        self.account = account
    }

    public var body: some View {
        VStack(spacing: Space.s) {
            ForEach(CloudProvider.allCases, id: \.self) { provider in
                Button {
                    Haptics.tap()
                    Task { await signIn(provider) }
                } label: {
                    Text("Continue with \(provider.title)")
                }
                .buttonStyle(.action(.secondary, fullWidth: true))
                .disabled(account.state == .signingIn)
            }
        }
    }

    private func signIn(_ provider: CloudProvider) async {
        let url = account.begin(provider, deviceName: Self.deviceName)
        do {
            let callback = try await web.authenticate(using: url, callbackURLScheme: CloudAPI.callbackScheme)
            await account.finish(callback)
        } catch {
            account.cancelled()
        }
    }

    static var deviceName: String {
        #if os(iOS)
            UIDevice.current.name
        #else
            Host.current().localizedName ?? "Mac"
        #endif
    }
}
