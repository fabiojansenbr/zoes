import DesignSystem
import Domain
import Stores
import SwiftUI

@MainActor
struct HomeHeader: View {
    let host: HostModel
    @State private var showsMacs = false
    @Environment(\.macSwitch) private var macSwitch
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            if let macSwitch {
                Button {
                    Haptics.tap()
                    showsMacs.toggle()
                } label: {
                    title
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Machine: \(host.name)")
                .accessibilityValue(macSwitch.othersWaiting ? "Another machine has sessions up next" : "")
                .popover(isPresented: $showsMacs, arrowEdge: .top) {
                    // A row's press switches Macs or pushes, and the card goes with it.
                    MacSwitcherCard(macSwitch)
                        .simultaneousGesture(TapGesture().onEnded { showsMacs = false })
                        .presentationCompactAdaptation(.popover)
                }
            } else {
                title
            }
            TimelineView(.explicit(host.reachabilityMarks)) { _ in
                let reachability = host.reachability(at: .now)
                HStack(spacing: 6) {
                    Dot(Self.dot(reachability), size: 6)
                    Text(Self.status(reachability, sessions: host.sessions.sessions.count)).textStyle(.meta).foregroundStyle(Palette.text2.color).lineLimit(lines)
                }
            }
        }
    }

    private var title: some View {
        HStack(spacing: 6) {
            Text(host.name).textStyle(.largeTitle).foregroundStyle(Palette.text.color).lineLimit(lines).minimumScaleFactor(0.7)
            if macSwitch?.othersWaiting == true { Dot(Dot.unread, size: 7) }
            if macSwitch != nil {
                Image(systemName: showsMacs ? "chevron.up" : "chevron.down").font(.system(size: 15, weight: .semibold)).foregroundStyle(Palette.text2.color).padding(.top, 4)
            }
        }
    }

    private var lines: Int { typeSize.isAccessibilitySize ? 3 : 1 }

    static func dot(_ reachability: Reachability) -> Token {
        switch reachability {
        case .online: Dot.online
        case .connecting, .reconnecting: Dot.reconnecting
        default: Dot.offline
        }
    }

    nonisolated static func status(_ reachability: Reachability, sessions: Int) -> String {
        let link = reachability == .online ? "Connected over Tailscale" : reachability.label
        return "\(link) · \(sessions) session\(sessions == 1 ? "" : "s")"
    }
}
