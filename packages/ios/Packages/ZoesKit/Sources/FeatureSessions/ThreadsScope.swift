import DesignSystem
import Domain
import Stores
import SwiftUI

@MainActor
struct ThreadsScope: View {
    let host: HostModel
    let mac: String
    let ids: [String]
    @Binding var action: RowAction?
    var swiped: Set<String> = []

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader("Threads", count: "\(ids.count)")
            if ids.isEmpty {
                EmptyState("No threads yet", detail: "Chats with no project, and folders no project holds, show here.")
                    .padding(.vertical, Space.xl)
                    .cardBackground()
            } else {
                GroupCard(ids, id: \.self) { id in
                    if let session = host.sessions.session(id) {
                        PushRow(value: Route.chat(mac: mac, agentId: id)) { ThreadRow(session: session) }
                            .swipe([.close { action = .close(sessionId: id, title: SessionText.title(session.summary)) }], open: swiped.contains(id))
                    }
                }
            }
        }
    }
}

@MainActor
struct ThreadRow: View {
    let session: SessionModel
    @Environment(\.staleSince) private var stale

    var body: some View {
        let s = session.summary
        let loose = s.chatOnly != true
        HStack(spacing: Space.m) {
            Icon.folder.image(size: 18).font(.system(size: 15)).foregroundStyle(Palette.text2.color).frame(width: 28)
            VStack(alignment: .leading, spacing: 2) {
                Text(SessionText.title(s)).textStyle(.rowTitle).foregroundStyle(Palette.text.color).lineLimit(1)
                    .shimmer(session.status == .working && stale == nil)
                if loose {
                    Text(FileText.home(s.cwd)).font(.system(size: 12, design: .monospaced)).foregroundStyle(Palette.text2.color).lineLimit(1)
                        .truncationMode(.head)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if session.status == .working || session.status == .needsYou {
                StatusTrailing(session.status)
            } else {
                Elapsed(updatedAt: s.updatedAt)
            }
        }
        .padding(.horizontal, Space.m)
        .frame(minHeight: (loose ? RowHeight.double : RowHeight.single) + 10)
        .opacity(stale == nil ? 1 : 0.55)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}
