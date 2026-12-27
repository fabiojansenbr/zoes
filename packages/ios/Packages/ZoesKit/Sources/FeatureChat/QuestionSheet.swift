import ChatModel
import DesignSystem
import MarkdownView
import SwiftUI

/// The agent's questions, a page each: a single pick moves on after a beat, typed words win over picks, and the last
/// page sends every answer. Closing it keeps the answers so far; skipping and sending wait for the Mac while it's offline.
@MainActor
struct QuestionSheet: View {
    let wizard: Wizard
    let answerable: Bool
    let online: Bool
    let who: String
    let machine: String
    let notice: String?
    let change: ((inout Wizard) -> Wizard.Step) -> Void
    let skip: () -> Void
    let openLink: (MarkdownLink) -> Void
    @State private var advancing: Task<Void, Never>?
    @FocusState private var typing: Bool
    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var blank: Bool { wizard.currentTyped.allSatisfy(\.isWhitespace) }

    var body: some View {
        FittedSheet {
            ZStack {
                Text(wizard.questions.count > 1 ? "Question \(wizard.page + 1) of \(wizard.questions.count)" : "Question")
                    .font(Typography.groupHeader).monospacedDigit().foregroundStyle(Palette.text2.color)
                HStack {
                    if wizard.page > 0 { CircleButton(.chevronLeft, label: "Previous question", large: true, action: back) }
                    Spacer()
                    CircleButton(.close, label: "Close", large: true) { dismiss() }
                }
            }
        } content: {
            page
                .id(wizard.page)
                .transition(reduceMotion ? .opacity : .asymmetric(insertion: .offset(x: wizard.forward ? 14 : -14).combined(with: .opacity), removal: .identity))
        } footer: {
            if answerable { buttons }
        }
        .animation(.easeOut(duration: 0.18), value: wizard.page)
        .onDisappear { advancing?.cancel() }
    }

    private var page: some View {
        let q = wizard.question
        let (title, body) = titleAndBody(q.question)
        return VStack(alignment: .leading, spacing: 9) {
            Text(title).font(TextStyle.title.weight(.bold).font).foregroundStyle(Palette.text.color).accessibilityAddTraits(.isHeader)
            if let body { MarkdownView(body, style: .compact, onLink: openLink) }
            Text(hint(q)).font(TextStyle.groupHeader.weight(.regular).font).foregroundStyle(Palette.text2.color).padding(.bottom, Space.xs)
            ForEach(Array(q.options.enumerated()), id: \.offset) { i, option in
                OptionCard(n: i + 1, choice: option, multi: q.multi, picked: blank && wizard.isPicked(i), keys: blank) { pick(i) }
            }
            HStack(spacing: 10) {
                Icon.edit.image(size: 16).font(.system(size: 14)).foregroundStyle(Palette.text3.color).accessibilityHidden(true)
                TextField(wizard.currentPlaceholder, text: Binding(get: { wizard.currentTyped }, set: type), axis: .vertical)
                    .lineLimit(1...4)
                    .textFieldStyle(.plain)
                    .font(Typography.body)
                    .focused($typing)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 11)
            .frame(minHeight: HitTarget.minimum)
            .cardBackground(radius: 22)
        }
        .disabled(!answerable || wizard.sent)
    }

    private func hint(_ q: Question) -> String {
        if !answerable { return "Answer it on \(machine)." }
        return q.multi ? "Select one or more" : "Choose one option"
    }

    private var buttons: some View {
        VStack(spacing: Space.s) {
            if let warning = online ? notice : "Reconnect to \(machine) to send answers or skip." {
                Text(warning).font(Typography.footnote).foregroundStyle(Palette.amber.color).frame(maxWidth: .infinity, alignment: .leading)
            }
            ButtonRow(primary: 1.35) {
                Button("Skip & stop") {
                    Haptics.warning()
                    advancing?.cancel()
                    skip()
                }
                .buttonStyle(ActionButtonStyle(.secondary, shape: .capsule, fullWidth: true))
                .disabled(!online)
                .accessibilityHint("Skips the questions and stops \(who)\u{2019}s turn")
                Button {
                    if wizard.last { Haptics.success() } else { Haptics.tap() }
                    advance()
                } label: {
                    if wizard.sent { RingSpinner(size: 16, tint: Palette.textInverse) } else { Text(wizard.primary) }
                }
                .buttonStyle(ActionButtonStyle(.primary, shape: .capsule, fullWidth: true))
                .disabled(!wizard.canAdvance(typedEmpty: blank) || (wizard.last && !online))
            }
            .disabled(wizard.sent)
        }
    }

    private func type(_ text: String) {
        advancing?.cancel()
        change { w in
            w.setTyped(text)
            return .stay
        }
    }

    private func pick(_ option: Int) {
        Haptics.tap()
        advancing?.cancel()
        var step = Wizard.Step.stay
        change { w in
            step = w.select(option)
            return .stay
        }
        guard step == .autoAdvance else { return }
        advancing = Task { @MainActor in
            try? await Task.sleep(for: .seconds(Wizard.autoAdvance))
            guard !Task.isCancelled else { return }
            advance()
        }
    }

    private func advance() {
        advancing?.cancel()
        typing = false
        change { $0.advance() }
    }

    private func back() {
        advancing?.cancel()
        typing = false
        change { w in
            _ = w.back()
            return .stay
        }
    }
}

@MainActor
struct OptionCard: View {
    let n: Int
    let choice: Choice
    let multi: Bool
    let picked: Bool
    /// Number keys pick only while nothing is typed, so they don't steal the free text's digits.
    let keys: Bool
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.popover, style: .continuous)
        Button(action: action) {
            HStack(spacing: Space.m) {
                mark
                VStack(alignment: .leading, spacing: 2) {
                    Text(choice.label).font(Typography.rowTitle).foregroundStyle(Palette.text.color)
                    if !choice.description.isEmpty { Text(choice.description).font(Typography.footnote).foregroundStyle(Palette.text2.color) }
                }
                .multilineTextAlignment(.leading)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, minHeight: 56, alignment: .leading)
            .background((picked ? Palette.accentBackground : Palette.surface).color, in: shape)
            .overlay(shape.strokeBorder((picked ? Palette.accent : Palette.line).color, lineWidth: picked ? 1.3 : Border.width))
            .contentShape(shape)
        }
        .buttonStyle(OptionPress())
        .accessibilityAddTraits(picked ? .isSelected : [])
        .modifier(NumberKey(n: keys ? n : 0, action: action))
    }

    private var mark: some View {
        let shape = RoundedRectangle(cornerRadius: multi ? 7 : 11, style: .continuous)
        return Image(systemName: "checkmark").font(.system(size: 11, weight: .bold)).foregroundStyle(Palette.textInverse.color)
            .opacity(picked ? 1 : 0)
            .frame(width: 22, height: 22)
            .background(picked ? Palette.accent.color : .clear, in: shape)
            .overlay(shape.strokeBorder(Palette.text3.color.opacity(picked ? 0 : 0.6), lineWidth: 1.5))
            .animation(.easeOut(duration: 0.12), value: picked)
    }
}

private struct OptionPress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.opacity(configuration.isPressed ? 0.7 : 1)
    }
}

private struct NumberKey: ViewModifier {
    let n: Int
    let action: () -> Void

    func body(content: Content) -> some View {
        if (1...9).contains(n), let key = "\(n)".first {
            content.keyboardShortcut(KeyEquivalent(key), modifiers: [])
        } else {
            content
        }
    }
}
