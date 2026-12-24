import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

/// Home's three groups, of the sessions in `ids`.
struct SessionGroups: Equatable {
    var upNext: [String]
    var working: [String]
    var recent: [String]

    init(upNext: [String], cards: [Sidebar.Card], ids: Set<String>) {
        self.upNext = upNext.filter(ids.contains)
        let cards = cards.filter { ids.contains($0.id) }
        working = Workspaces.working(cards)
        recent = Workspaces.recent(cards, skipping: Set(upNext))
    }

    var isEmpty: Bool { upNext.isEmpty && working.isEmpty && recent.isEmpty }
}

/// A session on its way: its request, and how far it is.
struct Starting: Identifiable {
    let id: String
    let creation: Creation
}

@MainActor
struct UpNextSections: View {
    let host: HostModel
    let mac: String
    let groups: SessionGroups
    let starting: [Starting]
    let places: SessionPlaces
    /// The rows are all one project's, which needn't be named again.
    let inProject: Bool
    let open: ((Route) -> Void)?
    @Binding var action: RowAction?
    @Binding var showsAll: Bool
    private static let recentLimit = 20

    var body: some View {
        group("Up next", groups.upNext)
        if !starting.isEmpty || !groups.working.isEmpty {
            FlatHeader("Working", count: starting.count + groups.working.count)
            StartingRows(host: host, mac: mac, starting: starting, open: open)
            rows(groups.working, follows: !starting.isEmpty)
        }
        group("Recent", groups.recent, limit: showsAll ? .max : Self.recentLimit)
    }

    private func rows(_ ids: [String], follows: Bool = false) -> some View {
        SessionRows(host: host, mac: mac, ids: ids, follows: follows, open: open, action: $action) { places.line($0, inProject: inProject) }
    }

    @ViewBuilder
    private func group(_ title: String, _ ids: [String], limit: Int = .max) -> some View {
        if !ids.isEmpty {
            FlatHeader(title, count: ids.count)
            rows(Array(ids.prefix(limit)))
            if ids.count > limit {
                Button("Show all \(ids.count)") { showsAll = true }
                    .buttonStyle(.plain)
                    .font(Typography.footnote).foregroundStyle(Palette.text2.color)
                    .frame(maxWidth: .infinity, minHeight: HitTarget.minimum)
                    .bareRow()
            }
        }
    }
}

@MainActor
struct StartingRows: View {
    let host: HostModel
    let mac: String
    let starting: [Starting]
    let open: ((Route) -> Void)?

    var body: some View {
        ForEach(starting) { item in
            CreationRow(creation: item.creation, retry: { host.workspace.runKept(item.id) }, dismiss: { host.workspace.forget(creation: item.id) })
                .onTapGesture { open?(.starting(mac: mac, requestId: item.id)) }
                .flatRow(first: item.id == starting.first?.id)
        }
    }
}

@MainActor
struct SessionRows: View {
    let host: HostModel
    let mac: String
    let ids: [String]
    /// Other rows sit right above.
    var follows = false
    let open: ((Route) -> Void)?
    @Binding var action: RowAction?
    let line: (SessionModel) -> SessionLine

    var body: some View {
        ForEach(ids, id: \.self) { id in
            if let session = host.sessions.session(id) {
                let ask = session.requests.first.flatMap { SessionText.answersInPlace($0) && host.canApprove ? $0 : nil }
                VStack(spacing: 0) {
                    RouteButton(route: .chat(mac: mac, agentId: id), open: open) { SessionRow(session: session, line: line(session), git: host.git) }
                    if let ask { AnswerRow(host: host, request: ask) }
                }
                .flatRow(first: id == ids.first && !follows)
                .modifier(SessionActions(session: session, action: $action))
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
        VStack(alignment: .leading, spacing: 10) {
            Text(SessionText.subject(request)).font(.system(size: 14, design: .monospaced)).foregroundStyle(Palette.text.color)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, Space.m)
                .padding(.vertical, 9)
                .background(Palette.fill.color, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            HStack(spacing: Space.s) {
                Button("Deny") { answer(.deny) }.buttonStyle(ActionButtonStyle(.secondary, shape: .capsule, fullWidth: true))
                Button("Approve") { answer(.allow) }.buttonStyle(ActionButtonStyle(.primary, shape: .capsule, fullWidth: true))
            }
            .disabled(answering == request.requestId || host.link != .online)
            if failed == request.requestId {
                Text("Couldn't send your answer. Try again.").textStyle(.footnote).foregroundStyle(Palette.red.color)
            }
        }
        .padding(.leading, FlatRow.textInset)
        .padding(.trailing, FlatRow.margin)
        .padding(.bottom, 14)
    }

    private func answer(_ decision: Decision) {
        let id = request.requestId
        guard host.link == .online, host.canApprove, host.sessions.requests[id] != nil, answering != id else { return }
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
