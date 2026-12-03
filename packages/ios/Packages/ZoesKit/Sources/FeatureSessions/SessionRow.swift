import DesignSystem
import Domain
import Foundation
import Stores
import SwiftUI

/// Reads only its own session, so an agent's activity redraws only its row.
@MainActor
struct SessionRow: View {
    let session: SessionModel
    var meta: [MetaLine.Part] = []
    var look = false
    var nested = false
    @Environment(\.staleSince) private var stale
    @Environment(\.dynamicTypeSize) private var typeSize
    @ScaledMetric(relativeTo: .subheadline) private var titleScale: CGFloat = 1

    var body: some View {
        let s = session.summary
        let status = session.status
        // At accessibility sizes the status goes under the title, so the title keeps the row's width.
        let stacked = typeSize.isAccessibilitySize
        HStack(spacing: nested ? 10 : Space.m) {
            AgentTile(s.provider, running: status == .working && stale == nil)
            VStack(alignment: .leading, spacing: 2) {
                Text(SessionText.title(s))
                    .font(.system(size: (nested ? 14 : 15) * titleScale, weight: .medium))
                    .foregroundStyle(Palette.text.color)
                    .lineLimit(stacked ? 3 : 1)
                    .shimmer(status == .working && stale == nil)
                if !meta.isEmpty { MetaLine(meta) }
                if stacked { trailing(status, updatedAt: s.updatedAt) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if !stacked { trailing(status, updatedAt: s.updatedAt) }
        }
        .padding(.leading, nested ? 38 : Space.m)
        .padding(.trailing, Space.m)
        .padding(.vertical, stacked ? Space.s : 0)
        .frame(minHeight: nested ? 58 : (meta.isEmpty ? RowHeight.single : RowHeight.double) + 10)
        .opacity(stale == nil ? 1 : 0.55)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder
    private func trailing(_ status: Status, updatedAt: Int) -> some View {
        if look || status == .needsYou || status == .working {
            StatusTrailing(status)
        } else {
            Elapsed(updatedAt: updatedAt)
        }
    }
}

@MainActor
struct Elapsed: View {
    let updatedAt: Int

    var body: some View {
        TimelineView(.everyMinute) { context in
            Text(TimeText.ago(ms: updatedAt, now: Self.ms(context.date)))
        }
        .font(Typography.meta.monospacedDigit())
        .foregroundStyle(Palette.text2.color)
    }

    static func ms(_ date: Date) -> Int { Int(date.timeIntervalSince1970 * 1000) }
}
