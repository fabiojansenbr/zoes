import SwiftUI

@MainActor
public struct TopBarTitle<Detail: View>: View {
    let title: String
    let detail: Detail

    public init(_ title: String, @ViewBuilder detail: () -> Detail) {
        self.title = title
        self.detail = detail()
    }

    public var body: some View {
        VStack(spacing: Space.xxs) {
            Text(title)
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(Palette.text.color)
                .lineLimit(1)
                .truncationMode(.middle)
                .accessibilityAddTraits(.isHeader)
            detail.font(Typography.meta).foregroundStyle(Palette.text2.color).lineLimit(1)
        }
    }
}

extension TopBarTitle where Detail == EmptyView {
    public init(_ title: String) {
        self.init(title, detail: { EmptyView() })
    }
}

extension View {
    public func inlineTitle(_ title: String) -> some View {
        navigationTitle(title)
            #if os(iOS)
                .navigationBarTitleDisplayMode(.inline)
            #endif
    }

    @ViewBuilder
    public func inlineTitle(_ title: String, subtitle: String) -> some View {
        let titled = inlineTitle(title)
        if #available(iOS 26, *) {
            titled.navigationSubtitle(subtitle)
        } else {
            titled.toolbar {
                ToolbarItem(placement: .principal) {
                    TopBarTitle(title) { if !subtitle.isEmpty { Text(subtitle).truncationMode(.middle) } }
                }
            }
        }
    }
}
