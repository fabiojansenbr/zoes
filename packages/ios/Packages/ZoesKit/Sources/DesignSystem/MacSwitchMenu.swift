import SwiftUI

@MainActor
public struct MacSwitchMenu: View {
    let macSwitch: MacSwitch

    public init(macSwitch: MacSwitch) {
        self.macSwitch = macSwitch
    }

    public var body: some View {
        ForEach(macSwitch.macs) { mac in
            Button { macSwitch.select(mac.id) } label: {
                Label {
                    Text(mac.name)
                    Text(mac.detail)
                } icon: {
                    (mac.current ? Icon.check : Icon.laptop).image(size: 17)
                }
            }
        }
        Divider()
        Button("Pair another machine", systemImage: Icon.plus.systemName, action: macSwitch.pair)
    }
}
