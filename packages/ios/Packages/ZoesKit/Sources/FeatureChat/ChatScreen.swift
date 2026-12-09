import ChatModel
import DesignSystem
import MarkdownView
import Stores
import SwiftUI
import Wire

@MainActor
struct ChatScreen: View {
    let store: ChatStore
    let machine: String
    /// The chat's Mac; gallery scenes have none.
    var host: HostModel?
    /// Opens the screen of the sub-agent a call spawned.
    var openAgent: (_ callId: String) -> Void
    /// A link the transcript or the composer names: a file, or a web page.
    let openLink: (MarkdownLink) -> Void
    /// Opens what a turn changed, from the chip under its answer.
    var openTurn: (TurnChange) -> Void
    /// Off for gallery scenes, which have no Mac to tell.
    var live: Bool
    /// The status of the tree the agent runs in, for the bar.
    var git: TreeChanges?
    var more: [ChatMenuItem]
    var startAt: String?
    @State private var overlay: ChatOverlay?
    @State private var mapOpen = false
    @State private var showing: String?
    /// Taps on the transcript, which close the suggest list.
    @State private var outsideTaps = 0
    @FocusState private var focus: ChatField?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(
        store: ChatStore, machine: String, host: HostModel? = nil, openAgent: @escaping (_ callId: String) -> Void = { _ in },
        openLink: @escaping (MarkdownLink) -> Void, openTurn: @escaping (TurnChange) -> Void = { _ in }, live: Bool = true, git: TreeChanges? = nil, more: [ChatMenuItem] = [], overlay: ChatOverlay? = nil,
        startAt: String? = nil
    ) {
        self.store = store
        self.machine = machine
        self.host = host
        self.openAgent = openAgent
        self.openLink = openLink
        self.openTurn = openTurn
        self.live = live
        self.git = git
        self.more = more
        self.startAt = startAt
        _overlay = State(initialValue: overlay)
    }

    var body: some View {
        let _ = BodyCount.hit("ChatScreen")
        let asking = store.mode.asks
        GeometryReader { screen in
            VStack(spacing: 0) {
                ChatHeader(
                    title: store.summary?.title ?? "Chat", subtitle: ChatTitle.subtitle(store.summary, busy: store.busy, mac: machine),
                    branch: store.summary?.branch, git: git, context: store.summary.flatMap(ContextMeter.context), hasMore: !more.isEmpty,
                    overlay: $overlay)
                TranscriptView(store: store, showing: $showing, openLink: openLink, openAgent: openAgent, openTurn: openTurn, startAt: startAt)
                    // The tab bar's margin from the shell would land the list short of its end as the chat is pushed.
                    .contentMargins(.bottom, 0, for: .scrollContent)
                    .overlay(alignment: .top) { Fade(down: true).frame(height: 20) }
                    .overlay(alignment: .bottom) { Fade(down: false).frame(height: 24) }
                    .opacity(asking ? 0.4 : 1)
                    .simultaneousGesture(
                        TapGesture().onEnded {
                            outsideTaps += 1
                            focus = nil
                        }
                    )
                    .simultaneousGesture(
                        DragGesture(minimumDistance: 6).onChanged { drag in
                            if focus != nil && Composer.hidesKeyboard(dragged: drag.translation.height) { focus = nil }
                        }
                    )
                    .dismissesOverlay($overlay)
                if let host {
                    TimelineView(.explicit(host.reachabilityMarks)) { _ in
                        if let asOf = host.staleAsOf(at: .now) { StaleStrip(mac: machine, asOf: asOf) }
                    }
                }
                ComposerView(
                    store: store, machine: machine, height: screen.size.height, outsideTaps: outsideTaps, show: show, mapOpen: $mapOpen,
                    overlay: $overlay, openLink: openLink, focus: $focus)
            }
            .overlay(alignment: .topTrailing) { topOverlay.padding(.top, 52 + Space.xs) }
            .coordinateSpace(name: ComposerView.space)
        }
        .animation(reduceMotion ? .easeOut(duration: 0.15) : .spring(duration: 0.25, bounce: 0.15), value: overlay)
        .screenBackground()
        .hidesNavigationBar()
        .viewed(store, live: live)
        .onChange(of: store.sends) { _, _ in focus = nil }
        .onChange(of: store.steers) { _, _ in focus = nil }
        .onChange(of: store.revealing, initial: true) { _, id in
            guard let id else { return }
            store.revealed()
            showing = id
        }
        .confirmationDialog(RewindText.title, isPresented: rewinding, titleVisibility: .visible, presenting: store.rewinding) { preview in
            Button(RewindText.chat) { store.rewind(preview, files: false) }
            if preview.files {
                Button(RewindText.chatAndFiles, role: .destructive) { store.rewind(preview, files: true) }
            }
            Button("Cancel", role: .cancel) { store.cancelRewind() }
        } message: { preview in
            Text(([RewindText.lead] + preview.summary).joined(separator: "\n\n"))
        }
        .sheet(isPresented: $mapOpen) {
            AgentMapSheet(transcript: store.session.transcript, provider: store.provider, title: store.summary?.title ?? "", openAgent: openAgent)
                .presentationDetents([.height(540), .large])
                .presentationDragIndicator(.hidden)
        }
    }

    @ViewBuilder
    private var topOverlay: some View {
        switch overlay {
        case .more?:
            ChatMenu(items: more.map { item in ChatMenuItem(title: item.title, icon: item.icon) { overlay = nil; item.action() } })
                .padding(.trailing, Space.l)
                .menuTransition(.topTrailing, reduce: reduceMotion)
        case .context?:
            if let (used, window) = store.summary.flatMap(ContextMeter.context) {
                ContextCard(used: used, window: window)
                    .padding(.trailing, Space.l + 36 + Space.s)
                    .menuTransition(.top, reduce: reduceMotion)
            }
        default:
            EmptyView()
        }
    }

    /// Edit from here's confirmation is up while pocketd's preview of it is held.
    private var rewinding: Binding<Bool> {
        Binding(get: { store.rewinding != nil }, set: { if !$0 { store.cancelRewind() } })
    }

    /// A tray's sub-agent opens on its own screen; a command is shown where it ran.
    private func show(_ callId: String) {
        if store.background.contains(where: { $0.id == callId && $0.agent != nil }) { openAgent(callId) } else { showing = callId }
    }
}

@MainActor
private struct Fade: View {
    let down: Bool

    var body: some View {
        LinearGradient(colors: [Palette.bg.color, Palette.bg.color.opacity(0)], startPoint: down ? .top : .bottom, endPoint: down ? .bottom : .top)
            .allowsHitTesting(false)
    }
}

extension Composer.Mode {
    fileprivate var asks: Bool {
        switch self {
        case .permission, .question: true
        default: false
        }
    }
}
