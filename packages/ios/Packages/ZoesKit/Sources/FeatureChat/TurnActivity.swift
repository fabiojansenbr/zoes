import ChatModel
import DesignSystem
import Domain
import SwiftUI
import Wire

/// Why a turn that edited files shows no Changes.
struct TurnNote {
    let text: String
    var retry: (() -> Void)?
}

/// A reply's reads, edits, commands and results, in the order they ran.
@MainActor
struct TurnActivity: View {
    let work: TurnWork
    let provider: String
    let cwd: String
    /// The work tree Changes names its files in.
    let top: String
    let note: TurnNote?
    /// The call to bring into view, opened.
    let call: String?
    /// Opens a file in Changes; nil when the turn has none to show, so an edit opens its own diff here.
    let showFile: ((_ path: String) -> Void)?
    let openAgent: (_ callId: String) -> Void
    @State private var open: Set<String> = []
    @State private var flash: String?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let items = ActivityItem.items(work)
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    summary
                    if let note {
                        HStack(spacing: Space.m) {
                            Text(note.text).font(Typography.footnote).foregroundStyle(Palette.text2.color)
                            if let retry = note.retry {
                                Spacer(minLength: 0)
                                Button("Retry", action: retry).buttonStyle(ActionButtonStyle(.secondary, shape: .capsule))
                            }
                        }
                        .padding(.bottom, Space.l)
                    }
                    ForEach(items) { item in
                        row(item, last: item == items.last).flash(flash == item.id).id(item.id)
                    }
                }
                .padding(.horizontal, Space.l)
                .padding(.bottom, Space.xl)
            }
            .task {
                guard let call, let item = items.first(where: { $0.holds(call) }) else { return }
                if let key = item.fold(of: call) { open.insert(key) }
                proxy.scrollTo(item.id, anchor: .center)
                flash = item.id
            }
        }
        .background(Palette.bg.color)
    }

    private var summary: some View {
        let calls = work.steps.count { $0.block.call != nil }
        return HStack {
            Text(calls == 0 ? "Activity" : "\(calls) tool call\(calls == 1 ? "" : "s")").font(Typography.callout.weight(.semibold)).foregroundStyle(Palette.text.color)
            Spacer()
            Group {
                if work.live, let start = work.start {
                    Ticking { now in Text("\(TimeText.elapsed(seconds: max(now - start, 0) / 1000)) so far") }
                } else if work.ms > 0 {
                    Text("\(TimeText.elapsed(seconds: work.ms / 1000)) total")
                }
            }
            .font(Typography.footnote).monospacedDigit().foregroundStyle(Palette.text2.color)
        }
        .padding(.vertical, Space.m)
    }

    @ViewBuilder
    private func row(_ item: ActivityItem, last: Bool) -> some View {
        switch item {
        case .thought(let id, let label, let text, let live):
            Stop(icon: .thought, last: last) {
                FoldLine(open: open.contains(id), toggle: { toggle(id) }) { Text(label).fontWeight(.medium).shimmer(live) }
                if open.contains(id) {
                    let lines = thinkingLines(text, live: live)
                    Text((lines.lines + [lines.moreLabel].compactMap(\.self)).joined(separator: "\n"))
                        .font(Typography.footnote).foregroundStyle(Palette.text2.color).textSelection(.enabled)
                }
            }
        case .files(_, let edited, let calls):
            let paths = ActivityItem.paths(calls)
            Stop(icon: edited ? .edit : .read, last: last) {
                title("\(edited ? "Edited" : "Read") \(paths.count == 1 ? "file" : "\(paths.count) files")")
                ForEach(paths, id: \.path) { file in
                    if edited { edit(file, calls, key: item.fold(file.path)) } else { read(file.path, calls, key: item.fold(file.path)) }
                }
            }
        case .call(_, let call):
            if let agent = call.agent {
                Stop(icon: .task, last: last) { SubAgentRow(call: call, agent: agent, provider: provider) { openAgent(call.id) } }
            } else {
                let tool = ToolSummary.of(call)
                Stop(icon: tool.icon, failed: call.status == .failed, last: last) { step(call, tool) }
            }
        }
    }

    @ViewBuilder
    private func read(_ path: String, _ calls: [Call], key: String) -> some View {
        let outputs = calls.filter { $0.kind == .read(path: path) }.compactMap(\.output).filter { !$0.allSatisfy(\.isWhitespace) }
        if outputs.isEmpty {
            result(relative(path))
        } else {
            FoldLine(open: open.contains(key), toggle: { toggle(key) }) {
                Text(relative(path)).font(Typography.footnote).foregroundStyle(Palette.text2.color).lineLimit(2).truncationMode(.middle)
            }
        }
        if open.contains(key) {
            ForEach(Array(outputs.enumerated()), id: \.offset) { _, output in
                ToolOutput(command: nil, lines: DetailLines.output(output), failed: false).codeCard()
            }
        }
    }

    @ViewBuilder
    private func edit(_ file: (path: String, added: Int, removed: Int), _ calls: [Call], key: String) -> some View {
        let path = relative(file.path)
        let diffs = calls.compactMap(editDiff).filter { $0.path == file.path }
        let isOpen = open.contains(key)
        Button {
            Haptics.tap()
            if let showFile { showFile(path) } else { toggle(key) }
        } label: {
            HStack(spacing: Space.s) {
                FileTypeIcon(path, size: 16)
                Text(FileText.baseName(path)).font(TextStyle.groupHeader.weight(.regular).font).foregroundStyle(Palette.text.color).lineLimit(1).truncationMode(.middle)
                Spacer(minLength: Space.s)
                DiffStat(added: file.added, removed: file.removed)
                if showFile != nil || !diffs.isEmpty {
                    Image(systemName: showFile == nil && isOpen ? "chevron.down" : "chevron.right").font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Palette.text3.color)
                }
            }
            .frame(minHeight: HitTarget.minimum)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(showFile == nil && diffs.isEmpty)
        .accessibilityHint(showFile == nil ? "" : "Shows its changes")
        if showFile == nil, isOpen {
            ForEach(Array(diffs.enumerated()), id: \.offset) { _, d in ChatDiff(lines: d.diff.lines).codeCard() }
        }
    }

    @ViewBuilder
    private func step(_ call: Call, _ tool: ToolSummary) -> some View {
        let output = call.output.flatMap { $0.allSatisfy(\.isWhitespace) ? nil : $0 }
        let shell = tool.icon == .bash
        let failed = call.status == .failed
        // A failure shows why at once.
        let key = failed ? "\(call.id)#shut" : call.id
        let isOpen = open.contains(key) != failed
        FoldLine(open: isOpen, toggle: output == nil ? nil : { toggle(key) }) {
            HStack(spacing: Space.s) {
                Text(shell ? Self.ran(call) : tool.verb).fontWeight(.medium).shimmer(call.status == .running && work.live)
                if call.status == .running { RingSpinner(size: 12) }
                if case .count(let text) = tool.outcome { Text(text).font(Typography.footnote).foregroundStyle(Palette.text3.color) }
            }
        }
        if shell {
            Text(tool.arg).font(Typography.footnote.monospaced().weight(.medium)).foregroundStyle(Palette.text.color).textSelection(.enabled)
                .padding(Space.m).frame(maxWidth: .infinity, alignment: .leading)
                .background(Palette.fill2.color, in: RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
        } else if !tool.arg.isEmpty {
            result(tool.arg)
        }
        if isOpen, let output { ToolOutput(command: nil, lines: DetailLines.output(output), failed: failed).codeCard() }
        if shell, call.status == .ok {
            HStack(spacing: 6) {
                Seal(size: 14)
                Text(BackgroundTray.lastLine(output) ?? "Done").lineLimit(1)
                if let ms = call.durationMs, ms >= 1000 { Text("· \(TimeText.elapsed(seconds: ms / 1000))").foregroundStyle(Palette.text3.color).fixedSize() }
            }
            .font(Typography.footnote).foregroundStyle(Palette.text2.color)
        }
    }

    static func ran(_ call: Call) -> String {
        switch call.status {
        case .running: "Running command"
        case .failed: "Command failed"
        case .ok: "Ran command"
        }
    }

    private func title(_ text: String) -> some View {
        Text(text).font(Typography.callout.weight(.medium)).foregroundStyle(Palette.text.color).frame(minHeight: 28)
    }

    private func result(_ text: String) -> some View {
        Text(text).font(Typography.footnote).foregroundStyle(Palette.text2.color).lineLimit(2).truncationMode(.middle).textSelection(.enabled)
    }

    private func relative(_ path: String) -> String { FileText.named(path, cwd: cwd, top: top) ?? path }

    private func toggle(_ id: String) {
        withAnimation(reduceMotion ? nil : .snappy(duration: 0.2)) {
            if open.remove(id) == nil { open.insert(id) }
        }
    }
}

/// A stop on the timeline: its icon on the rail, and what happened there.
@MainActor
private struct Stop<Content: View>: View {
    let icon: Icon
    var failed = false
    let last: Bool
    @ViewBuilder let content: Content

    var body: some View {
        HStack(alignment: .top, spacing: Space.m) {
            icon.image(size: 15).font(.system(size: 13, weight: .medium))
                .foregroundStyle((failed ? Palette.red : Palette.text2).color)
                .frame(width: 32, height: 32)
                .background((failed ? Palette.redBackground : Palette.fill2).color, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: Space.xs) { content }
                .padding(.top, 2)
                .padding(.bottom, Space.xl)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .background(alignment: .topLeading) {
            if !last { Palette.line.color.frame(width: 1).padding(.top, 38).padding(.bottom, 6).padding(.leading, 15.5) }
        }
    }
}

/// The first line of a stop that opens to more.
@MainActor
private struct FoldLine<Label: View>: View {
    let open: Bool
    let toggle: (() -> Void)?
    @ViewBuilder let label: Label

    var body: some View {
        Button {
            Haptics.tap()
            toggle?()
        } label: {
            HStack(spacing: Space.s) {
                label
                Spacer(minLength: 0)
                if toggle != nil {
                    Image(systemName: "chevron.down").font(.system(size: 11, weight: .semibold)).foregroundStyle(Palette.text3.color).rotationEffect(.degrees(open ? 0 : -90))
                }
            }
            .font(Typography.callout).foregroundStyle(Palette.text.color)
            .frame(minHeight: 28)
            .contentShape(Rectangle().inset(by: -8))
        }
        .buttonStyle(.plain)
        .disabled(toggle == nil)
        .accessibilityValue(toggle == nil ? "" : open ? "Expanded" : "Collapsed")
    }
}
