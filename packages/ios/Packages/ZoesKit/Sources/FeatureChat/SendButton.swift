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
    var choosing = false
    var choose: (() -> Void)?
    let press: () -> Void

    var body: some View {
        HStack(spacing: 0) {
            Button(action: tapped) { label.hitPad() }
            if let choose, !armed {
                Button {
                    Haptics.tap()
                    choose()
                } label: {
                    Image(systemName: "chevron.down").font(.system(size: 9, weight: .bold)).foregroundStyle(Palette.textInverse.color)
                        .frame(width: 18, height: 32)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel("Steer or queue")
            }
        }
        .padding(.trailing, choose != nil && !armed ? 6 : 0)
        .background {
            if choose != nil && !armed {
                let ring = Capsule(style: .circular)
                ring.fill(Palette.text.color)
                    .overlay {
                        if choosing {
                            ring.strokeBorder(Palette.bg.color, lineWidth: 1.5).padding(1.5)
                            ring.strokeBorder(Palette.text.color, lineWidth: 1.5).padding(-1.5)
                        }
                    }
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
                .background(empty ? Palette.fill.color : choose == nil ? Palette.text.color : .clear, in: Circle())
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
