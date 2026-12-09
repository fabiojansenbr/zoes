import ChatModel
import DesignSystem
import MarkdownView
import Stores
import SwiftUI

/// Where a laid-out row sits in the chat's viewport; the list reports only rows it built.
struct RowFrame: Equatable {
    static let top = -1
    static let end = Int.max
    let ix: Int
    let minY: CGFloat
    let maxY: CGFloat
}

struct RowFrames: PreferenceKey {
    static let defaultValue: [RowFrame] = []
    static func reduce(value: inout [RowFrame], nextValue: () -> [RowFrame]) { value.append(contentsOf: nextValue()) }
}

/// Caps the scrolls to the end that layout makes at one per frame of the fastest display. Each lays the list out again
/// inside the same pass, so a list that can't settle would otherwise never hand the main thread back.
struct SnapLimit {
    private static let perSecond = 120
    private var started = Date.distantPast
    private var count = 0

    mutating func allows(at now: Date) -> Bool {
        if now.timeIntervalSince(started) >= 1 {
            started = now
            count = 0
        }
        count += 1
        return count <= Self.perSecond
    }
}

/// What scrolling reads and writes many times a second, kept out of what redraws the list.
@MainActor
final class ScrollState {
    var proxy: ScrollViewProxy?
    var viewport: CGFloat = 0
    var distance: CGFloat = .infinity
    /// The list follows new rows only while the user left it at the end.
    var following = true
    /// The user's finger or a flick's momentum moves the list.
    var dragging = false
    /// A scroll to the end is animating: snapping to the end meanwhile would cut it short.
    var gliding = false
    /// When the last prompt went out, and the store's counts of sends and steers then; nil until first read.
    var sentAt: Seconds = -.infinity
    var seen: (sends: Int, steers: Int)?
    /// The store's steers when the held prompt went out; nil once its reply fills the chat.
    var heldSteers: Int?
    /// A prompt went out, to come in once its row lands.
    var arriving = false
    /// The reply filled the chat under a held prompt: the list stays put as it streams on, even at its end and through
    /// steers, so the words fade in where they land rather than under a moving list. Until the agent stops, the next
    /// send or a jump to the end.
    var parked = false
    var firstId: String?
    var snapLimit = SnapLimit()
    var frames: [RowFrame] = []
    /// Scrolled to once the list first lays out, which lands it at the end.
    var start: String?
    /// The list has sat at its end once: the spinner above it then means a scroll up, not a first layout.
    var settled = false
    /// The spinner above the rows is built: the lazy stack builds it a little before it scrolls into view.
    var olderBuilt = false
}

/// The jump pill, read only by its overlay: a change to it redraws that, not the list.
@MainActor
@Observable
final class Floating {
    var jump = false
}

/// The transcript, bottom-anchored: it follows the tail while at the end, holds a sent prompt at the top while its reply
/// grows under it, and offers a jump to the end once far from it.
@MainActor
struct TranscriptView: View {
    let store: ChatStore
    /// A call to show, from a tray or the agent map.
    @Binding var showing: String?
    let openLink: (MarkdownLink) -> Void
    let openAgent: (_ callId: String) -> Void
    /// Opens what a turn changed, from the chip under its answer.
    var openTurn: (TurnChange) -> Void = { _ in }
    var startAt: String?

    @State private var scroll = ScrollState()
    @State private var floating = Floating()
    @State private var entrance = Entrance()
    @State private var room = Room()
    @State private var flash: String?
    @State private var halted = false
    @State private var made = Made()
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.frozenNow) private var frozenNow

    /// The rows, made once per store. Not observed: the list reads their ids and each row its own box.
    private final class Made {
        var rows: TranscriptRows?
    }

    var body: some View {
        let _ = BodyCount.hit("TranscriptView")
        // Mounted once there are rows, or the loaded chat has none, so the bottom anchor applies to real rows. Rows
        // come first so a mounted list doesn't track `session`, which changes on each streamed word.
        if !transcriptRows.ids.list.isEmpty || (store.folded && !store.hasOlder && store.session.ids.isEmpty) {
            list
        } else if store.loadFailed {
            Button {
                Haptics.tap()
                store.retryLoad()
            } label: {
                Label("Couldn't load · Retry", systemImage: "arrow.clockwise").frame(minHeight: 44)
            }
            .buttonStyle(.plain)
            .font(ChatFont.small)
            .foregroundStyle(Palette.text2.color)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if store.olderFailed {
            Button("Load earlier") { store.loadOlder() }
                .buttonStyle(.plain)
                .font(ChatFont.small)
                .foregroundStyle(Palette.text2.color)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    @ViewBuilder
    private var list: some View {
        let rows = transcriptRows
        let ids = rows.ids.list
        let last = ids.last
        let actions = rowActions
        let _ = noteSend()
        GeometryReader { outer in
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        marker(RowFrame.top)
                        if store.hasOlder && !ids.isEmpty {
                            if store.olderFailed {
                                Button("Load earlier") { store.loadOlder() }
                                    .buttonStyle(.plain)
                                    .font(ChatFont.small)
                                    .foregroundStyle(Palette.text2.color)
                                    .frame(maxWidth: .infinity, minHeight: 44)
                            } else {
                                ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(.vertical, Space.m)
                                    .onAppear {
                                        scroll.olderBuilt = true
                                        if scroll.settled { store.loadOlder() }
                                    }
                                    .onDisappear { scroll.olderBuilt = false }
                            }
                        }
                        if ids.isEmpty && store.loaded {
                            Text("Send a message to start.").font(ChatFont.small).foregroundStyle(Palette.text3.color)
                                .frame(maxWidth: .infinity).padding(.top, 120)
                        }
                        ForEach(ids, id: \.self) { id in
                            // The end rides with the last row: built whenever it is, so a scroll to the end always lands.
                            VStack(alignment: .leading, spacing: 0) {
                                RowSlot(box: rows.box(id), provider: store.provider, flash: flash == id, actions: actions)
                                    // Inside the frame reader, which would otherwise report the slide as the rows moving.
                                    .modifier(Entering(entrance: entrance, ix: rows.index(id)))
                                    .background(frameReader(rows.index(id)))
                                    .onAppear { rows.appeared(id) }
                                    .onDisappear { rows.disappeared(id) }
                                if id == last { end }
                            }
                            .id(id)
                        }
                        if ids.isEmpty {
                            // One row with height, as under a last row: a lazy stack drops a zero-height row on the viewport's edge.
                            VStack(alignment: .leading, spacing: 0) { end }.id(Self.emptyEndId)
                        }
                    }
                    .padding(.horizontal, Space.l)
                    .padding(.top, ListPadding.top)
                    .frame(maxWidth: 760)
                    // Bottom-aligned: a short chat sits on the composer, as the desktop's list does.
                    .frame(maxWidth: .infinity, minHeight: outer.size.height, alignment: .bottom)
                }
                .opensAtEnd()
                .scrollDismissesKeyboard(.interactively)
                .scrollDisabled(halted)
                .coordinateSpace(name: "chat")
                .onUserScroll { userScrolls($0) }
                .onPreferenceChange(RowFrames.self) { frames in
                    MainActor.assumeIsolated {
                        scroll.viewport = outer.size.height
                        laidOut(frames)
                    }
                }
                .onAppear {
                    scroll.proxy = proxy
                    scroll.viewport = outer.size.height
                    if let startAt {
                        scroll.start = startAt
                    } else {
                        proxy.scrollTo(endId, anchor: .bottom)
                    }
                }
                .task { await reachEnd() }
                .onChange(of: outer.size.height) { _, height in
                    scroll.viewport = height
                    hold(scroll.frames)
                }
                .onChange(of: showing) { _, id in
                    guard let id else { return }
                    showing = nil
                    show(call: id)
                }
                .onChange(of: ids.first) { old, _ in keepTop(old) }
                .overlay(alignment: .bottom) { JumpOverlay(floating: floating) { toEnd() } }
            }
        }
    }

    private var rowActions: RowActions {
        RowActions(
            toggle: { [store] key, fallback in
                Haptics.tap()
                store.toggle(key, fallback)
            },
            retry: { [store] id in store.retry(id) },
            sendNow: { [store] in store.sendNow() },
            retryTurn: { [store] turn in store.retryTurn(turn) },
            editFrom: { [store] seq in store.editFrom(seq) },
            showTurn: openTurn,
            showCall: { id in show(call: id) },
            openLink: openLink,
            openAgent: openAgent,
            reveal: { [store] in store.reveals[$0] })
    }

    /// What a scroll to the end lands on: the last row, which holds the room under the rows and the end marker. A lazy
    /// stack scrolls only to its own rows, and the last one isn't built once the list is scrolled far from it.
    private var endId: String { transcriptRows.ids.list.last ?? Self.emptyEndId }
    private static let emptyEndId = "end"

    /// The room holding a sent prompt in place, the list's padding, then the end.
    private var end: some View {
        VStack(alignment: .leading, spacing: 0) {
            RoomSpacer(room: room)
            Color.clear.frame(height: ListPadding.bottom)
            marker(RowFrame.end)
        }
    }

    // MARK: Scrolling

    /// Rows moved: the jump pill follows, and the list keeps to the tail if it was there.
    private func laidOut(_ frames: [RowFrame]) {
        if let start = scroll.start, !frames.isEmpty {
            scroll.start = nil
            scroll.settled = true
            scroll.following = false
            scroll.proxy?.scrollTo(start, anchor: .top)
            return
        }
        noteSend()
        scroll.frames = frames
        hold(frames)
        let viewport = scroll.viewport
        let end = frames.first { $0.ix == RowFrame.end }
        let distance = end.map { $0.minY - viewport } ?? .infinity
        scroll.distance = distance
        if distance <= 2 && !scroll.settled { settle() }
        if scroll.parked && !store.busy { scroll.parked = false }
        if !scroll.dragging && !scroll.parked && distance <= 2 { scroll.following = true }
        // Rows grew under a list that keeps to its end: it's back there below, so the pill stays as it was.
        // The end above the viewport's bottom: the viewport grew as the keyboard went down.
        let snaps = scroll.following && abs(distance) > 2 && !scroll.dragging && !scroll.gliding
        let showJump = snaps || scroll.following && scroll.gliding ? floating.jump : jumpVisibility(wasShown: floating.jump, distance: distance)
        if showJump != floating.jump { floating.jump = showJump }
        if snaps {
            if scroll.snapLimit.allows(at: .now) {
                scroll.proxy?.scrollTo(endId, anchor: .bottom)
            } else {
                // Given up on a list that can't settle: the pill is the way back to its end.
                scroll.following = false
                floating.jump = true
            }
        }
    }

    /// A scroll made before a pushed list is on screen is dropped, and the rows it lays out once there may not change
    /// again to retry it, so until the end is seen the list is sent there each frame for a second, unless the user takes it.
    private func reachEnd() async {
        for _ in 0..<60 {
            try? await Task.sleep(for: .milliseconds(16))
            guard !scroll.settled, scroll.following, !scroll.dragging, scroll.start == nil else { return }
            scroll.proxy?.scrollTo(endId, anchor: .bottom)
        }
    }

    /// The spinner above the rows may have appeared during that first layout, before the list counted as settled.
    private func settle() {
        scroll.settled = true
        guard scroll.olderBuilt else { return }
        Task { @MainActor in store.loadOlder() }
    }

    /// The user took the list: it follows the tail again only once they bring it back to the end.
    private func userScrolls(_ moving: Bool) {
        guard moving != scroll.dragging else { return }
        scroll.dragging = moving
        if moving {
            left()
            // Drawn on the screen rather than from its row, the prompt would stay put as the list moves under it.
            entrance.from = nil
        }
    }

    /// The list moved off the end by the user's doing: it follows the tail again once they bring it back.
    private func left() {
        scroll.gliding = false
        scroll.following = false
    }

    /// A prompt went out: the chat goes back to its end, and the prompt comes in once its row is held. Read off the store
    /// wherever the list next looks rather than on a change: its row can land in the same update as the send, and
    /// a change handler runs after that update has laid the row out.
    private func noteSend() {
        let now = (sends: store.sends, steers: store.steers)
        defer { scroll.seen = now }
        guard let seen = scroll.seen, now != seen else { return }
        let sent = now.sends != seen.sends
        guard sent || !scroll.parked else { return }
        scroll.following = true
        scroll.sentAt = Date.timeIntervalSinceReferenceDate
        scroll.parked = false
        guard sent else { return }
        scroll.heldSteers = now.steers
        // Marked here, as this can run in the list's body; `hold` starts the entrance once layout has run.
        scroll.arriving = !reduceMotion
        let at = scroll.sentAt
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(Self.landing))
            if scroll.sentAt == at { scroll.arriving = false }
        }
    }

    /// Pads the list's end so the sent prompt sits at the top with its reply growing under it, and lets go once the
    /// reply fills the chat, parking the list there. A prompt scrolled out of the built rows keeps the room it had.
    /// Not let go right after the send: until the prompt's row lands, the last one found is the turn before's.
    private func hold(_ frames: [RowFrame]) {
        guard let steers = scroll.heldSteers else { return }
        let rows = store.session.rows
        guard let ix = PromptHold.row(rows, steers: store.steers - steers),
            let top = frames.first(where: { $0.ix == ix }),
            let last = frames.first(where: { $0.ix == rows.count - 1 })
        else { return }
        let height = PromptHold.room(viewport: scroll.viewport, below: last.maxY - top.minY)
        if height == 0 && Date.timeIntervalSinceReferenceDate - scroll.sentAt >= Self.landing {
            scroll.heldSteers = nil
            scroll.parked = true
            scroll.following = false
        }
        if abs(height - room.height) > 0.5 { room.height = height }
        // The store counts the send before its row lands, and layout can run between (the composer shrinking as its
        // draft clears): the last prompt found then is the turn before's. The sent one shows as pending until echoed.
        // Only onto a list that jumps to hold it: the prompt slides to the screen's top, where its row then is.
        if scroll.arriving, case .pending = rows[ix], scroll.following, !scroll.dragging {
            scroll.arriving = false
            enter(ix)
        }
    }

    /// Starts the prompt's entrance from the update its row lands in, as Monocode's `riseIntoAnchor` does.
    private func enter(_ ix: Int) {
        let now = Date.timeIntervalSinceReferenceDate
        entrance.from = ix
        entrance.start = now
        entrance.drop = scroll.viewport * PromptEntrance.drop
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(PromptEntrance.duration))
            if entrance.start == now { entrance.from = nil }
        }
    }

    /// How long after a send the reply may fill the chat without parking it.
    private static let landing: Seconds = 1

    private func toEnd() {
        // The pill isn't on the list, so a tap on it leaves a flick's momentum running under the glide: halt it first.
        halted = true
        Task { @MainActor in
            halted = false
            scroll.parked = false
            scroll.following = true
            scroll.gliding = !reduceMotion
            withAnimation(reduceMotion ? nil : .timingCurve(0.22, 1, 0.36, 1, duration: Glide.duration)) {
                scroll.proxy?.scrollTo(endId, anchor: .bottom)
            }
            // The animation's own completion fires at once for a scroll, so the glide is timed.
            try? await Task.sleep(for: .seconds(Glide.duration + 0.05))
            scroll.gliding = false
            // Rows that grew meanwhile (the agent starting) moved the end past where the glide lands.
            guard scroll.following, abs(scroll.distance) > 2 else { return }
            withAnimation(reduceMotion ? nil : .smooth(duration: 0.25)) {
                scroll.proxy?.scrollTo(endId, anchor: .bottom)
            }
        }
    }

    /// Older rows came in above: the list stays on the row that was first.
    private func keepTop(_ old: String?) {
        guard let old, store.session.ids.contains(old), !scroll.following else { return }
        scroll.proxy?.scrollTo(old, anchor: .top)
    }

    /// Opens what hides the call's phase, then glides to it and flashes it.
    private func show(call id: String) {
        let session = store.session
        guard let (turn, block) = findCall(session.transcript, id), let row = rowOf(session.rows, turn: turn, block: block) else { return }
        store.show(row)
        let rowId = session.ids[row]
        scroll.following = false
        withAnimation(reduceMotion ? nil : .timingCurve(0.22, 1, 0.36, 1, duration: Glide.duration)) {
            scroll.proxy?.scrollTo(rowId, anchor: .center)
        }
        flash = nil
        Task { @MainActor in flash = rowId }
    }

    // MARK: Rows

    private var transcriptRows: TranscriptRows {
        if let rows = made.rows { return rows }
        let rows = TranscriptRows(store: store, frozenNow: frozenNow)
        made.rows = rows
        return rows
    }
}

private func marker(_ ix: Int) -> some View {
    Color.clear.frame(height: 0).background(frameReader(ix))
}

private func frameReader(_ ix: Int) -> some View {
    GeometryReader { g in
        let f = g.frame(in: .named("chat"))
        Color.clear.preference(key: RowFrames.self, value: [RowFrame(ix: ix, minY: f.minY, maxY: f.maxY)])
    }
}

/// A row reading its own box, so a change to one row redraws that row alone.
@MainActor
private struct RowSlot: View {
    let box: RowBox
    let provider: String
    let flash: Bool
    let actions: RowActions

    var body: some View {
        RowView(item: box.item, provider: provider, flash: flash, actions: actions).equatable()
    }
}

/// A sent prompt coming in, and the rest of its turn after it: rows from `from` on. Its own object, read by
/// `Entering` alone: a change redraws that, not the list.
@MainActor
@Observable
final class Entrance {
    var from: Int?
    var start: Seconds = 0
    var drop: CGFloat = 0

    /// How a row shows at `now`: its opacity, and how far down it's drawn; for the prompt, where on the screen.
    func look(_ ix: Int, _ now: Seconds) -> (opacity: Double, y: CGFloat, onScreen: Bool) {
        guard let from, ix >= from else { return (1, 0, false) }
        let t = now - start
        if ix == from {
            let (slide, fade) = PromptEntrance.prompt(t)
            guard slide < 1 else { return (Self.easeOut(fade), 0, false) }
            // On the screen, not from its row: the list jumps to hold it over the first updates, and the slide mustn't.
            return (Self.easeOut(fade), drop * (1 - Self.curve.value(at: slide)), true)
        }
        let r = Self.curve.value(at: PromptEntrance.rest(t))
        return (r, PromptEntrance.revealDrop * (1 - r), false)
    }

    /// Monocode's `cubic-bezier(0.22, 1, 0.36, 1)`.
    private static let curve = UnitCurve.bezier(startControlPoint: UnitPoint(x: 0.22, y: 1), endControlPoint: UnitPoint(x: 0.36, y: 1))
    private static func easeOut(_ t: Double) -> Double { UnitCurve.easeOut.value(at: t) }
}

/// The room under the rows that holds a sent prompt in place. Its own object, read by `RoomSpacer` alone.
@MainActor
@Observable
final class Room {
    var height: CGFloat = 0
}

private struct RoomSpacer: View {
    let room: Room

    var body: some View { Color.clear.frame(height: room.height) }
}

/// Timed by hand, not by an animation: one would also carry the snap to the end that lands in the same update.
private struct Entering: ViewModifier {
    let entrance: Entrance
    let ix: Int

    func body(content: Content) -> some View {
        TimelineView(.animation(paused: entrance.from.map { ix < $0 } ?? true)) { context in
            let look = entrance.look(ix, context.date.timeIntervalSinceReferenceDate)
            // Where the row is read as it draws: a frame reported through preferences lands an update late, and the
            // list jumps under the prompt in its first updates.
            content.opacity(look.opacity).visualEffect { [look] content, proxy in
                content.offset(y: look.onScreen ? look.y - proxy.frame(in: .named("chat")).minY : look.y)
            }
        }
    }
}

/// Each animation on its own overlay: on the list, it would carry a scroll landing in the same update.
@MainActor
private struct JumpOverlay: View {
    let floating: Floating
    let action: () -> Void

    var body: some View {
        ZStack {
            if floating.jump { JumpPill(action: action).padding(.bottom, Space.m) }
        }
        .animation(.timingCurve(0.22, 1, 0.36, 1, duration: 0.18), value: floating.jump)
    }
}

extension View {
    /// Calls `moving` as the user starts and stops moving the list, by finger or a flick's momentum. Rows changing under
    /// a list that follows its end move what's on screen too, so where rows sit can't tell the user's scroll from them.
    fileprivate func onUserScroll(_ moving: @escaping (Bool) -> Void) -> some View {
        #if os(iOS)
            onScrollPhaseChange { _, phase in moving(phase == .interacting || phase == .decelerating) }
        #else
            simultaneousGesture(DragGesture(minimumDistance: 6).onChanged { _ in moving(true) }.onEnded { _ in moving(false) })
        #endif
    }

    /// Opens a long transcript at its end rather than laying it out from the top and chasing the end with `scrollTo`,
    /// which can leave the list on an offset where it builds no rows (under a tall code block, say).
    fileprivate func opensAtEnd() -> some View {
        #if os(iOS)
            defaultScrollAnchor(.bottom, for: .initialOffset)
        #else
            // The macOS 14 SDK has no anchor roles; only the gallery runs this.
            defaultScrollAnchor(.bottom)
        #endif
    }
}
