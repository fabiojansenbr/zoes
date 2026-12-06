import DesignSystem
import SwiftUI

@MainActor
struct GitTitle: View {
    let title: String
    let branch: String?

    init(_ title: String, branch: String?) {
        self.title = title
        self.branch = branch
    }

    var body: some View {
        VStack(spacing: 2) {
            Text(title).font(TextStyle.rowTitle.weight(.semibold).font).foregroundStyle(Palette.text.color).lineLimit(1)
            if let branch {
                HStack(spacing: 5) {
                    Icon.branch.image(size: 12)
                    Text(branch).font(.system(size: 12, weight: .regular, design: .monospaced)).lineLimit(1).truncationMode(.middle)
                }
                .foregroundStyle(Palette.text2.color)
            }
        }
        .accessibilityElement(children: .combine)
    }
}
