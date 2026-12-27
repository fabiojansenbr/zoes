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
}

/// A session on its way: its request, and how far it is.
struct Starting: Identifiable {
    let id: String
    let creation: Creation
}

@MainActor
struct HomeSectionRows: View {
    let section: HomeSection
    let inProject: Bool
    let allMachines: Bool
    let open: ((Route) -> Void)?
    @Binding var action: RowAction?
    @Binding var showsAll: Bool
    @Environment(\.projectFace) private var face

    var body: some View {
        let limit = section.id == .recent && !showsAll ? 20 : Int.max
        let showMachine = allMachines && section.machine == nil
        FlatHeader(section.title, count: section.count, project: section.machine == nil ? nil : face(section.title),
                   machine: allMachines ? section.machine : nil)
        ForEach(section.launches) { launch in
            CreationRow(host: launch.host, item: launch.item, showMachine: showMachine)
                .onTapGesture { open?(launch.id) }
                .flatRow(first: launch.id == section.launches.first?.id)
        }
        ForEach(section.rows.prefix(limit)) { row in
            let source = row.source
            SessionListRow(host: source.host, session: row.session, route: row.id, first: section.launches.isEmpty && row.id == section.rows.first?.id,
                           open: open, action: $action, showMachine: showMachine) { source.places.line($0, inProject: inProject) }
                .stale(source.host)
        }
        if section.rows.count > limit {
            Button("Show all \(section.rows.count)") { showsAll = true }
                .buttonStyle(.plain)
                .font(Typography.footnote).foregroundStyle(Palette.text2.color)
                .frame(maxWidth: .infinity, minHeight: HitTarget.minimum)
                .bareRow()
        }
    }
}

@MainActor
struct SessionListRow: View {
    let host: HostModel
    let session: SessionModel
    let route: Route
    let first: Bool
    let open: ((Route) -> Void)?
    @Binding var action: RowAction?
    var showMachine = false
    let line: (SessionModel) -> SessionLine

    var body: some View {
        let ask = session.requests.first.flatMap { SessionText.answersInPlace($0) && host.canApprove ? $0 : nil }
        VStack(spacing: 0) {
            RouteButton(route: route, open: open) {
                SessionRow(session: session, line: line(session), git: host.git, machine: showMachine ? host.name : nil)
            }
            if let ask { AnswerRow(host: host, request: ask) }
        }
        .flatRow(first: first)
        .modifier(SessionActions(machine: host.id, session: session, action: $action))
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
            Text(SessionText.subject(request)).font(.footnote.monospaced()).foregroundStyle(Palette.text.color)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, Space.m)
                .padding(.vertical, 9)
                .background(Palette.fill.color, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            HStack(spacing: Space.s) {
                Button("Deny") { answer(.deny) }.buttonStyle(ActionButtonStyle(.secondary, shape: .capsule, fullWidth: true))
                Button("Allow once") { answer(.allow) }.buttonStyle(ActionButtonStyle(.primary, shape: .capsule, fullWidth: true))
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
