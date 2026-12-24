import ChatModel
import DesignSystem
import Domain
import Stores
import SwiftUI

struct TurnDetails: Identifiable, Hashable {
    let id: TurnRef
    var call: String?
}

/// What the Changes side of a turn's details needs, for the app to build from another feature.
@MainActor
public struct TurnChangesRequest {
    public let change: TurnChange
    public let who: String
    /// Changes is the side showing.
    public let active: Bool
    /// A file to bring into view, taken once it is.
    public let file: Binding<String?>
    /// Puts `@path` or a quote in the chat's draft and goes back to it.
    public let refer: (String) -> Void
}

/// One reply's details: what it changed and what the agent did. It follows its own reply as the chat streams, pages in
/// or reconnects, never the newest.
@MainActor
struct TurnSheet: View {
    enum Side: String { case changes, activity }

    let store: ChatStore
    let details: TurnDetails
    let changes: (TurnChangesRequest) -> AnyView
    let openAgent: (_ callId: String) -> Void
    let refer: (String) -> Void
    @State private var side: Side?
    @State private var file: String?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let work = TurnWork(store.session.transcript, details.id, checkpoints: store.checkpoints)
        NavigationStack {
            content(work)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Palette.bg.color)
                #if os(iOS)
                    .navigationBarTitleDisplayMode(.inline)
                #endif
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("Close", systemImage: "xmark") { dismiss() } }
                    ToolbarItem(placement: .principal) { heading(work) }
                }
        }
        .tint(Palette.text.color)
        .presentationDetents([.fraction(0.85), .large])
        .presentationDragIndicator(.visible)
        .presentationBackground(Palette.bg.color)
    }

    private func shown(_ work: TurnWork?) -> Side {
        guard let work else { return .activity }
        guard case .ready = work.changes else { return .activity }
        if work.steps.isEmpty { return .changes }
        return side ?? (details.call == nil && !work.live ? .changes : .activity)
    }

    @ViewBuilder
    private func heading(_ work: TurnWork?) -> some View {
        if let work, case .ready = work.changes, !work.steps.isEmpty {
            SegmentedControl(
                [Segment(Side.changes.rawValue, title: "Changes"), Segment(Side.activity.rawValue, title: "Activity")], selected: shown(work).rawValue
            ) { side = Side(rawValue: $0) }
            .frame(width: 210)
        } else {
            Text(shown(work) == .changes ? "Changes" : "Activity").font(Typography.headline).foregroundStyle(Palette.text.color)
        }
    }

    @ViewBuilder
    private func content(_ work: TurnWork?) -> some View {
        if let work {
            let shown = shown(work)
            ZStack {
                if case .ready(let change) = work.changes {
                    changes(TurnChangesRequest(change: change, who: AgentName.who(store.provider), active: shown == .changes, file: $file, refer: refer))
                        .opacity(shown == .changes ? 1 : 0)
                        .allowsHitTesting(shown == .changes)
                        .accessibilityHidden(shown != .changes)
                }
                if shown == .activity {
                    TurnActivity(work: work, provider: store.provider, cwd: store.summary?.cwd ?? "", top: top(work), note: note(work), call: details.call, showFile: showFile(work)) { id in
                        dismiss()
                        openAgent(id)
                    }
                }
            }
            // Holds the side chosen at first, as a turn that ends while open would otherwise switch by itself.
            .onAppear { if side == nil { side = shown } }
        } else if store.loadFailed {
            EmptyState("Couldn’t load this turn", mood: .stuck, actionTitle: "Try again") { store.retryLoad() }.frame(maxHeight: .infinity)
        } else if store.folded {
            EmptyState("This turn isn’t in the chat any more", mood: .stuck).frame(maxHeight: .infinity)
        } else {
            ProgressView()
        }
    }

    private func top(_ work: TurnWork) -> String {
        if case .ready(let change) = work.changes, !change.tree.isEmpty { change.tree } else { store.summary?.cwd ?? "" }
    }

    private func note(_ work: TurnWork) -> TurnNote? {
        guard work.changes == .missing || (work.changes == .pending && !work.live) else { return nil }
        switch store.checkpointLoad {
        case .loading: return TurnNote(text: store.online ? "Loading changes…" : "Reconnect to load this turn’s changes. Its recorded edits are below.")
        case .failed: return TurnNote(text: "Couldn’t load this turn’s changes.", retry: store.loadCheckpoints)
        case .done:
            let why = work.changes == .missing ? "this turn has no checkpoint" : "this turn’s end hasn’t been captured"
            return TurnNote(text: "Changes aren’t available: \(why). Its recorded edits are below.")
        }
    }

    private func showFile(_ work: TurnWork) -> ((String) -> Void)? {
        guard case .ready = work.changes else { return nil }
        return { path in
            file = path
            side = .changes
        }
    }
}
