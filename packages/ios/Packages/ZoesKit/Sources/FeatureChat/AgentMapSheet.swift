import ChatModel
import DesignSystem
import Domain
import SwiftUI

@MainActor
struct AgentMapSheet: View {
    let transcript: Transcript
    let provider: String
    let title: String
    let openAgent: (_ callId: String) -> Void
    @State private var nav = AgentMap.Nav()
    @Environment(\.dismiss) private var dismiss

    private static let indent: CGFloat = 28

    var body: some View {
        let map = spawned(transcript)
        VStack(spacing: 0) {
            Grabber().padding(.top, 6)
            ZStack {
                Text("Agents").font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text.color)
                Button("Done") { dismiss() }
                    .font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text.color).buttonStyle(.plain)
                    .frame(maxWidth: .infinity, minHeight: HitTarget.minimum, alignment: .trailing)
            }
            .padding(.horizontal, Space.l)
            ScrollView { tree(map).padding(EdgeInsets(top: Space.s, leading: Space.l, bottom: Space.l, trailing: Space.l)) }
        }
        .background(Palette.surface.color)
        .onChange(of: nav.detail) { _, id in
            guard let id else { return }
            dismiss()
            openAgent(id)
        }
        .onKeyPress(.escape) {
            dismiss()
            return .handled
        }
        .onKeyPress(keys: [.upArrow, .downArrow, .return, .rightArrow]) { press in
            let key: AgentMap.Nav.Key =
                switch press.key {
                case .upArrow: .up
                case .downArrow: .down
                case .rightArrow: .right
                default: .enter
                }
            return nav.key(key, map.map(\.call.id), Date.timeIntervalSinceReferenceDate) ? .handled : .ignored
        }
    }

    private func tree(_ map: [Spawned]) -> some View {
        let shape = RoundedRectangle(cornerRadius: Radius.card, style: .continuous)
        return VStack(spacing: 0) {
            row(selected: false) {
                AgentTile(provider, size: 32)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.system(size: 17, weight: .medium)).foregroundStyle(Palette.text.color)
                    Text("Main · \(AgentMap.mainLine(transcript, map))").font(ChatFont.caption).foregroundStyle(Palette.text2.color)
                }
                .lineLimit(1)
                Spacer(minLength: 0)
                StatusGlyph(atWork(transcript) ? .working : .done, size: 11)
            }
            ForEach(AgentTree.rows(map.map(\.parent)), id: \.index) { node in
                let s = map[node.index]
                Palette.line.color.frame(height: Border.width).padding(.leading, Space.m + CGFloat(node.depth) * Self.indent)
                Button {
                    nav.show(node.index + 1, s.call.id)
                } label: {
                    row(selected: nav.selected == node.index + 1) {
                        Icon.task.image(size: 14).font(.system(size: 12)).foregroundStyle(Palette.text2.color)
                            .frame(width: 28, height: 28)
                            .cardBackground(Palette.fill2, radius: 8)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(Agent.name(s.agent)).font(.system(size: 17, weight: .medium)).foregroundStyle(Palette.text.color)
                            Ticking { now in Text(Self.meta(s, now: now)).monospacedDigit() }
                            .font(ChatFont.caption)
                            .foregroundStyle((s.call.status == .failed ? Palette.red : Palette.text2).color)
                        }
                        .lineLimit(1)
                        Spacer(minLength: 0)
                        AgentMark(mark: Agent.mark(s.call, s.agent), size: 11)
                    }
                    .padding(.leading, CGFloat(node.depth) * Self.indent)
                    .background(alignment: .leading) { Connector(node: node, indent: Self.indent).padding(.leading, Space.m) }
                }
                .buttonStyle(.plain)
            }
        }
        .background(Palette.surface.color, in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
    }

    private func row<Content: View>(selected: Bool, @ViewBuilder _ content: () -> Content) -> some View {
        HStack(spacing: 10) { content() }
            .padding(.horizontal, Space.m)
            .frame(minHeight: 52)
            .background(selected ? Palette.fill.color : .clear)
            .contentShape(Rectangle())
    }

    private static func meta(_ s: Spawned, now: Int) -> String {
        let n = Agent.steps(s.agent).compactMap(\.call).count
        switch Agent.mark(s.call, s.agent) {
        case .starting: return "waiting to start"
        case .failed: return AgentMap.meta(s.call, tokens: 0, now: now)
        case .running, .done:
            let ran = TimeText.elapsed(seconds: AgentMap.ranMs(s.call, now) / 1000)
            return n == 0 ? ran : "\(n) tool\(n == 1 ? "" : "s") · \(ran)"
        }
    }
}

private struct Connector: View {
    let node: AgentTree
    let indent: CGFloat

    var body: some View {
        Canvas { g, size in
            var path = Path()
            let x = { (level: Int) in CGFloat(level) * indent + 14 - indent }
            for (level, on) in node.through.enumerated() where on {
                path.move(to: CGPoint(x: x(level + 1), y: 0))
                path.addLine(to: CGPoint(x: x(level + 1), y: size.height))
            }
            let own = x(node.depth)
            path.move(to: CGPoint(x: own, y: 0))
            path.addLine(to: CGPoint(x: own, y: node.last ? size.height / 2 : size.height))
            path.move(to: CGPoint(x: own, y: size.height / 2))
            path.addLine(to: CGPoint(x: own + indent - 14, y: size.height / 2))
            g.stroke(path, with: .color(Palette.line2.color), lineWidth: Border.width)
        }
        .allowsHitTesting(false)
    }
}
