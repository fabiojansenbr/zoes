import SwiftUI

@MainActor
public struct SheetHeader: View {
    let title: String
    let cancelTitle: String
    let actionTitle: String?
    let actionEnabled: Bool
    let cancel: () -> Void
    let action: (() -> Void)?

    public init(
        _ title: String, cancelTitle: String = "Cancel", actionTitle: String? = nil, actionEnabled: Bool = true, cancel: @escaping () -> Void,
        action: (() -> Void)? = nil
    ) {
        self.title = title
        self.cancelTitle = cancelTitle
        self.actionTitle = actionTitle
        self.actionEnabled = actionEnabled
        self.cancel = cancel
        self.action = action
    }

    public var body: some View {
        VStack(spacing: 0) {
            Grabber().padding(.top, 6)
            HStack(spacing: Space.s) {
                Button(cancelTitle, action: cancel)
                    .font(Typography.footnote)
                    .foregroundStyle(Palette.text.color)
                    .frame(minWidth: 56, minHeight: HitTarget.minimum, alignment: .leading)
                Text(title).font(Typography.headline).foregroundStyle(Palette.text.color).lineLimit(1).frame(maxWidth: .infinity)
                Group {
                    if let actionTitle, let action {
                        Button(actionTitle, action: action)
                            .font(.system(size: 17, weight: .semibold))
                            .foregroundStyle((actionEnabled ? Palette.text : Palette.text3).color)
                            .disabled(!actionEnabled)
                    }
                }
                .frame(minWidth: 56, minHeight: HitTarget.minimum, alignment: .trailing)
            }
            .buttonStyle(.plain)
            .padding(EdgeInsets(top: 6, leading: Space.l, bottom: 2, trailing: Space.l))
            .frame(minHeight: 56)
        }
    }
}

@MainActor
public struct Grabber: View {
    public init() {}

    public var body: some View {
        Capsule(style: .circular).fill(Palette.line2.color).frame(width: 36, height: 5).accessibilityHidden(true)
    }
}
