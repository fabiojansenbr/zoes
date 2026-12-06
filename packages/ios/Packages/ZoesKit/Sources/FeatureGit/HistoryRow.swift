import DesignSystem
import DiffModel
import SwiftUI
import Wire

@MainActor
struct HistoryRow: View, Equatable {
    let commit: LogCommit
    let edges: GraphEdges
    let column: Int
    let color: LaneColor
    let lanes: Int
    let labels: [TipLabel]
    let now: Int

    static let height: CGFloat = 56

    var body: some View {
        HStack(spacing: Space.s) {
            GraphCell(edges: edges, column: column, color: color, lanes: lanes).frame(height: Self.height)
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(commit.subject).font(Typography.rowTitle).foregroundStyle(Palette.text.color).lineLimit(1)
                    ForEach(labels, id: \.self) { label in
                        Text(label.name)
                            .font(.system(size: 12, weight: .medium, design: .monospaced))
                            .foregroundStyle(Palette.text.color)
                            .lineLimit(1)
                            .padding(.horizontal, 6)
                            .frame(height: 18)
                            .background(Palette.fill.color, in: Capsule())
                            .layoutPriority(1)
                    }
                }
                MetaLine([.mono(GitText.short(commit.sha)), .text(commit.author), .text(GitText.age(commit.at, now: now))])
            }
            Spacer(minLength: 0)
        }
        .padding(.leading, Space.s)
        .padding(.trailing, Space.m)
        .frame(height: Self.height)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}
