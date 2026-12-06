import ChatModel
import DesignSystem
import SwiftUI

@MainActor
struct PhaseRow: View {
    let phase: PhaseContent
    let provider: String
    let actions: RowActions

    var body: some View {
        let _ = BodyCount.hit("PhaseRow")
        if phase.lone, let step = phase.steps.first {
            StepView(step: step, phaseLive: phase.live, provider: provider, actions: actions)
        } else {
            VStack(alignment: .leading, spacing: 6) {
                Button {
                    Haptics.tap()
                    actions.toggle(phase.id, true)
                } label: {
                    HStack(spacing: 6) {
                        Text(phase.title).font(.system(size: 14, weight: .semibold)).lineLimit(1)
                            .foregroundStyle((phase.live ? Palette.accent : Palette.text).color)
                            .accentShimmer(phase.live)
                        Text("· \(phase.count) step\(phase.count == 1 ? "" : "s")").font(.system(size: 14)).foregroundStyle(Palette.text3.color)
                            .fixedSize()
                        if !phase.open {
                            Image(systemName: "chevron.right").font(.system(size: 10, weight: .semibold)).foregroundStyle(Palette.text3.color)
                        }
                    }
                    .frame(minHeight: 22)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(phase.live)
                if phase.open {
                    VStack(alignment: .leading, spacing: Space.xs) {
                        ForEach(phase.steps) { step in
                            StepView(step: step, phaseLive: phase.live, provider: provider, actions: actions)
                        }
                    }
                    .padding(.leading, Space.m)
                    .overlay(alignment: .leading) { Palette.line2.color.frame(width: Border.width) }
                    .padding(.leading, 7)
                }
            }
        }
    }
}

/// One step of a phase: a thought, a tool call or a sub-agent.
@MainActor
struct StepView: View {
    let step: StepContent
    let phaseLive: Bool
    let provider: String
    let actions: RowActions

    var body: some View {
        switch step.block {
        case .thinking(let m):
            ThinkingStep(text: m.text, live: step.live, thought: step.thought, open: step.open) { actions.toggle(step.id, false) }
        case .tool(let call):
            if let agent = call.agent {
                SubAgentRow(call: call, agent: agent, provider: provider) { actions.openAgent(call.id) }
            } else if let tool = step.tool {
                ToolRow(call: call, tool: tool, background: call.status == .running && !phaseLive, open: step.open) {
                    actions.toggle(step.id, RowBuilder.opens(call, live: phaseLive))
                }
            }
        default:
            EmptyView()
        }
    }
}

@MainActor
struct ThinkingStep: View {
    let text: String
    let live: Bool
    let thought: String?
    let open: Bool
    let toggle: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Button(action: toggle) {
                FoldLine(label: live ? "Thinking" : thought ?? "Thought", open: open, shimmer: live).frame(minHeight: 28)
            }
            .buttonStyle(.plain)
            if open {
                let lines = thinkingLines(text, live: live)
                VStack(alignment: .leading, spacing: 0) {
                    Text(lines.lines.joined(separator: "\n"))
                    if let more = lines.moreLabel { Text(more) }
                }
                .font(ChatFont.small)
                .lineSpacing(5)
                .foregroundStyle(Palette.text3.color)
                .textSelection(.enabled)
                .padding(.leading, 20)
            }
        }
    }
}

@MainActor
struct FoldLine: View {
    let label: String
    let open: Bool
    var shimmer = false

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: open ? "chevron.down" : "chevron.right").font(.system(size: 10, weight: .semibold)).frame(width: 14)
            Text(label).lineLimit(1).shimmer(shimmer)
            Palette.line.color.frame(height: Border.width).padding(.leading, 6)
        }
        .font(ChatFont.fold)
        .foregroundStyle(Palette.text2.color)
        .contentShape(Rectangle())
    }
}
