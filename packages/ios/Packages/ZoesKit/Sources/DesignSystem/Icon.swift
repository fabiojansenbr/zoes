import SwiftUI

/// SF Symbols, or the desktop's own outline where SF Symbols has none (worktree, branch).
public enum Icon: String, CaseIterable, Hashable, Sendable {
    case read, edit, write, bash, search, webFetch, task, todo
    case branch, worktree, commit, staged, unstaged, compare, history, tag
    case prOpen, merged, closed, draft, remote
    case plus, chevronRight, chevronDown, chevronLeft, more, close, arrowUp, stop, mic
    case photo, camera, clip, at, slash, gear, sessions, terminal
    case pin, archive, qr, keyboard, laptop, machines, server, refresh, unlink, bell
    case appearance, shieldCheck, shieldBolt, lock, cpu, gauge, target, layers
    case queue, map, automation, copy, quote, trash, discard, folder
    case eye, filter, external, newSession, question, hand, list, tree
    case offline, play, check, phone, thought

    public var systemName: String {
        switch self {
        case .read: "doc.text"
        case .edit: "pencil"
        case .write: "doc.badge.plus"
        case .bash, .terminal: "apple.terminal"
        case .search: "magnifyingglass"
        case .webFetch: "globe"
        case .task, .map: "point.3.connected.trianglepath.dotted"
        case .todo: "checklist"
        case .branch: "branch"
        case .worktree: "worktree"
        case .commit: "commit"
        case .staged: "checkmark.square"
        case .unstaged: "square"
        case .compare: "arrow.up.arrow.down"
        case .history: "clock.arrow.circlepath"
        case .tag: "tag"
        case .prOpen: "prOpen"
        case .merged: "prMerged"
        case .closed: "prClosed"
        case .draft: "prDraft"
        case .remote: "network"
        case .plus: "plus"
        case .chevronRight: "chevron.right"
        case .chevronDown: "chevron.down"
        case .chevronLeft: "chevron.left"
        case .more: "ellipsis"
        case .close: "xmark"
        case .arrowUp: "arrow.up"
        case .stop: "stop.fill"
        case .mic: "mic"
        case .photo: "photo"
        case .camera: "camera"
        case .clip: "paperclip"
        case .at: "at"
        case .slash: "slash.circle"
        case .gear: "gearshape"
        case .sessions: "bubble.left.and.bubble.right"
        case .pin: "pin"
        case .archive: "archivebox"
        case .qr: "qrcode"
        case .keyboard: "keyboard"
        case .server: "server.rack"
        case .laptop: "laptop"
        case .machines: "desktopcomputer.and.macbook"
        case .refresh: "arrow.clockwise"
        case .unlink: "personalhotspot.slash"
        case .bell: "bell"
        case .appearance: "circle.lefthalf.filled"
        case .shieldCheck: "checkmark.shield"
        case .shieldBolt: "bolt.shield"
        case .lock: "lock"
        case .cpu: "cpu"
        case .gauge: "gauge.with.dots.needle.33percent"
        case .target: "scope"
        case .layers: "square.stack.3d.up"
        case .queue: "text.badge.plus"
        case .automation: "timer"
        case .copy: "doc.on.doc"
        case .quote: "quote.opening"
        case .trash: "trash"
        case .discard: "arrow.uturn.backward"
        case .folder: "folder"
        case .eye: "eye"
        case .filter: "line.3.horizontal.decrease"
        case .external: "arrow.up.right.square"
        case .newSession: "square.and.pencil"
        case .question: "questionmark.circle"
        case .hand: "hand.raised"
        case .list: "list.bullet"
        case .tree: "list.bullet.indent"
        case .offline: "wifi.slash"
        case .play: "play"
        case .check: "checkmark"
        case .phone: "iphone"
        case .thought: "lightbulb"
        }
    }

    /// An SF Symbol takes its size from the font: set one with `.font(.system(size:))`.
    @MainActor
    public func image(size: CGFloat) -> Image {
        .named(systemName, size: size)
    }
}
