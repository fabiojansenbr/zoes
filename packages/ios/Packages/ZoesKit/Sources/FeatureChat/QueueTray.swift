import ChatModel
import DesignSystem
import SwiftUI

@MainActor
struct QueueTray: View {
    let sends: [Pending]
    let paused: Bool
    let canSteer: Bool
    let resume: () -> Void
    let steer: (Int) -> Void
    let edit: (Int) -> Void
    let remove: (Int) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: Space.s) {
                Icon.queue.image(size: 14).font(.system(size: 12))
                Text("\(sends.count) queued · \(paused ? "paused" : "send in order after this turn")").lineLimit(1)
                Spacer(minLength: 0)
                if paused {
                    Button(action: resume) { Label("Resume", systemImage: "play.fill").hitPad() }
                        .buttonStyle(.plain)
                        .foregroundStyle(Palette.accent.color)
                        .accessibilityHint("Sends the queued messages in order")
                }
            }
            .font(.system(size: 14))
            .foregroundStyle(Palette.text2.color)
            .padding(.horizontal, Space.s)
            .frame(minHeight: 28)
            ForEach(sends, id: \.id) { p in
                HStack(spacing: Space.s) {
                    Text(PromptText.oneLine(p.text)).font(.system(size: 14)).foregroundStyle(Palette.text.color).lineLimit(1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if canSteer {
                        Button { steer(p.id) } label: { Text("Steer").hitPad() }
                            .font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.accent.color)
                            .accessibilityHint("Sends it into the turn underway")
                    }
                    Button { edit(p.id) } label: { Icon.edit.image(size: 14).font(.system(size: 13)).hitPad() }.accessibilityLabel("Edit queued message")
                    Button { remove(p.id) } label: { Icon.close.image(size: 14).font(.system(size: 12)).hitPad() }.accessibilityLabel("Remove queued message")
                }
                .buttonStyle(.plain)
                .foregroundStyle(Palette.text3.color)
                .padding(.horizontal, Space.s)
                .frame(minHeight: 36)
                .trayRow()
            }
        }
    }
}

extension View {
    func trayRow() -> some View {
        cardBackground(radius: 10)
    }

    func tray() -> some View {
        let shape = UnevenRoundedRectangle(topLeadingRadius: Radius.popover, topTrailingRadius: Radius.popover, style: .continuous)
        return padding(EdgeInsets(top: 6, leading: 6, bottom: 26, trailing: 6))
            .background(Palette.fill2.color, in: shape)
            .background(Palette.bg.color, in: shape)
            .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
            .padding(.horizontal, Space.s)
            .padding(.bottom, -20)
            .motionTransition(.move(edge: .bottom).combined(with: .opacity))
    }
}
