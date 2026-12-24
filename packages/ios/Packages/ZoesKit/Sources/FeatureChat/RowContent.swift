import ChatModel
import Domain
import Foundation
import Wire

/// One row as it draws: what it shows, worked out from the session alone so a row redraws only when this changes.
struct RowItem: Identifiable, Hashable, Sendable {
    let id: String
    let gap: Double
    let content: RowContent
}

enum RowContent: Hashable, Sendable {
    /// The agent's work, which the reply's details show.
    case hidden
    case prompt(PromptContent)
    case speaker(String)
    /// Sub-agents that failed, which the reply may not mention.
    case failed([Call])
    /// What finished in the background; `call` is the first, which a tap shows.
    case notice(label: String, call: String?)
    case note(text: String, error: Bool)
    case tasks([Todo])
    case text(TextContent)
    case question(AskedQuestion)
    case page(PageContent)
    case compacted(auto: Bool)
    case end(EndContent)
    case live(LiveContent)
    case working
    case pending(PendingContent)
}

/// A page `html_render` showed: its document when the agent passed one, else the file it names.
struct PageContent: Hashable, Sendable {
    var id: String
    var title: String
    var html: String
    var path: String
    /// The last write or edit of `path`, so the page reads its file again after one.
    var revision = ""
    /// Whether the page runs in the row; a file the agent wrote runs only once opened.
    var inline = true
}

struct PromptContent: Hashable, Sendable {
    var text: String
    var images: [String]
    var at: Int
    /// The item seq Edit from here takes the chat back to before; none when it isn't offered.
    var edit: Int?
}

struct TextContent: Hashable, Sendable {
    var message: String
    var text: String
    /// Where `text` starts in the message, in UTF-8 bytes.
    var offset: Int
    /// The first block of a plan that doesn't open on its own heading.
    var planHeader: Bool
    /// The message is still letting this block out; `RowActions.reveal` says how far, so the row doesn't change per chunk.
    var revealing: Bool
}

enum EndContent: Hashable, Sendable {
    case interrupted(String, details: TurnRef?)
    case failed(String, details: TurnRef?)
    case done(Footer?)
}

struct Footer: Hashable, Sendable {
    var answer: String
    /// The turn whose prompt a retry sends again.
    var retry: Int?
    /// The reply, when it has changes or activity to look into.
    var details: TurnRef?
    var stats: String
}

struct LiveContent: Hashable, Sendable {
    var who: String
    var model: String
    var live: Live
    /// When the reply began, Unix ms, so the elapsed time ticks without the row being rebuilt.
    var start: Int?
    var details: TurnRef?

    func label(now: Int) -> String {
        if case .working(_, let background) = live, let start {
            return liveLabel(who, model, .working(secs: max(now - start, 0) / 1000, background: background))
        }
        return liveLabel(who, model, live)
    }
}

struct PendingContent: Hashable, Sendable {
    enum SendNow: Hashable, Sendable {
        case offer, sending
    }

    var id: Int
    var text: String
    var images: [String]
    var delivery: Delivery
    /// Under the last steer the agent hasn't taken: when it will.
    var waiting: String?
    var sendNow: SendNow?
}

/// Builds the rows the list shows, one at a time, as the list asks for them.
struct RowBuilder {
    let session: Session
    let provider: String
    let model: String
    let ask: Bool?
    let stopping: Bool
    let reveals: [String: Reveal]
    let canSendNow: Bool
    let now: Int
    /// The chat's turns, for Edit from here and what each turn changed.
    let checkpoints: Checkpoints
    /// A prompt may offer Edit from here.
    let rewinds: Bool
    /// The chat's folder, which relative paths in it are under.
    let tree: String?

    init(
        session: Session, provider: String, model: String?, ask: Bool?, stopping: Bool, reveals: [String: Reveal] = [:],
        canSendNow: Bool, now: Int, checkpoints: Checkpoints = Checkpoints(), rewinds: Bool = false, tree: String? = nil
    ) {
        self.session = session
        self.provider = provider
        self.model = model.map(modelName) ?? ""
        self.ask = ask
        self.stopping = stopping
        self.reveals = reveals
        self.canSendNow = canSendNow
        self.now = now
        self.checkpoints = checkpoints
        self.rewinds = rewinds
        self.tree = tree
    }

    var t: Transcript { session.transcript }
    var who: String { AgentName.who(provider) }

    /// The agent's work stays out of the chat, but for its tasks and a sub-agent that failed.
    func visible(_ row: Row) -> Bool {
        if case .tasks = row { return true }
        return shown(t, row, foldOpen: false)
    }

    func item(_ ix: Int) -> RowItem {
        let row = session.rows[ix]
        let id = session.ids[ix]
        guard visible(row) else { return RowItem(id: id, gap: 0, content: .hidden) }
        let prev = session.rows[..<ix].lastIndex(where: visible)
        return RowItem(id: id, gap: gap(prev, row, ix), content: content(row, id))
    }

    private func gap(_ prev: Int?, _ row: Row, _ ix: Int) -> Double {
        if case .fold = row { return prev == nil ? 16 : 18 }
        if case .phase = row { return 8 }
        let gap = topGap(prev.map { session.rows[$0] }, row)
        // Text on either side of work left out reads as paragraphs of one message.
        return prev == ix - 1 ? gap : max(gap, 10)
    }

    private func details(_ turn: Int) -> TurnRef? {
        guard let ref = TurnRef(t, holding: turn), TurnWork(t, ref, checkpoints: checkpoints)?.hasDetails == true else { return nil }
        return ref
    }

    /// The last write or edit of the file `path` names, by its place in the chat's folder.
    private func revision(of path: String) -> String? {
        lastWrite(to: path, in: t, assets: true) { p in tree.flatMap { FileText.linked(p, from: "", tree: $0) } ?? p }
    }

    func content(_ row: Row, _ id: String) -> RowContent {
        switch row {
        case .prompt(let turn):
            guard let m = t.turns[turn].prompt else { return .hidden }
            let (text, images) = splitImages(m.text)
            return .prompt(PromptContent(text: text, images: images, at: m.at, edit: rewinds ? checkpoints.editable(m.id) : nil))
        case .fold:
            return .speaker(who)
        case .phase(let turn, let blocks):
            return .failed(t.turns[turn].blocks[blocks].compactMap(\.call).filter { $0.agent != nil && $0.status == .failed })
        case .notice(let turn):
            let calls = reported(t, turn)
            return .notice(label: noticeLabel(calls), call: calls.first?.id)
        case .note(let turn, let block):
            guard case .notice(let m, let error) = t.turns[turn].blocks[block] else { return .hidden }
            let first = m.text.split(separator: "\n").first.map(String.init) ?? m.text
            return .note(text: first, error: error)
        case .tasks(let turn, let block):
            guard case .todos(_, let todos) = t.turns[turn].blocks[block] else { return .hidden }
            return .tasks(todos)
        case .text(let turn, let block, let range):
            guard let m = message(t, turn, block) else { return .hidden }
            let utf8 = m.text.utf8
            let text = String(decoding: utf8.dropFirst(range.lowerBound).prefix(range.count), as: UTF8.self)
            let plan = if case .plan = t.turns[turn].blocks[block] { true } else { false }
            return .text(TextContent(message: m.id, text: text, offset: range.lowerBound, planHeader: plan && range.lowerBound == 0 && !text.hasPrefix("#"),
                                     revealing: reveals[m.id]?.reaches(before: range.upperBound) ?? false))
        case .question(let turn, let block):
            guard let call = t.turns[turn].blocks[block].call, let asked = AskedQuestion(call) else { return .hidden }
            return .question(asked)
        case .page(let turn, let block):
            guard let call = t.turns[turn].blocks[block].call else { return .hidden }
            switch call.kind {
            case .page(let title, let html, let path):
                return .page(PageContent(id: call.id, title: title, html: html, path: path, revision: html.isEmpty ? revision(of: path) ?? call.id : ""))
            // An HTML file the agent wrote reads from its file, under its name.
            case .write(let path, _): return .page(PageContent(id: call.id, title: FileText.baseName(path), html: "", path: path, revision: revision(of: path) ?? call.id, inline: false))
            default: return .hidden
            }
        case .compacted(let turn, let block):
            guard case .compacted(_, let auto) = t.turns[turn].blocks[block] else { return .hidden }
            return .compacted(auto: auto)
        case .end(let turn):
            return .end(end(turn))
        case .live(let turn):
            // The ask's card, in the composer's place, already says the agent waits on it.
            if ask != nil && !stopping { return .hidden }
            let reply = folded(t, turn)
            let first = t.turns[reply.lowerBound]
            let start = first.prompt?.at ?? first.blocks.lazy.compactMap(blockAt).first
            return .live(LiveContent(who: who, model: model, live: liveState(t, reply, ask: ask, stopping: stopping, now: now), start: start, details: TurnRef(t, holding: turn)))
        case .working:
            return .working
        case .pending(let i):
            let echoed = session.outgoing.echoed
            guard echoed.indices.contains(i) else { return .hidden }
            let p = echoed[i].pending
            let waiting = session.outgoing.waiting
            let last = waiting.last?.id == p.id
            let afterTurn = session.outgoing.afterTurn.contains { $0.id == p.id }
            let lastCommand = session.outgoing.afterTurn.last?.id == p.id
            let (text, images) = splitImages(p.text)
            return .pending(PendingContent(
                id: p.id, text: text, images: images, delivery: p.delivery,
                waiting: last ? Bubble.waiting(who, waiting.count) : afterTurn ? Bubble.afterTurn(who) : nil,
                sendNow: (last || lastCommand) && canSendNow ? (session.outgoing.sendingNow ? .sending : .offer) : nil))
        }
    }

    func end(_ turn: Int) -> EndContent {
        switch t.turns[turn].end {
        case .failed(let error, _)?:
            return interrupted(error) ? .interrupted(interruptedNotice(who), details: details(turn)) : .failed(error, details: details(turn))
        default:
            guard let reply = reply(t, turn), let f = foldOf(t, turn), !atWorkOn(t, folded(t, f)) else { return .done(nil) }
            let first = t.turns[reply.lowerBound]
            let ms = took(t, reply)
            var stats = [TimeText.elapsed(seconds: ms / 1000)]
            if let at = first.prompt?.at ?? first.blocks.lazy.compactMap(blockAt).first { stats.append(TimeText.clock(ms: at + ms)) }
            return .done(Footer(
                answer: answer(t, reply), retry: first.prompt != nil ? reply.lowerBound : nil, details: details(turn),
                stats: stats.joined(separator: " · ")))
        }
    }
}
