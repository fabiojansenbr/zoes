import ChatModel
import DesignSystem
import Domain
import MarkdownView
import Stores
import SwiftUI

/// One sub-agent as it works: who spawned it, how long it ran, what it's on now, its prompt, each step as it lands and
/// what it reported.
@MainActor
struct SubAgentScreen: View {
    let store: ChatStore
    let callId: String
    let openAgent: (_ callId: String) -> Void
    let openLink: (MarkdownLink) -> Void
    /// Goes back to the chat at the call the sub-agent was spawned under.
    var showInChat: () -> Void = {}
    /// Off for gallery scenes, which have no Mac to tell.
    var live = true
    @State private var open: Set<String> = []

    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let found = subAgent(store.session.transcript, callId)
        VStack(spacing: 0) {
            ScreenBar(back: { dismiss() }) {
                Text(found.map { Agent.name($0.1) } ?? "Agent").font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text.color).lineLimit(1)
            } trailing: {
                if found != nil {
                    Button("Show in chat", action: showInChat).buttonStyle(ActionButtonStyle(.secondary, size: .small, shape: .capsule))
                }
            }
            if let (call, agent, _) = found {
                page(call, agent)
            } else if store.whole {
                EmptyState("This agent isn't in the chat any more", mood: .stuck).frame(maxHeight: .infinity)
            } else {
                // Each page that comes in folds in an earlier first turn, which looks again.
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
                    .task(id: store.session.transcript.turns.first?.id) { store.seek(callId) }
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .screenBackground()
        .hidesNavigationBar()
        .viewed(store, live: live)
    }

    private func page(_ call: Call, _ agent: SubAgent) -> some View {
        let mark = Agent.mark(call, agent)
        let running = call.status == .running
        let steps = Agent.steps(agent)
        return ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                Ticking { now in
                    HStack(spacing: Space.s) {
                        stat(TimeText.elapsed(seconds: AgentMap.ranMs(call, now) / 1000), running ? "so far" : "ran for")
                        stat(agent.tokens == 0 ? "—" : AgentMap.short(agent.tokens), "tokens")
                        stat("\(AgentMap.calls(agent))", "tool calls")
                    }
                }
                if running, let latest = Agent.latest(agent) {
                    let (tool, arg) = AgentMap.step(latest)
                    HStack(spacing: 6) {
                        StatusGlyph(.working, size: 11)
                        Text("Now").font(.system(size: 14, weight: .medium))
                        Text("\(tool) \(arg)").font(.system(size: 14, design: .monospaced)).lineLimit(1).truncationMode(.middle)
                    }
                    .foregroundStyle(Palette.text.color)
                    .padding(.horizontal, Space.m)
                    .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
                    .cardBackground(Palette.fill2, radius: 10)
                    .padding(.top, Space.l)
                }
                if let brief = Agent.brief(agent) {
                    section("Prompt")
                    ClippedText(lines: Agent.briefLines, estimate: Agent.lineCount(brief)) {
                        Text(brief).font(.system(size: 15)).lineSpacing(24 - 15 * 1.19).foregroundStyle(Palette.text.color)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .padding(Space.m)
                    .cardBackground()
                }
                section("Steps", count: AgentMap.calls(agent))
                VStack(alignment: .leading, spacing: Space.xs) {
                    ForEach(Array(steps.enumerated()), id: \.offset) { _, block in
                        step(block)
                    }
                }
                if !running, let report = Agent.report(call, agent) {
                    section(mark == .failed ? "Error" : "Report")
                    Group {
                        if mark == .failed {
                            Text(report).font(ChatFont.mono).foregroundStyle(Palette.red.color).textSelection(.enabled)
                        } else {
                            MarkdownView(report, style: .compact, onLink: openLink)
                        }
                    }
                    .padding(Space.l)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .cardBackground(mark == .failed ? Palette.redBackground : Palette.surface)
                }
            }
            .padding(.horizontal, Space.l)
            .padding(.top, Space.xs)
            .padding(.bottom, Space.xl)
        }
    }

    @ViewBuilder
    private func step(_ block: Block) -> some View {
        switch block {
        case .tool(let c):
            if let a = c.agent {
                SubAgentRow(call: c, agent: a, provider: store.provider) { openAgent(c.id) }
            } else {
                ToolRow(call: c, tool: ToolSummary.of(c), background: false, open: open.contains(c.id)) {
                    if open.remove(c.id) == nil { open.insert(c.id) }
                }
            }
        case .text(let m):
            Text(m.text).font(ChatFont.small).foregroundStyle(Palette.text2.color).lineLimit(3)
        default:
            EmptyView()
        }
    }

    private func section(_ title: String, count: Int? = nil) -> some View {
        HStack(spacing: 6) {
            Text(title).foregroundStyle(Palette.text2.color)
            if let count { Text("\(count)").foregroundStyle(Palette.text3.color) }
        }
        .font(.system(size: 14, weight: .semibold))
        .padding(.top, Space.section)
        .padding(.bottom, Space.s)
        .padding(.horizontal, Space.xs)
    }

    private func stat(_ value: String, _ label: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(value).font(.system(size: 17, weight: .semibold)).monospacedDigit().foregroundStyle(Palette.text.color)
            Text(label).font(.system(size: 13)).foregroundStyle(Palette.text2.color)
        }
        .padding(.horizontal, Space.m)
        .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
        .cardBackground()
    }
}
