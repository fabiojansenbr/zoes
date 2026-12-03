import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

@MainActor
struct UpNextSections: View {
    let host: HostModel
    let mac: String
    let places: SessionPlaces
    @Binding var action: RowAction?
    var swiped: Set<String> = []

    var body: some View {
        let cards = host.sessions.recent.compactMap { host.sessions.session($0)?.listing.card }
        let upNext = host.sessions.upNext
        let working = Workspaces.working(cards)
        let recent = Workspaces.recent(cards, skipping: Set(upNext))
        VStack(alignment: .leading, spacing: 0) {
            let asking = host.sessions.needsYouCount
            SectionHeader("Up next", count: asking > 0 ? "\(asking) need\(asking == 1 ? "s" : "") you" : nil)
            if upNext.isEmpty {
                VStack(spacing: Space.xs) {
                    Text("Nothing needs you").font(TextStyle.rowTitle.weight(.semibold).font).foregroundStyle(Palette.text.color)
                    Text("Sessions that need you, fail or finish show here.").textStyle(.footnote).foregroundStyle(Palette.text2.color)
                }
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
                .padding(.vertical, Space.xl)
                .cardBackground()
            } else {
                SessionCard(host: host, mac: mac, ids: upNext, look: true, action: $action, swiped: swiped, meta: meta)
            }
            if !working.isEmpty {
                SectionHeader("Working", count: "\(working.count)").padding(.top, Space.xl)
                SessionCard(host: host, mac: mac, ids: working, action: $action, swiped: swiped, meta: meta)
            }
            if !recent.isEmpty {
                SectionHeader("Recent").padding(.top, Space.xl)
                SessionCard(host: host, mac: mac, ids: recent, action: $action, swiped: swiped, meta: meta)
            }
        }
    }

    private func meta(_ session: SessionModel) -> [MetaLine.Part] {
        places.meta(session.id, pinned: session.summary.pinned == true)
    }
}

@MainActor
struct SessionCard: View {
    let host: HostModel
    let mac: String
    let ids: [String]
    var look = false
    var answers = true
    @Binding var action: RowAction?
    var swiped: Set<String> = []
    let meta: (SessionModel) -> [MetaLine.Part]

    var body: some View {
        GroupCard(ids, id: \.self) { id in
            if let session = host.sessions.session(id) {
                let ask = answers ? session.requests.first.flatMap { SessionText.answersInPlace($0) && host.canApprove ? $0 : nil } : nil
                VStack(spacing: 0) {
                    PushRow(value: Route.chat(mac: mac, agentId: id)) {
                        SessionRow(session: session, meta: meta(session), look: look)
                    }
                    if let ask { AnswerRow(host: host, request: ask) }
                }
                .modifier(SessionActions(host: host, session: session, action: $action, open: swiped.contains(id)))
            }
        }
    }
}

/// Apart from the row's push target, so a press can't also open the chat.
@MainActor
private struct AnswerRow: View {
    let host: HostModel
    let request: PermissionRequest
    /// By request id: the next ask queued on the session takes this row over and needs its own answer.
    @State private var answering: String?
    @State private var failed: String?

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xxs) {
            HStack(spacing: Space.s) {
                Text(SessionText.subject(request)).font(.system(size: 11, design: .monospaced)).foregroundStyle(Palette.text2.color)
                    .lineLimit(1).truncationMode(.tail).frame(maxWidth: .infinity, alignment: .leading)
                Button("Deny") { answer(.deny) }.buttonStyle(.action(.secondary, size: .small))
                Button("Approve") { answer(.allow) }.buttonStyle(.action(.primary, size: .small))
            }
            .disabled(answering == request.requestId || host.link != .online)
            if failed == request.requestId {
                Text("Couldn't send your answer. Try again.").textStyle(.footnote).foregroundStyle(Palette.red.color)
            }
        }
        .padding(.leading, 52)
        .padding(.trailing, Space.m)
        .padding(.top, -10)
        .padding(.bottom, Space.xs)
    }

    private func answer(_ decision: Decision) {
        let id = request.requestId
        answering = id
        failed = nil
        Haptics.tap()
        Task {
            do {
                try await host.answer(request, decision)
                Haptics.success()
            } catch {
                if answering == id { answering = nil }
                failed = id
                Haptics.warning()
            }
        }
    }
}
