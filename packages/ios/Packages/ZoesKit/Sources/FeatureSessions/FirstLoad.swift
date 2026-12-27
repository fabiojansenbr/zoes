import DesignSystem
import Foundation
import Stores
import SwiftUI

/// In place of a Mac's list until it can show: a spinner, then why the Mac can't be reached, with Retry. Draws nothing
/// once the link ended for good.
@MainActor
struct FirstLoad: View {
    let host: HostModel
    /// Shows what the Mac last sent; nil when it has sent nothing.
    var showSaved: (() -> Void)?

    var body: some View {
        let retrying = host.retrying
        TimelineView(.explicit(host.reachabilityMarks)) { _ in
            let reachability = host.reachability(at: .now)
            if retrying {
                screen(
                    "Reconnecting…", mood: .waiting, detail: "Trying to reach \(host.name) over Tailscale.") {
                        Button("Cancel") {
                            Haptics.tap()
                            host.cancelRetry()
                        }
                        .buttonStyle(.action(.secondary, size: .large))
                    }
            } else if Self.waits(reachability) {
                ProgressView("Connecting to \(host.name)…").foregroundStyle(Palette.text2.color).frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if !reachability.isFinal {
                screen(
                    "No connection", mood: .stuck, detail: "Make sure \(host.name) is awake and connected to Tailscale.") {
                        Button("Retry connection") {
                            Haptics.tap()
                            host.retry()
                        }
                        .buttonStyle(.action(.primary, size: .large))
                        if let showSaved {
                            Button("View saved sessions", action: showSaved)
                                .buttonStyle(.action(.link, size: .large))
                        }
                    }
            }
        }
    }

    private func screen(_ title: String, mood: Mascot.Mood, detail: String, @ViewBuilder actions: () -> some View) -> some View {
        VStack(spacing: 0) {
            Mascot(mood, size: 112).padding(.bottom, Space.xl)
            Text(title).font(.system(size: 26, weight: .bold)).foregroundStyle(Palette.text.color)
            Text(detail).font(Typography.body).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center).padding(.top, Space.s)
            VStack(spacing: Space.xs) { actions() }.padding(.top, 28)
        }
        .frame(maxWidth: 300)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding(.horizontal, Space.xl)
    }

    nonisolated static func waits(_ reachability: Reachability) -> Bool {
        switch reachability {
        case .online, .connecting, .reconnecting: true
        default: false
        }
    }
}
