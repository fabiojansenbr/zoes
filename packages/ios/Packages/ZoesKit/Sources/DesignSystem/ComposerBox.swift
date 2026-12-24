import SwiftUI

/// The composer a chat and a new session share: what's attached, then +, the editor and its action on one line that grows upward.
@MainActor
public struct ComposerBox<Plus: View, Attached: View, Editor: View, Trailing: View>: View {
    let plusLabel: String
    let plusEnabled: Bool
    let plus: Plus
    let attached: Attached
    let editor: Editor
    let trailing: Trailing

    public init(
        plusLabel: String, plusEnabled: Bool = true, @ViewBuilder plus: () -> Plus, @ViewBuilder attached: () -> Attached,
        @ViewBuilder editor: () -> Editor, @ViewBuilder trailing: () -> Trailing
    ) {
        self.plusLabel = plusLabel
        self.plusEnabled = plusEnabled
        self.plus = plus()
        self.attached = attached()
        self.editor = editor()
        self.trailing = trailing()
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            attached
            HStack(alignment: .bottom, spacing: 0) {
                Menu { plus } label: {
                    Icon.plus.image(size: 20).font(.system(size: 19, weight: .regular)).foregroundStyle(Palette.text2.color)
                        .hitTarget()
                }
                .opensMenu()
                .disabled(!plusEnabled)
                .accessibilityLabel(plusLabel)
                editor
                    .padding(.vertical, 11)
                    .frame(maxWidth: .infinity, minHeight: HitTarget.minimum, alignment: .topLeading)
                    // Else a short screen squeezes the editor, and it spills over the buttons.
                    .fixedSize(horizontal: false, vertical: true)
                trailing.frame(minWidth: HitTarget.minimum, minHeight: HitTarget.minimum)
            }
            .padding(Space.xs)
        }
        .composerCard()
    }
}

extension View {
    public func composerCard() -> some View {
        let shape = RoundedRectangle(cornerRadius: Radius.composer, style: .continuous)
        return glass(in: shape)
            .floatingShadow()
    }
}

/// Dips under a finger; a plain button gives no sign it was pressed.
public struct PressableButtonStyle: ButtonStyle {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init() {}

    public func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed && !reduceMotion ? 0.94 : 1)
            .opacity(configuration.isPressed ? 0.7 : 1)
            .animation(.easeOut(duration: 0.15), value: configuration.isPressed)
    }
}

extension ButtonStyle where Self == PressableButtonStyle {
    public static var pressable: PressableButtonStyle { PressableButtonStyle() }
}
