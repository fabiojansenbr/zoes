import AuthenticationServices
import Client
import DesignSystem
import Stores
import SwiftUI

/// Zoes Cloud, then the machines on the account.
@MainActor
struct CloudSection: View {
    let app: AppModel
    let account: CloudAccount
    @State private var signingOut = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xl) {
            VStack(alignment: .leading, spacing: 0) {
                SectionHeader("Zoes Cloud")
                if account.state == .signedIn { accountRow } else { CloudSignIn(account: account) }
                if let failure = account.failure {
                    Text(failure).font(Typography.meta).foregroundStyle(Palette.text2.color).padding(.top, Space.s).padding(.horizontal, Space.m)
                }
            }
            if account.state == .signedIn { machines }
        }
        .cloudSignOut($signingOut, account: account)
    }

    private var accountRow: some View {
        let profile = account.profile
        return Button {
            signingOut = true
        } label: {
            GroupRow(profile.map { "@\($0.login)" } ?? "Zoes Cloud", leading: { Avatar(initials: profile?.initials ?? "") }, meta: {
                Text(profile.map { "Signed in with \($0.providerTitle)" } ?? "Signed in").font(Typography.meta).foregroundStyle(Palette.text2.color)
            }, trailing: { EmptyView() })
        }
        .buttonStyle(.plain)
        .disabled(account.signingOut)
        .clipShape(RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
        .cardBackground()
    }

    private var machines: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader("Machines on your account") {
                HStack(spacing: Space.s) {
                    Text("Zoes relay · \(account.relay.used) of \(account.relay.limit)").font(Typography.meta)
                    RelayMeter(usage: account.relay)
                }
            }
            if !account.machines.isEmpty {
                GroupCard(account.machines) { machine in
                    NavigationLink { CloudMachineView(app: app, account: account, hostId: machine.hostId) } label: {
                        GroupRow(machine.name, leading: { MacTile() }, meta: { StatusLine(status: app.status(of: machine)) }, trailing: { RowChevron() })
                            .accessibilityElement(children: .combine)
                    }
                    .buttonStyle(.plain)
                }
            }
            Text("Phones don't use a slot. Add a machine from Zoes on your Mac, or run \(Text("pocketd login").font(.system(size: 12, design: .monospaced))) on it.")
                .font(Typography.meta).foregroundStyle(Palette.text2.color).padding(.top, Space.s).padding(.horizontal, Space.xs)
        }
    }
}

extension View {
    func cloudSignOut(_ isPresented: Binding<Bool>, account: CloudAccount) -> some View {
        confirmationDialog("Sign out of Zoes Cloud?", isPresented: isPresented, titleVisibility: .visible) {
            Button("Sign out of Zoes Cloud", role: .destructive) { Task { await account.signOut() } }
        } message: {
            Text("This iPhone stops reaching the account's machines. Macs paired by QR code stay.")
        }
    }
}

struct StatusLine: View {
    let status: CloudMachineStatus

    var body: some View {
        HStack(spacing: 6) {
            LinkDot(status.tone == .connected ? .up : status.tone == .idle ? .off : .trying)
            Text(status.text).font(Typography.meta).foregroundStyle(Palette.text2.color).lineLimit(1)
        }
    }
}

private struct Avatar: View {
    let initials: String

    var body: some View {
        Text(initials).font(.system(size: 11, weight: .semibold)).foregroundStyle(Palette.accent.color)
            .frame(width: 28, height: 28)
            .background(Palette.accentBackground.color, in: Circle())
    }
}

struct RelayMeter: View {
    let usage: RelayUsage

    var body: some View {
        HStack(spacing: 3) {
            ForEach(0..<usage.limit, id: \.self) { slot in
                Capsule().fill((slot < usage.used ? Palette.text2 : Palette.line2).color).frame(width: 14, height: 4)
            }
        }
        .accessibilityHidden(true)
    }
}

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
                    Task {
                        await account.signIn(provider, deviceName: Self.deviceName) {
                            try await web.authenticate(using: $0, callbackURLScheme: CloudAPI.callbackScheme)
                        }
                    }
                } label: {
                    Label { Text("Continue with \(provider.title)") } icon: { BrandLogo(provider.rawValue) }
                }
                .buttonStyle(.action(.secondary, fullWidth: true))
                .disabled(account.state == .signingIn)
            }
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
