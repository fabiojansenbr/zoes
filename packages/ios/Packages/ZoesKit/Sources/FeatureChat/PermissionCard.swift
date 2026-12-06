import ChatModel
import DesignSystem
import SwiftUI

/// The tool waiting on permission, in place of the composer: Deny, Reply with feedback, or Allow once. A phone that
/// may only watch sees the ask without the buttons. Once an answer is `sent`, both wait with a spinner; offline, they
/// wait for the Mac.
@MainActor
struct PermissionCard: View {
    let ask: Ask
    let who: String
    let feedback: Bool
    let answerable: Bool
    let sent: Bool
    let online: Bool
    var focus: FocusState<ChatField?>.Binding
    let allow: () -> Void
    let deny: (String?) -> Void
    @State private var replying = false
    @State private var reply = ""

    var body: some View {
        let (glyph, _, what) = permissionSubject(ask.tool, ask.toolName)
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                Image(systemName: glyph.symbol).font(.system(size: 14, weight: .medium)).foregroundStyle(Palette.amber.color)
                    .frame(width: 32, height: 32)
                    .background(Palette.amberBackground.color, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                VStack(alignment: .leading, spacing: 2) {
                    Text("Allow \(ask.toolName)?").font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text.color)
                    Text("\(who) is paused until you answer").font(ChatFont.caption).foregroundStyle(Palette.text2.color)
                }
            }
            ScrollView {
                Text(what).font(.system(size: 13, design: .monospaced)).foregroundStyle(Palette.text.color)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .textSelection(.enabled)
                    .padding(EdgeInsets(top: 10, leading: 12, bottom: 10, trailing: 12))
            }
            .frame(maxHeight: 120)
            .fixedSize(horizontal: false, vertical: true)
            .codeCard()
            .padding(.top, Space.m)
            if answerable {
                if replying {
                    TextField("Tell the agent what to do instead", text: $reply, axis: .vertical)
                        .lineLimit(1...6)
                        .font(ChatFont.body)
                        .focused(focus, equals: .reply)
                        .textFieldStyle(.plain)
                        .padding(Space.s)
                        .background(Palette.fill.color, in: RoundedRectangle(cornerRadius: Radius.small))
                        .padding(.top, Space.s)
                        .onAppear { focus.wrappedValue = .reply }
                }
                ButtonRow(primary: 1.25) {
                    Button("Deny", role: .destructive) {
                        Haptics.warning()
                        deny(nil)
                    }
                    .buttonStyle(ActionButtonStyle(.secondary, fullWidth: true))
                    .keyboardShortcut(.escape, modifiers: [])
                    if feedback {
                        if replying {
                            Button("Send") { deny(reply) }.disabled(reply.allSatisfy(\.isWhitespace))
                                .buttonStyle(ActionButtonStyle(.secondary, fullWidth: true))
                        } else {
                            Button("Reply") { replying = true }.buttonStyle(ActionButtonStyle(.secondary, fullWidth: true))
                        }
                    }
                    Button {
                        Haptics.success()
                        allow()
                    } label: {
                        if sent { RingSpinner(size: 16, tint: Palette.textInverse) } else { Text("Allow once") }
                    }
                    .buttonStyle(ActionButtonStyle(.primary, fullWidth: true))
                    // Return while typing a reply mustn't allow what the reply argues against.
                    .keyboardShortcut(replying ? nil : KeyboardShortcut(.return, modifiers: []))
                }
                .disabled(sent || !online)
                .padding(.top, 14)
            }
        }
        .padding(Space.l)
        .composerCard()
        .transition(.opacity)
    }
}
