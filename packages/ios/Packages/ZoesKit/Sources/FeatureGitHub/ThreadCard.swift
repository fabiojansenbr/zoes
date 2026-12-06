import ChatModel
import DesignSystem
import Domain
import MarkdownView
import SwiftUI
import Wire

@MainActor
struct ThreadCard: View {
    let thread: ReviewThread
    let now: Int
    let file: Route
    let offline: Bool
    var sent = false
    var provider: String?
    var send: (title: String, action: () -> Void)?
    let reply: () -> Void
    let resolve: (Bool) -> Void
    @Environment(\.openURL) private var openURL

    private var state: ThreadState { ThreadState(thread, sent: sent) }

    private var sendable: (title: String, action: () -> Void)? { state == .open ? send : nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            NavigationLink(value: file) {
                VStack(alignment: .leading, spacing: 0) {
                    header
                    let hunk = hunkLines
                    if !hunk.isEmpty && !thread.resolved {
                        HunkBox(lines: hunk).overlay(alignment: .bottom) { RowSeparator(inset: 0) }
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint("Opens the file")
            VStack(alignment: .leading, spacing: Space.m) {
                ForEach(Array((thread.resolved ? Array(thread.comments.prefix(1)) : thread.comments).enumerated()), id: \.offset) { _, c in
                    comment(c)
                }
            }
            .padding(Space.m)
            actions.padding(EdgeInsets(top: 0, leading: Space.m, bottom: Space.s, trailing: Space.m))
        }
        .clipShape(RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
        .cardBackground()
        .opacity(thread.resolved ? 0.7 : 1)
        .contextMenu {
            if let sendable { Button(sendable.title, systemImage: "paperplane", action: sendable.action).disabled(offline) }
            Button("Reply", systemImage: "arrowshape.turn.up.left", action: reply)
            Button(thread.resolved ? "Unresolve" : "Resolve", systemImage: thread.resolved ? "arrow.uturn.backward" : "checkmark") {
                resolve(!thread.resolved)
            }
            .disabled(offline)
        }
    }

    private var hunkLines: [HunkLines.Line] {
        HunkLines.numbered(FixPrompt.hunkTail(thread.comments.first?.hunk), endingAt: thread.line, left: thread.left == true)
    }

    private var header: some View {
        HStack(spacing: Space.s) {
            FileTypeIcon(thread.path, size: 14)
            Text("\(Text(thread.path))\(Text(thread.line.map { ":\($0)" } ?? "").foregroundStyle(Palette.text3.color))")
                .font(.system(size: 13, weight: .medium, design: .monospaced))
                .foregroundStyle(Palette.text2.color)
                .lineLimit(1)
                .truncationMode(.head)
            Spacer(minLength: 0)
            if thread.outdated { PrPill(text: "Outdated", tone: .quiet) }
            switch state {
            case .resolved: PrPill(text: "Resolved", tone: .success)
            case .sent: PrPill(text: "Fixing", tone: .waiting)
            case .replied: PrPill(text: "Replied", tone: .quiet)
            case .open: EmptyView()
            }
        }
        .padding(.horizontal, Space.m)
        .frame(maxWidth: .infinity, minHeight: 36, alignment: .leading)
        .background(Palette.fill2.color)
        .overlay(alignment: .bottom) { RowSeparator(inset: 0) }
    }

    private func comment(_ c: ThreadComment) -> some View {
        HStack(alignment: .top, spacing: 10) {
            CommentAvatar(author: c.author)
            VStack(alignment: .leading, spacing: 3) {
                Text("\(Text(c.author).fontWeight(.semibold).foregroundStyle(Palette.text.color)) · \(TimeText.ago(ms: c.at * 1000, now: now * 1000))")
                    .textStyle(.meta)
                    .foregroundStyle(Palette.text2.color)
                MarkdownView(c.body, style: .compact) { link in
                    if case .web(let url) = link { openURL(url) }
                }
                .lineLimit(thread.resolved ? 2 : nil)
            }
        }
    }

    @ViewBuilder
    private var actions: some View {
        FlexRow {
            Button("Reply", action: reply).buttonStyle(.action(.secondary, size: .small, fullWidth: true)).flex(1)
            if thread.resolved {
                Button("Unresolve") { resolve(false) }.buttonStyle(.action(.secondary, size: .small, fullWidth: true)).disabled(offline).flex(1)
            } else {
                Button("Resolve") { resolve(true) }.buttonStyle(.action(.secondary, size: .small, fullWidth: true)).disabled(offline).flex(1)
            }
            if let sendable {
                Button(action: sendable.action) {
                    HStack(spacing: 6) {
                        if let provider { AgentTile(provider, size: 16) }
                        Text(sendable.title)
                    }
                }
                .buttonStyle(.action(.primary, size: .small, fullWidth: true))
                .disabled(offline)
                .flex(1.75)
            }
        }
    }
}
