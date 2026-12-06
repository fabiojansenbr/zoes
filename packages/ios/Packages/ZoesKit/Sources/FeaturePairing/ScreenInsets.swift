import SwiftUI

extension View {
    /// `y` from the screen's top as the design draws it, less the status bar the device already reserves.
    func fromScreenTop(_ y: CGFloat) -> some View {
        modifier(FromScreenEdge(edge: .top, distance: y))
    }

    /// Less the home indicator's room.
    func fromScreenBottom(_ y: CGFloat) -> some View {
        modifier(FromScreenEdge(edge: .bottom, distance: y))
    }
}

private struct FromScreenEdge: ViewModifier {
    let edge: Edge.Set
    let distance: CGFloat
    @State private var inset: CGFloat = 0

    func body(content: Content) -> some View {
        content
            .padding(edge, max(0, distance - inset))
            .background {
                // Never shrinks: in a sheet the padding moves this off the edge, which reads 0 and grew the padding back, forever.
                Color.clear.ignoresSafeArea(edges: edge)
                    .onGeometryChange(for: CGFloat.self) { edge == .top ? $0.safeAreaInsets.top : $0.safeAreaInsets.bottom } action: {
                        inset = max(inset, $0)
                    }
            }
    }
}
