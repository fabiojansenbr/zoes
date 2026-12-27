import SwiftUI

@MainActor
public struct ChoiceMenu<Content: View>: View {
    let icon: Icon
    let label: String
    let content: Content

    public init(icon: Icon, label: String, @ViewBuilder content: () -> Content) {
        self.icon = icon
        self.label = label
        self.content = content()
    }

    public var body: some View {
        Menu { content } label: {
            icon.image(size: 18)
                .font(.system(size: icon == .more ? 15 : 16, weight: .medium))
                .foregroundStyle(Palette.text.color)
                .frame(width: 36, height: 36)
                .glass(in: Circle(), interactive: true)
                .padding(4)
                .contentShape(Circle())
                .padding(-4)
        }
        .opensMenu()
        .accessibilityLabel(label)
    }
}
