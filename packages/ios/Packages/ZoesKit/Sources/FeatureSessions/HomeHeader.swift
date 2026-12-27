import DesignSystem
import Stores
import SwiftUI

/// The machine and Settings, over Home and over what takes its place on an iPhone.
@MainActor
public struct HomeBar: View {
    let host: HostModel?
    let settings: (() -> Void)?

    public init(host: HostModel?, settings: (() -> Void)?) {
        self.host = host
        self.settings = settings
    }

    public var body: some View {
        HStack(spacing: Space.s) {
            if let host { HomeHeader(host: host) }
            Spacer(minLength: Space.s)
            if let settings { CircleButton(.gear, label: "Settings", large: true, action: settings) }
        }
        .padding(.horizontal, Space.l)
        .frame(minHeight: 56)
    }
}

@MainActor
struct HomeHeader: View {
    let host: HostModel
    @Environment(\.macSwitch) private var macSwitch

    var body: some View {
        if let macSwitch {
            Menu { MacSwitchMenu(macSwitch: macSwitch) } label: { label }
                .opensMenu()
                .accessibilityLabel(macSwitch.allMachines ? "All machines" : "Machine: \(host.name)")
                .accessibilityValue(macSwitch.allMachines ? "" : host.reachability(at: .now).label + (macSwitch.othersWaiting ? ", another machine has sessions up next" : ""))
        } else {
            label.accessibilityElement(children: .combine)
        }
    }

    private var label: some View {
        HStack(spacing: Space.s) {
            if macSwitch?.allMachines == true {
                Icon.machines.image(size: 20).foregroundStyle(Palette.text.color)
            } else {
                TimelineView(.explicit(host.reachabilityMarks)) { _ in
                    Icon.laptop.image(size: 20).font(.system(size: 17)).foregroundStyle(Palette.text.color)
                        .overlay(alignment: .bottomTrailing) {
                            Dot(Self.dot(host.reachability(at: .now)), size: 7)
                                .overlay(Circle().strokeBorder(Palette.bg.color, lineWidth: 2).padding(-2))
                                .offset(x: 3, y: 1)
                        }
                }
            }
            Text(macSwitch?.allMachines == true ? "All machines" : host.name)
                .font(.system(size: 16, weight: .semibold)).foregroundStyle(Palette.text.color).lineLimit(1)
            if macSwitch?.othersWaiting == true { Dot(Dot.unread, size: 7) }
            if macSwitch != nil {
                Image(systemName: "chevron.down").font(.system(size: 11, weight: .semibold)).foregroundStyle(Palette.text2.color)
            }
        }
        .padding(.leading, Space.m)
        .padding(.trailing, 14)
        .frame(minHeight: HitTarget.minimum)
        .glass(in: Capsule(), interactive: macSwitch != nil)
        .contentShape(Capsule())
    }

    static func dot(_ reachability: Reachability) -> Token {
        switch reachability {
        case .online: Dot.online
        case .connecting, .reconnecting: Dot.reconnecting
        default: Dot.offline
        }
    }
}
