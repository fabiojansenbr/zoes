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
    var rowsSeen: [Int: CGFloat] = [:]
    /// The list follows new rows only while the user left it at the end.
    var following = true
    /// The user's finger or a flick's momentum moves the list.
    var dragging = false
    /// A scroll to the end is animating: snapping to the end meanwhile would cut it short.
    var gliding = false
    /// When the last prompt went out, and the store's count of sends then; nil until first read.
    var sentAt: Seconds = -.infinity
    var sends: Int?
    var firstId: String?
    var snapLimit = SnapLimit()
    /// Scrolled to once the list first lays out, which lands it at the end.
    var start: String?
    /// The list has sat at its end once: the spinner above it then means a scroll up, not a first layout.
    var settled = false
    /// The spinner above the rows is built: the lazy stack builds it a little before it scrolls into view.
    var olderBuilt = false
}

/// The jump pill and the sticky card, read only by their overlays: a change to them redraws those, not the list.
@MainActor
@Observable
final class Floating {
    var jump = false
    var stuck: Stuck?
}

/// The prompt card over the list's top, and how far the next prompt pushed it.
struct Stuck: Equatable {
    let row: Int
    let shift: Double
}

/// The transcript, bottom-anchored: it follows the tail while at the end, raises a sent prompt from behind the composer,
/// offers a jump to the end once far from it, and floats the exchange's prompt over the top.
@MainActor
struct TranscriptView: View {
    let store: ChatStore
    /// A call to show, from a tray or the agent map.
    @Binding var showing: String?
    let openLink: (MarkdownLink) -> Void
    let openAgent: (_ callId: String) -> Void
    var startAt: String?

    @State private var scroll = ScrollState()
    @State private var floating = Floating()
    @State private var lift = Lift()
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
                                    // Inside the frame reader, which would otherwise report the lift as the rows moving.
                                    .modifier(Lifted(lift: lift))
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
                .onChange(of: outer.size.height) { _, height in scroll.viewport = height }
                .onChange(of: showing) { _, id in
                    guard let id else { return }
                    showing = nil
                    show(call: id)
                }
                .onChange(of: ids.first) { old, _ in keepTop(old) }
                .overlay(alignment: .bottom) { JumpOverlay(floating: floating) { toEnd() } }
                // Clipped: a card the next prompt pushes up slides out under the list's top, not over the header.
                .overlay(alignment: .top) { StickyOverlay(store: store, floating: floating) { pinToTop($0) }.clipped() }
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
            showCall: { id in show(call: id) },
            openLink: openLink,
            openAgent: openAgent,
            reveal: { [store] in store.reveals[$0] })
    }

    /// What a scroll to the end lands on: the last row, which holds the room under the rows and the end marker. A lazy
    /// stack scrolls only to its own rows, and the last one isn't built once the list is scrolled far from it.
    private var endId: String { transcriptRows.ids.list.last ?? Self.emptyEndId }
    private static let emptyEndId = "end"

    /// The list's padding, then the end.
    private var end: some View {
        VStack(alignment: .leading, spacing: 0) {
            Color.clear.frame(height: ListPadding.bottom)
            marker(RowFrame.end)
        }
    }

    // MARK: Scrolling

    /// Rows moved: the jump pill and the sticky card follow, and the list keeps to the tail if it was there.
    private func laidOut(_ frames: [RowFrame]) {
        if let start = scroll.start, !frames.isEmpty {
            scroll.start = nil
            scroll.settled = true
            scroll.following = false
            scroll.proxy?.scrollTo(start, anchor: .top)
            return
        }
        noteSend()
        let viewport = scroll.viewport
        let end = frames.first { $0.ix == RowFrame.end }
        let distance = end.map { $0.minY - viewport } ?? .infinity
        let moved = shift(frames)
        scroll.distance = distance
        if distance <= 2 && !scroll.settled { settle() }
        if !scroll.dragging && distance <= 2 { scroll.following = true }
        // Measured where the rows moved rather than foretold at the snap: a snap lands a frame or more later, by
        // however far the end then is. Lifted in the update that moved them, so no frame shows the jump.
        if scroll.following && !scroll.dragging && moved < -1 { rise(by: -moved) }
        // Rows grew under a list that keeps to its end: it's back there below, so the pill stays as it was.
        // The end above the viewport's bottom: the viewport grew as the keyboard went down.
        let snaps = scroll.following && abs(distance) > 2 && !scroll.dragging && !scroll.gliding
        let showJump = snaps || scroll.following && scroll.gliding ? floating.jump : jumpVisibility(wasShown: floating.jump, distance: distance)
        if showJump != floating.jump { floating.jump = showJump }
        updateSticky(frames)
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
        if moving { left() }
    }

    /// The list moved off the end by the user's doing: it follows the tail again once they bring it back.
    private func left() {
        scroll.gliding = false
        scroll.following = false
    }

    /// A prompt went out: the chat goes back to its end, rising there once the prompt's row lands. Read off the store
    /// wherever the list next looks rather than on a change: its row can land in the same update as the send, and
    /// a change handler runs after that update has laid the row out.
    private func noteSend() {
        let sends = store.sends + store.steers
        defer { scroll.sends = sends }
        guard let seen = scroll.sends, sends != seen else { return }
        scroll.following = true
        scroll.sentAt = Date.timeIntervalSinceReferenceDate
    }

    /// Rows landed soon after a send and the list jumped to its end: they're drawn where they were and rise from
    /// there, the prompt from behind the composer, as one push. Another landing midway adds to what's left of the rise.
    private func rise(by distance: CGFloat) {
        let now = Date.timeIntervalSinceReferenceDate
        guard !reduceMotion, now - scroll.sentAt < Self.landing else { return }
        let from = lift.y(now) + distance
        guard from < scroll.viewport else { return }
        lift.from = from
        lift.at = now
        lift.moving = true
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(Lift.duration))
            if lift.at == now { lift.moving = false }
        }
    }

    /// How far the rows on screen moved since the last layout: the first row built in both, as rows under it can grow.
    private func shift(_ frames: [RowFrame]) -> CGFloat {
        let rows = frames.filter { $0.ix != RowFrame.end && $0.ix != RowFrame.top }
        defer { scroll.rowsSeen = Dictionary(rows.map { ($0.ix, $0.minY) }, uniquingKeysWith: { a, _ in a }) }
        guard let row = rows.min(by: { $0.ix < $1.ix }), let was = scroll.rowsSeen[row.ix] else { return 0 }
        return row.minY - was
    }

    /// How long after a send rows landing still rise.
    private static let landing: Seconds = 1

    private func toEnd() {
        // The pill isn't on the list, so a tap on it leaves a flick's momentum running under the glide: halt it first.
        halted = true
        Task { @MainActor in
            halted = false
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

    // MARK: Sticky prompt

    private func updateSticky(_ frames: [RowFrame]) {
        let rows = store.session.rows
        let built = frames.filter { $0.ix >= 0 && $0.ix < rows.count }.sorted { $0.ix < $1.ix }
        let viewport = scroll.viewport
        let shown = built.filter { $0.maxY > 0 && $0.minY < viewport }
        // Rows built but none on screen: frames from before the lazy stack corrected its estimates, so keep the card.
        if shown.isEmpty && !built.isEmpty { return }
        guard let top = shown.first, let ix = Sticky.stuck(rows, top: top.ix, offset: Double(max(-top.minY, 0))) else {
            if floating.stuck != nil { floating.stuck = nil }
            return
        }
        let next = Sticky.nextPrompt(rows, top: top.ix).flatMap { n in built.first { $0.ix == n } }
        let shift = Sticky.pushed(bottom: Sticky.marginTop + StickyPrompt.height, next: next.map { Double($0.minY) }).rounded()
        let now = Stuck(row: ix, shift: shift)
        if now != floating.stuck { floating.stuck = now }
    }

    private func pinToTop(_ id: String) {
        scroll.following = false
        withAnimation(reduceMotion ? nil : .timingCurve(0.22, 1, 0.36, 1, duration: Glide.duration)) {
            scroll.proxy?.scrollTo(id, anchor: .top)
        }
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

/// How far below their place the rows are drawn while they rise after a send. Its own object, read by `Lifted`
/// alone: a change redraws that, not the list.
@MainActor
@Observable
final class Lift {
    static let duration: Seconds = 0.4
    var from: CGFloat = 0
    var at: Seconds = -.infinity
    var moving = false

    /// easeOutCubic from `from` to 0.
    func y(_ now: Seconds) -> CGFloat {
        let left = 1 - min(max(now - at, 0) / Self.duration, 1)
        return from * left * left * left
    }
}

/// Timed by hand, not by an animation: one would also carry the snap to the end that lands in the same update, and
/// the lift and the snap must show in the same frame or the rows jump for one.
private struct Lifted: ViewModifier {
    let lift: Lift

    func body(content: Content) -> some View {
        TimelineView(.animation(paused: !lift.moving)) { context in
            content.visualEffect { [y = lift.y(context.date.timeIntervalSinceReferenceDate)] content, _ in content.offset(y: y) }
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

/// The prompt card over the list's top; its own view, so only it reads the session for the prompt.
@MainActor
private struct StickyOverlay: View {
    let store: ChatStore
    let floating: Floating
    let tap: (_ id: String) -> Void

    var body: some View {
        ZStack(alignment: .top) {
            if let stuck = floating.stuck {
                // Pushed out with the card: left behind, it would hide the prompt pushing it.
                LinearGradient(stops: [.init(color: Palette.bg.color, location: 0.6), .init(color: Palette.bg.color.opacity(0), location: 1)], startPoint: .top, endPoint: .bottom)
                    .frame(height: 80)
                    .offset(y: stuck.shift)
                    .opacity(max(0, 1 + stuck.shift / (Sticky.marginTop + StickyPrompt.height)))
                    .allowsHitTesting(false)
                card(stuck)
            }
        }
        .animation(.easeOut(duration: 0.22), value: floating.stuck?.row)
    }

    @ViewBuilder
    private func card(_ stuck: Stuck) -> some View {
        let session = store.session
        if session.rows.indices.contains(stuck.row), case .prompt(let turn) = session.rows[stuck.row],
            let prompt = session.transcript.turns[turn].prompt
        {
            let (text, images) = splitImages(prompt.text)
            let id = session.ids[stuck.row]
            StickyPrompt(text: text, images: images.count, at: prompt.at, shift: stuck.shift) { tap(id) }
        }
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
