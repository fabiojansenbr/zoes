import ChatModel
import DesignSystem
import MarkdownView
import SwiftUI

/// What a row asks of the chat when tapped.
@MainActor
struct RowActions {
    var retry: (_ pending: Int) -> Void = { _ in }
    var sendNow: () -> Void = {}
    var retryTurn: (_ turn: Int) -> Void = { _ in }
    /// Asks what taking the chat back to before the prompt at this item seq would do.
    var editFrom: (_ itemSeq: Int) -> Void = { _ in }
    /// Opens what a reply changed and what the agent did in it.
    var showDetails: (TurnRef) -> Void = { _ in }
    /// Opens the details of the reply holding a call, at that call.
    var showCall: (_ id: String) -> Void = { _ in }
    var openLink: (MarkdownLink) -> Void = { _ in }
    /// Opens the screen of the sub-agent a call spawned.
    var openAgent: (_ callId: String) -> Void = { _ in }
    /// Where a streaming message's reveal is, read by the text it lets out alone.
    var reveal: (_ message: String) -> Reveal? = { _ in nil }
}

/// One transcript row, redrawn only when what it shows changes.
@MainActor
struct RowView: View, Equatable {
    let item: RowItem
    let provider: String
    let actions: RowActions

    nonisolated static func == (a: RowView, b: RowView) -> Bool {
        a.item == b.item && a.provider == b.provider
    }

    var body: some View {
        let _ = BodyCount.hit("RowView")
        if case .hidden = item.content {
            Color.clear.frame(height: 0)
        } else {
            content
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, item.gap)
        }
    }

    @ViewBuilder
    private var content: some View {
        switch item.content {
        case .hidden: EmptyView()
        case .prompt(let p): PromptBubble(text: p.text, images: p.images, at: p.at, editFrom: p.edit.map { seq in { actions.editFrom(seq) } })
        case .speaker(let who): SpeakerRow(who: who, provider: provider)
        case .failed(let calls):
            ForEach(calls, id: \.id) { call in
                if let agent = call.agent { SubAgentRow(call: call, agent: agent, provider: provider) { actions.openAgent(call.id) } }
            }
        case .notice(let label, let call): NoticeRow(label: label) { if let call { actions.showCall(call) } }
        case .note(let text, let error): NoteRow(text: text, error: error)
        case .tasks(let todos): TasksCard(todos: todos)
        case .text(let t): TextRow(text: t, reveal: actions.reveal, onLink: actions.openLink)
        case .question(let asked): QuestionMarker(question: asked)
        case .page(let page): PageRow(page: page)
        case .compacted(let auto): CompactedRow(auto: auto)
        case .end(let end): EndRow(end: end, actions: actions)
        case .live(let live): LiveRow(live: live) { if let details = live.details { actions.showDetails(details) } }
        case .working: Text("Sending…").font(ChatFont.fold).foregroundStyle(Palette.text2.color).shimmer().padding(.top, 6)
        case .pending(let p): PendingBubble(pending: p, actions: actions)
        }
    }
}

/// A ring with an arc turning once a second, redrawn at most 20 times a second.
@MainActor
struct RingSpinner: View {
    var size: CGFloat = 12
    var tint: Token = Palette.accent
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Group {
            if reduceMotion {
                ring(turn: 0)
            } else {
                TimelineView(.animation(minimumInterval: 1.0 / 20)) { context in
                    ring(turn: context.date.timeIntervalSinceReferenceDate.truncatingRemainder(dividingBy: 1))
                }
            }
        }
        .frame(width: size, height: size)
    }

    private func ring(turn: Double) -> some View {
        ZStack {
            Circle().stroke(Palette.line2.color, lineWidth: 1.5)
            Circle().trim(from: 0, to: 0.3).stroke(tint.color, style: StrokeStyle(lineWidth: 1.5, lineCap: .round))
                .rotationEffect(.degrees(turn * 360))
        }
    }
}
