import ChatModel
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
        case .interrupted(let text, let details):
            VStack(alignment: .leading, spacing: 2) {
                Text(text).font(ChatFont.fold).foregroundStyle(Palette.text2.color)
                if let details { pill(details) }
            }
        case .failed(let error, let details):
            VStack(alignment: .leading, spacing: Space.xs) {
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
                if let details { pill(details) }
            }
        case .done(let footer?):
            // The time goes first when the line runs out of room.
            ViewThatFits(in: .horizontal) {
                HStack(spacing: Space.m) { buttons(footer); Spacer(minLength: 0); stats(footer) }
                HStack(spacing: Space.m) { buttons(footer); Spacer(minLength: 0) }
            }
        case .done(nil):
            Color.clear.frame(height: 0)
        }
    }

    private func pill(_ details: TurnRef) -> some View {
        DetailsPill { actions.showDetails(details) } content: {
            Icon.layers.image(size: 14).font(.system(size: 12, weight: .medium))
            Text("View details")
        }
    }

    private func stats(_ footer: Footer) -> some View {
        Text(footer.stats).font(ChatFont.caption).monospacedDigit().foregroundStyle(Palette.text3.color).lineLimit(1).fixedSize()
    }

    @ViewBuilder
    private func buttons(_ footer: Footer) -> some View {
        if let details = footer.details { pill(details).fixedSize() }
        CopyButton(text: footer.answer).accessibilityLabel("Copy answer")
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
                Image(systemName: "arrow.clockwise").frame(minWidth: 28, minHeight: 28).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Retry this turn")
            .font(ChatFont.caption)
            .foregroundStyle(Palette.text2.color)
        }
    }
}
