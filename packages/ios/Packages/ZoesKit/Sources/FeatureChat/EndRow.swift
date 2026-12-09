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
            if let changed = footer.changed {
                // The chip stays on the actions' line while it fits whole, else it takes its own line above them.
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: Space.m) { buttons(footer, chip: chip(changed)) }
                    VStack(alignment: .leading, spacing: Space.xs) {
                        chip(changed)
                        HStack(spacing: Space.m) { buttons(footer, chip: nil as Never?) }
                    }
                }
            } else {
                HStack(spacing: Space.m) { buttons(footer, chip: nil as Never?) }
            }
        case .done(nil):
            Color.clear.frame(height: 0)
        }
    }

    /// Copy, select and retry, then `chip` if given, then the turn's time.
    @ViewBuilder
    private func buttons(_ footer: Footer, chip: (some View)?) -> some View {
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
        if let chip { chip }
        Spacer(minLength: 0)
        Text(footer.stats).font(ChatFont.caption).monospacedDigit().foregroundStyle(Palette.text3.color)
    }

    /// What the turn changed, opening its files on a press.
    private func chip(_ changed: TurnChange) -> some View {
        Button {
            Haptics.tap()
            actions.showTurn(changed)
        } label: {
            ChangedChip(changed: changed)
        }
        .buttonStyle(.plain)
        .accessibilityHint("Shows what this turn changed")
    }
}

/// What a turn changed in the work tree, under its answer; a press opens its files.
@MainActor
private struct ChangedChip: View {
    let changed: TurnChange

    var body: some View {
        HStack(spacing: Space.xs) {
            Image(systemName: "plus.forwardslash.minus")
            Text(changed.count)
            DiffStat(added: changed.added, removed: changed.removed)
        }
        .font(ChatFont.caption)
        .monospacedDigit()
        .foregroundStyle(Palette.text2.color)
        .lineLimit(1)
        .fixedSize()
        .frame(minHeight: 28)
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(changed.spoken)
    }
}
