import DesignSystem
import Domain
import SwiftUI

/// Opens `route` in the other column on iPad, else on this stack. A `Button` because a `List` gives a link the whole row,
/// and a tap beside Approve would open the chat.
@MainActor
struct RouteButton<Content: View>: View {
    let route: Route
    let open: ((Route) -> Void)?
    @ViewBuilder let content: Content
    @Environment(\.showInDetail) private var showInDetail

    var body: some View {
        Button {
            if let showInDetail { showInDetail(route) } else { open?(route) }
        } label: {
            content
        }
        .buttonStyle(FlatRowStyle())
    }
}

private struct FlatRowStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(configuration.isPressed ? Palette.fill.color : .clear)
            .contentShape(Rectangle())
    }
}

/// A row, not a `Section` header: a plain `List` pins those over the background's pattern.
@MainActor
struct FlatHeader: View {
    let title: String
    let count: Int
    @ScaledMetric(relativeTo: .title3) private var titleSize: CGFloat = 20
    @ScaledMetric(relativeTo: .subheadline) private var countSize: CGFloat = 15

    init(_ title: String, count: Int) {
        self.title = title
        self.count = count
    }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 7) {
            Text(title).font(.system(size: titleSize, weight: .semibold)).foregroundStyle(Palette.text.color)
            Text("\(count)").font(.system(size: countSize).monospacedDigit()).foregroundStyle(Palette.text3.color)
        }
        .padding(.horizontal, FlatRow.margin)
        .padding(.top, 26)
        .padding(.bottom, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
        .bareRow()
    }
}

extension View {
    /// A `List` row with nothing of the system's drawn around it.
    func bareRow() -> some View {
        listRowInsets(EdgeInsets()).listRowSeparator(.hidden).listRowBackground(Color.clear)
    }

    func flatRow(first: Bool) -> some View {
        overlay(alignment: .top) { if !first { RowSeparator(inset: FlatRow.textInset) } }.bareRow()
    }

    func flatList() -> some View {
        listStyle(.plain).scrollContentBackground(.hidden).environment(\.defaultMinListRowHeight, 0)
    }
}
