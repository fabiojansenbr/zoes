import ChatModel
import DesignSystem
import SwiftUI

/// Why the agent went on by itself, "Stop hook: 3 tests fail", or an error it went on after.
@MainActor
struct NoteRow: View {
    let text: String
    let error: Bool

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: error ? "exclamationmark.triangle" : "arrow.uturn.forward").font(.system(size: 11)).frame(width: 14)
            Text(text).lineLimit(2)
        }
        .font(ChatFont.fold)
        .foregroundStyle(Palette.text2.color)
        .frame(minHeight: 24)
    }
}

/// What finished in the background; a tap shows the call where it ran.
@MainActor
struct NoticeRow: View {
    let label: String
    let show: () -> Void

    var body: some View {
        Button {
            Haptics.tap()
            show()
        } label: {
            HStack(spacing: 6) {
                Icon.bell.image(size: 13).font(.system(size: 11)).frame(width: 14)
                Self.text(label).lineLimit(2)
                Image(systemName: "arrow.up").font(.system(size: 9, weight: .semibold))
            }
            .font(ChatFont.fold)
            .foregroundStyle(Palette.text2.color)
            .frame(minHeight: 24)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    /// The label with its backticked span in mono.
    static func text(_ label: String) -> Text {
        let (before, code, after) = codeSpan(label)
        guard let code else { return Text(verbatim: label) }
        return Text("\(Text(verbatim: before))\(Text(verbatim: code).font(ChatFont.mono))\(Text(verbatim: after))")
    }
}

@MainActor
struct CompactedRow: View {
    let auto: Bool

    var body: some View {
        HStack(spacing: Space.s) {
            dash
            Text(compactedLabel(auto: auto).uppercased()).font(.system(size: 12, weight: .semibold)).tracking(0.66)
                .foregroundStyle(Palette.text3.color).fixedSize()
            dash
        }
        .frame(minHeight: 28)
        .padding(.vertical, Space.s)
    }

    private var dash: some View {
        Line().stroke(Palette.line2.color, style: StrokeStyle(lineWidth: Border.width, dash: [3, 3])).frame(height: Border.width)
    }

    private struct Line: Shape {
        func path(in rect: CGRect) -> Path {
            Path { $0.move(to: CGPoint(x: 0, y: rect.midY)); $0.addLine(to: CGPoint(x: rect.maxX, y: rect.midY)) }
        }
    }
}
