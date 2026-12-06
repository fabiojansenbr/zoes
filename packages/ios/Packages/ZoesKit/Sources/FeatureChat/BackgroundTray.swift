import ChatModel
import DesignSystem
import Domain
import SwiftUI

@MainActor
struct BackgroundTray: View {
    let tasks: [Call]
    let stops: Bool
    let stop: () -> Void
    let show: (String) -> Void
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: Space.s) {
                Icon.layers.image(size: 14).font(.system(size: 12))
                Text("\(tasks.count) in background")
                Spacer(minLength: 0)
                if stops {
                    Button {
                        Haptics.warning()
                        stop()
                    } label: {
                        HStack(spacing: 6) {
                            RoundedRectangle(cornerRadius: 2).fill(Palette.text2.color).frame(width: 8, height: 8)
                            Text("Stop all")
                        }
                        .hitPad()
                    }
                    .buttonStyle(.plain)
                    .accessibilityHint("Stops what runs in the background")
                }
                Button(action: close) { Image(systemName: "chevron.down").font(.system(size: 11, weight: .semibold)).hitPad() }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Hide")
            }
            .font(.system(size: 13, weight: .semibold))
            .foregroundStyle(Palette.text2.color)
            .padding(.horizontal, Space.s)
            .frame(minHeight: 30)
            ForEach(tasks, id: \.id) { call in
                Button {
                    show(call.id)
                } label: {
                    HStack(spacing: Space.s) {
                        Group {
                            if let agent = call.agent { AgentMark(mark: Agent.mark(call, agent), size: 11) } else { StatusGlyph(.working, size: 11) }
                        }
                        .frame(width: 14)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(Background.name(call)).font(call.agent == nil ? .system(size: 13, weight: .medium, design: .monospaced) : .system(size: 14))
                                .foregroundStyle(Palette.text.color).lineLimit(1)
                            Ticking { now in
                                let ran = TimeText.elapsed(seconds: AgentMap.ranMs(call, now) / 1000)
                                Text([Background.doing(call) ?? Self.lastLine(call.output), ran].compactMap(\.self).joined(separator: " · ")).monospacedDigit()
                            }
                            .font(.system(size: 12))
                            .foregroundStyle(Palette.text2.color)
                            .lineLimit(1)
                        }
                        Spacer(minLength: 0)
                        Image(systemName: call.agent != nil ? "chevron.right" : "arrow.up").font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(Palette.text3.color)
                    }
                    .padding(.horizontal, Space.s)
                    .frame(minHeight: 48)
                    .contentShape(Rectangle())
                    .trayRow()
                }
                .buttonStyle(.plain)
            }
        }
    }

    static func lastLine(_ output: String?) -> String? {
        output?.split(whereSeparator: \.isNewline).last { !$0.allSatisfy(\.isWhitespace) }.map { $0.trimmingCharacters(in: .whitespaces) }
    }
}
