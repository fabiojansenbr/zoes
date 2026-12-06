import ChatModel
import DesignSystem
import Domain
import SwiftUI

@MainActor
struct SubAgentRow: View {
    let call: Call
    let agent: SubAgent
    let provider: String
    let open: () -> Void

    var body: some View {
        Button {
            Haptics.tap()
            open()
        } label: {
            HStack(spacing: Space.m) {
                AgentTile(provider, size: 28)
                VStack(alignment: .leading, spacing: 2) {
                    Text(Agent.name(agent)).font(.system(size: 17)).foregroundStyle(Palette.text.color).lineLimit(1)
                    Text(SubAgentLine.status(call, agent)).font(ChatFont.caption).foregroundStyle(Palette.text2.color).lineLimit(1)
                }
                Spacer(minLength: Space.s)
                AgentMark(mark: Agent.mark(call, agent))
                Image(systemName: "chevron.right").font(.system(size: 11, weight: .semibold)).foregroundStyle(Palette.text3.color)
            }
            .padding(.horizontal, Space.m)
            .frame(minHeight: 56)
            .cardBackground(Palette.surface, radius: Radius.card, line: Palette.line)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.vertical, 2)
    }
}

@MainActor
struct AgentMark: View {
    let mark: Mark
    var size: CGFloat = 14

    var body: some View {
        switch mark {
        case .starting: StatusGlyph(.queued, size: size)
        case .running: StatusGlyph(.working, size: size)
        case .done: StatusGlyph(.done, size: size)
        case .failed: StatusGlyph(.failed, size: size)
        }
    }
}

enum SubAgentLine {
    static func status(_ call: Call, _ agent: SubAgent) -> String {
        let n = Agent.steps(agent).compactMap(\.call).count
        let calls = "\(n) tool call\(n == 1 ? "" : "s")"
        switch Agent.mark(call, agent) {
        case .starting: return "Waiting to start"
        case .running: return "Running · \(calls)"
        case .done: return "Done · \(calls)"
        case .failed: return "Failed · \(calls)"
        }
    }
}

/// Text clipped to `lines` lines with "Show more" when it runs longer, as estimated without laying it out.
@MainActor
struct ClippedText<Content: View>: View {
    let lines: Int
    let estimate: Int
    @ViewBuilder let content: Content
    @State private var expanded = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            content
                .frame(maxHeight: expanded || estimate <= lines ? nil : CGFloat(lines) * 21, alignment: .top)
                .clipped()
            if estimate > lines {
                Button(expanded ? "Show less" : "Show more") { withAnimation(reduceMotion ? nil : .easeOut(duration: 0.22)) { expanded.toggle() } }
                    .buttonStyle(.plain)
                    .font(ChatFont.caption.weight(.medium))
                    .foregroundStyle(Palette.text2.color)
            }
        }
    }
}
