import ChatModel
import DesignSystem
import SwiftUI

@MainActor
struct SendButton: View {
    let action: ChatModel.Action
    let empty: Bool
    let allowed: Bool
    /// The Mac is online.
    let enabled: Bool
    var armed = false
    /// Set while a send could also wait for the turn to end, which adds the choice beside the button.
    var queue: (() -> Void)?
    let press: () -> Void

    var body: some View {
        HStack(spacing: 0) {
            Button(action: tapped) { label.hitPad() }
            if let queue, !armed {
                Menu {
                    Button(action: press) {
                        Text("Steer")
                        Text("Send into this turn")
                        Icon.arrowUp.image(size: 17)
                    }
                    Button(action: queue) {
                        Text("Queue")
                        Text("Queue for after this turn")
                        Icon.queue.image(size: 17)
                    }
                } label: {
                    Image(systemName: "chevron.down").font(.system(size: 9, weight: .bold)).foregroundStyle(Palette.textInverse.color)
                        .frame(width: 18, height: 32)
                        .contentShape(Rectangle())
                }
                .opensMenu()
                .accessibilityLabel("Steer or queue")
            }
        }
        .padding(.trailing, queue != nil && !armed ? 6 : 0)
        .background {
            if queue != nil && !armed {
                Capsule(style: .circular).fill(Palette.text.color)
            }
        }
        .buttonStyle(.plain)
        .disabled(!enabled || (!armed && (action == .stopping || (action == .send && empty))))
        .opacity(allowed && enabled ? 1 : 0.35)
        .accessibilityLabel(armed ? "Cancel send" : Self.label(action))
    }

    private func tapped() {
        Haptics.tap()
        press()
    }

    @ViewBuilder
    private var label: some View {
        switch action {
        case _ where armed:
            ZStack {
                Circle().fill(Palette.text.color)
                RingSpinner(size: 24, tint: Palette.textInverse)
                Image(systemName: "arrow.up").font(.system(size: 12, weight: .bold)).foregroundStyle(Palette.textInverse.color)
            }
            .frame(width: 32, height: 32)
        case .send, .steer:
            Image(systemName: "arrow.up")
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle((empty ? Palette.text3 : Palette.textInverse).color)
                .frame(width: 32, height: 32)
                .background(empty ? Palette.fill.color : queue == nil ? Palette.text.color : .clear, in: Circle())
        case .queue:
            Text("Queue").font(.system(size: 14, weight: .semibold)).foregroundStyle(Palette.textInverse.color)
                .padding(.horizontal, 12).frame(height: 32).background(Palette.text.color, in: Capsule())
        case .stop, .stopping:
            RoundedRectangle(cornerRadius: 2).fill(Palette.textInverse.color).frame(width: 10, height: 10)
                .frame(width: 32, height: 32)
                .background(Palette.text.color, in: Circle())
                .opacity(action == .stopping ? 0.5 : 1)
        }
    }

    nonisolated static func label(_ action: ChatModel.Action) -> String {
        switch action {
        case .send: "Send"
        case .steer: "Steer"
        case .queue: "Queue"
        case .stop: "Stop"
        case .stopping: "Stopping"
        }
    }
}

@MainActor
struct GhostStop: View {
    let enabled: Bool
    let stop: () -> Void

    var body: some View {
        Button {
            Haptics.warning()
            stop()
        } label: {
            RoundedRectangle(cornerRadius: 2).fill(Palette.text.color).frame(width: 10, height: 10)
                .frame(width: 32, height: 32)
                .hitPad()
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .opacity(enabled ? 1 : 0.35)
        .accessibilityLabel("Stop")
    }
}
