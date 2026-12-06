import DesignSystem
import Domain
import SwiftUI
import Wire

@MainActor
struct BranchPicker: View {
    struct Pick: Hashable, Identifiable {
        /// Nil for "Default".
        let name: String?
        let detail: String?
        var id: String { name ?? "" }
    }

    let title: String
    let branches: BranchList?
    let error: String?
    let retry: () -> Void
    /// Offers "Default", which leaves the pick to pocketd.
    let allowDefault: Bool
    @Binding var selection: String?
    @State private var search = ""
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(spacing: 0) {
            header
            if branches != nil { SearchField("Branches", text: $search).padding(EdgeInsets(top: Space.xs, leading: Space.l, bottom: Space.s, trailing: Space.l)) }
            content
        }
        .background(Palette.surface.color.ignoresSafeArea())
        .hidesNavigationBar()
    }

    private var header: some View {
        VStack(spacing: 0) {
            Grabber().padding(.top, 6)
            HStack {
                Button { dismiss() } label: {
                    Icon.chevronLeft.image(size: 18).foregroundStyle(Palette.text.color).frame(minWidth: 56, minHeight: HitTarget.minimum, alignment: .leading)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Back")
                Text(title).font(Typography.headline).foregroundStyle(Palette.text.color).frame(maxWidth: .infinity)
                Color.clear.frame(width: 56, height: 1)
            }
            .padding(EdgeInsets(top: 6, leading: Space.l, bottom: 2, trailing: Space.l))
            .frame(minHeight: 56)
        }
    }

    @ViewBuilder
    private var content: some View {
        let picks = picks
        if branches == nil, let error {
            EmptyState("Couldn't load branches", figure: { Icon.offline.image(size: 28).foregroundStyle(Palette.text3.color) }, detail: error, actionTitle: "Try Again", action: retry)
                .frame(maxHeight: .infinity)
        } else if branches == nil {
            ProgressView().frame(maxHeight: .infinity)
        } else if picks.isEmpty {
            EmptyState("No matches", figure: { Icon.search.image(size: 28).foregroundStyle(Palette.text3.color) }, detail: "No branch matches \"\(search)\".")
                .frame(maxHeight: .infinity)
        } else {
            ScrollView {
                GroupCard(picks) { pick in
                    Button {
                        selection = pick.name
                        dismiss()
                    } label: {
                        row(pick)
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(selection == pick.name ? .isSelected : [])
                }
                .padding(.horizontal, Space.l)
                .padding(.bottom, Space.l)
            }
        }
    }

    private var picks: [Pick] {
        let listed = WorktreeName.listed(local: branches?.local.map(\.name) ?? [], remote: branches?.remote.map(\.name) ?? [], search: search)
        let found = listed.map { Pick(name: $0.name, detail: $0.local ? nil : "On origin") }
        return allowDefault && search.isEmpty ? [Pick(name: nil, detail: "The project’s usual base")] + found : found
    }

    private func row(_ pick: Pick) -> some View {
        let picked = selection == pick.name
        return HStack(spacing: Space.m) {
            if let name = pick.name {
                Icon.branch.image(size: 18).foregroundStyle(Palette.text2.color).frame(width: 20)
                Text(name).font(.system(size: 14, weight: .medium, design: .monospaced)).foregroundStyle(Palette.text.color).lineLimit(1)
                Spacer(minLength: Space.s)
                if let detail = pick.detail { Text(detail).font(Typography.meta).foregroundStyle(Palette.text3.color) }
            } else {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Default").font(Typography.rowTitle).foregroundStyle(Palette.text.color)
                    if let detail = pick.detail { Text(detail).font(Typography.meta).foregroundStyle(Palette.text2.color) }
                }
                Spacer(minLength: Space.s)
            }
            if picked { Image(systemName: "checkmark").font(.system(size: 14, weight: .semibold)).foregroundStyle(Palette.text.color) }
        }
        .padding(.horizontal, Space.m)
        .frame(minHeight: pick.name == nil ? RowHeight.double : RowHeight.single)
        .contentShape(Rectangle())
    }
}
