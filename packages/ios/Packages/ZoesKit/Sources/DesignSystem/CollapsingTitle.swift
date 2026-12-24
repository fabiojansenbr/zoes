import SwiftUI

extension View {
    /// Keeps `collapsed` true while a scroll view is scrolled past the large title at its top, for the bar to show it small.
    public func collapsesTitle(_ collapsed: Binding<Bool>, past height: CGFloat = 40) -> some View {
        modifier(CollapsesTitle(collapsed: collapsed, height: height))
    }
}

private struct CollapsesTitle: ViewModifier {
    @Binding var collapsed: Bool
    let height: CGFloat

    func body(content: Content) -> some View {
        if #available(macOS 15, *) {
            content.onScrollGeometryChange(for: Bool.self) { $0.contentOffset.y + $0.contentInsets.top > height } action: { _, now in collapsed = now }
        } else {
            content
        }
    }
}
