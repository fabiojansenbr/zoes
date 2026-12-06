import ChatModel
import DesignSystem
import MarkdownView
import SwiftUI

/// The agent's questions in place of the composer, a page each: a single pick moves on after 220 ms, typed words win
/// over picks, and the last page submits every answer. Skip and Submit wait for the Mac while it's offline.
@MainActor
struct QuestionWizard: View {
    let wizard: Wizard
    let answerable: Bool
    let online: Bool
    /// Whose turn Skip stops.
    let who: String
    let change: ((inout Wizard) -> Wizard.Step) -> Void
    let skip: () -> Void
    let openLink: (MarkdownLink) -> Void
    var focus: FocusState<ChatField?>.Binding
    @State private var advancing: Task<Void, Never>?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let q = wizard.question
        let (title, body) = titleAndBody(q.question)
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.s) {
                if !q.header.isEmpty { Chip(q.header) }
                Spacer(minLength: 0)
                if wizard.questions.count > 1 {
                    Text("\(wizard.page + 1) of \(wizard.questions.count)").font(.system(size: 13, weight: .semibold)).monospacedDigit()
                        .foregroundStyle(Palette.text2.color)
                }
            }
            .frame(minHeight: 22)
            VStack(alignment: .leading, spacing: Space.s) {
                Text(title).font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text.color).padding(.bottom, Space.xs)
                if let body {
                    ScrollView { MarkdownView(body, style: .compact, onLink: openLink) }.frame(maxHeight: 184).fixedSize(horizontal: false, vertical: true)
                }
                if q.multi { Text("Select one or more.").font(ChatFont.caption).foregroundStyle(Palette.text2.color) }
                let typed = !wizard.currentTyped.allSatisfy(\.isWhitespace)
                ForEach(Array(q.options.enumerated()), id: \.offset) { i, option in
                    OptionCard(n: i + 1, choice: option, picked: wizard.isPicked(i), keys: !typed) { pick(i) }
                        .opacity(typed ? 0.55 : 1)
                        .disabled(!answerable)
                }
                HStack(spacing: 10) {
                    Icon.edit.image(size: 16).font(.system(size: 14)).foregroundStyle(Palette.text3.color)
                    TextField(wizard.currentPlaceholder, text: Binding(get: { wizard.currentTyped }, set: { text in change { w in w.setTyped(text); return .stay } }), axis: .vertical)
                        .lineLimit(1...4)
                        .textFieldStyle(.plain)
                        .font(.system(size: 17))
                        .focused(focus, equals: .answer)
                        .disabled(!answerable)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 11)
                .frame(minHeight: 44)
                .cardBackground()
            }
            .padding(.top, Space.m)
            .id(wizard.page)
            .transition(reduceMotion ? .opacity : .asymmetric(insertion: .offset(x: wizard.forward ? 14 : -14).combined(with: .opacity), removal: .opacity))
            if answerable {
                ButtonRow(primary: 1.4) {
                    Button("Skip") {
                        Haptics.warning()
                        skip()
                    }
                    .buttonStyle(ActionButtonStyle(.secondary, fullWidth: true))
                    .disabled(!online)
                    if wizard.questions.count > 1 {
                        Button("Back") { back() }
                            .buttonStyle(ActionButtonStyle(.secondary, fullWidth: true))
                            .keyboardShortcut(.escape, modifiers: [])
                            .disabled(wizard.page == 0)
                    }
                    let canGo = wizard.canAdvance(typedEmpty: wizard.currentTyped.allSatisfy(\.isWhitespace)) && (online || !wizard.last)
                    Button(wizard.primary) { advance() }
                        .buttonStyle(ActionButtonStyle(.primary, fullWidth: true))
                        .disabled(!canGo)
                }
                .padding(.top, 14)
                Text("Skip stops \(who)\u{2019}s turn").font(ChatFont.caption).foregroundStyle(Palette.text2.color)
                    .frame(maxWidth: .infinity)
                    .padding(.top, Space.s)
            }
        }
        .padding(Space.l)
        .composerCard()
        .animation(reduceMotion ? .easeOut(duration: 0.15) : .easeOut(duration: Wizard.autoAdvance), value: wizard.page)
        .onDisappear { advancing?.cancel() }
    }

    private func pick(_ option: Int) {
        Haptics.tap()
        var step = Wizard.Step.stay
        change { w in
            step = w.select(option)
            return .stay
        }
        guard step == .autoAdvance else { return }
        advancing?.cancel()
        advancing = Task { @MainActor in
            try? await Task.sleep(for: .seconds(Wizard.autoAdvance))
            guard !Task.isCancelled else { return }
            advance()
        }
    }

    private func advance() {
        advancing?.cancel()
        change { $0.advance() }
    }

    private func back() {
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
    let picked: Bool
    /// Number keys pick only while nothing is typed, so they don't steal the free text's digits.
    let keys: Bool
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.card, style: .continuous)
        Button(action: action) {
            HStack(spacing: 12) {
                Text("\(n)").font(.system(size: 13, weight: .semibold, design: .monospaced))
                    .foregroundStyle((picked ? Palette.textInverse : Palette.text2).color)
                    .frame(width: 22, height: 22)
                    .background((picked ? Palette.text : Palette.fill).color, in: RoundedRectangle(cornerRadius: 7, style: .continuous))
                VStack(alignment: .leading, spacing: 2) {
                    Text(choice.label).font(.system(size: 17, weight: .medium)).foregroundStyle(Palette.text.color)
                    if !choice.description.isEmpty { Text(choice.description).font(ChatFont.caption).foregroundStyle(Palette.text2.color) }
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, Space.s)
            .frame(maxWidth: .infinity, minHeight: 56, alignment: .leading)
            .background((picked ? Palette.fill2 : Palette.surface).color, in: shape)
            .overlay(shape.strokeBorder((picked ? Palette.text : Palette.line).color, lineWidth: Border.width))
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(picked ? .isSelected : [])
        .modifier(NumberKey(n: keys ? n : 0, action: action))
    }
}

/// Number keys pick on a hardware keyboard.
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
