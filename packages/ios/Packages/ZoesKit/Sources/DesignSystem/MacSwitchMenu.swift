import SwiftUI

@MainActor
public struct MacSwitchMenu: View {
    let macSwitch: MacSwitch

    public init(macSwitch: MacSwitch) {
        self.macSwitch = macSwitch
    }

    public var body: some View {
        ForEach(macSwitch.macs) { mac in
            MenuChoice(mac.name, detail: mac.detail, icon: Icon.laptop.image(size: 17), picked: mac.current) { macSwitch.select(mac.id) }
        }
        Divider()
        Button("Pair another machine", systemImage: Icon.plus.systemName, action: macSwitch.pair)
    }
}
