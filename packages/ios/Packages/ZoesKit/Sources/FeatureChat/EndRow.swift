import DesignSystem
import SwiftUI

/// How a turn ended: stopped, an error card, or the reply's footer once nothing works on in it.
@MainActor
struct EndRow: View {
    let end: EndContent
    let actions: RowActions
    @State private var selecting = false

    var body: some View {
        switch end {
        case .interrupted(let text):
            Text(text).font(ChatFont.fold).foregroundStyle(Palette.text2.color)
        case .failed(let error):
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 8) {
                    Image(systemName: "exclamationmark.triangle.fill").font(.system(size: 11)).foregroundStyle(Palette.red.color)
                        .frame(width: 24, height: 24).background(Palette.redBackground.color, in: RoundedRectangle(cornerRadius: 7, style: .continuous))
                    Text("Error").font(.system(size: 15, weight: .semibold)).foregroundStyle(Palette.text.color)
                    Spacer()
                    CopyButton(text: error)
                }
                Text(error).font(.system(size: 15)).foregroundStyle(Palette.text.color).textSelection(.enabled)
            }
            .padding(Space.m)
            .cardBackground()
        case .done(let footer?):
            HStack(spacing: Space.m) {
                CopyButton(text: footer.answer, label: "Copy answer")
                #if os(iOS)
                    Button {
                        selecting = true
                    } label: {
                        Image(systemName: "text.cursor").frame(minWidth: 28, minHeight: 28).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Select text")
                    .font(ChatFont.caption)
                    .foregroundStyle(Palette.text2.color)
                    .sheet(isPresented: $selecting) { SelectTextSheet(footer.answer) }
                #endif
                if let turn = footer.retry {
                    Button {
                        Haptics.tap()
                        actions.retryTurn(turn)
                    } label: {
                        Label("Retry this turn", systemImage: "arrow.clockwise").frame(minHeight: 28)
                    }
                    .buttonStyle(.plain)
                    .font(ChatFont.caption)
                    .foregroundStyle(Palette.text2.color)
                }
                Spacer(minLength: 0)
                Text(footer.stats).font(ChatFont.caption).monospacedDigit().foregroundStyle(Palette.text3.color)
            }
        case .done(nil):
            Color.clear.frame(height: 0)
        }
    }
}
