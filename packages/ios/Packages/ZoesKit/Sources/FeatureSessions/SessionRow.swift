import DesignSystem
import Domain
import Foundation
import Stores
import SwiftUI

/// Reads only its own session, so an agent's activity redraws only its row.
@MainActor
struct SessionRow: View {
    let session: SessionModel
    let line: SessionLine
    let git: GitStore
    var machine: String?
    @Environment(\.staleSince) private var stale
    @Environment(\.dynamicTypeSize) private var typeSize
    @ScaledMetric(relativeTo: .body) private var titleSize: CGFloat = 17

    var body: some View {
        let s = session.summary
        let status = session.status
        // At accessibility sizes the time goes under the title, so the title keeps the row's width.
        let stacked = typeSize.isAccessibilitySize
        HStack(spacing: FlatRow.gap) {
            AgentTile(s.provider, size: FlatRow.tile)
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: Space.s) {
                    Text(SessionText.title(s))
                        .font(.system(size: titleSize, weight: .semibold))
                        .foregroundStyle(Palette.text.color)
                        .lineLimit(stacked ? 3 : 1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if !stacked { Elapsed(updatedAt: s.updatedAt) }
                }
                if stacked {
                    if !line.isEmpty { SessionLineView(line) }
                    HStack(spacing: Space.s) {
                        Elapsed(updatedAt: s.updatedAt)
                        SessionChanges(git: git, tree: s.cwd)
                        mark(status)
                    }
                } else {
                    HStack(spacing: Space.s) {
                        SessionLineView(line).frame(maxWidth: .infinity, alignment: .leading)
                        SessionChanges(git: git, tree: s.cwd).fixedSize()
                        mark(status)
                    }
                    .frame(minHeight: 18)
                }
                if let machine { MachineLabel(name: machine) }
            }
        }
        .padding(.horizontal, FlatRow.margin)
        .padding(.vertical, Space.m)
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder
    private func mark(_ status: Status) -> some View {
        switch status {
        case .working where stale == nil: StatusGlyph(status, size: 16)
        case .failed, .done: Dot(Dot.unread, size: 9)
        default: EmptyView()
        }
    }
}

struct MachineLabel: View {
    let name: String

    var body: some View {
        HStack(spacing: 5) {
            Icon.laptop.image(size: 14).accessibilityHidden(true)
            Text(name).lineLimit(1).truncationMode(.middle)
        }
        .font(Typography.meta).foregroundStyle(Palette.text3.color)
    }
}

/// What the session's checkout has uncommitted, as the desktop's sidebar shows it, kept current while its row is on screen.
@MainActor
struct SessionChanges: View {
    let git: GitStore
    let tree: String

    var body: some View {
        let totals = git.changes(tree).head?.totals
        ZStack {
            if let totals, totals.added + totals.removed > 0 {
                DiffStat(added: totals.added, removed: totals.removed)
            } else if let files = totals?.files, files > 0 {
                // git counts no lines in files it doesn't track yet.
                Text(TreeLinks.changes(files) ?? "").font(Typography.meta).foregroundStyle(Palette.text2.color)
            }
        }
        .onAppear { git.show(tree, reread: true) }
        .onDisappear { git.hide(tree) }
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
