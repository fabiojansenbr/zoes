import ChatModel
import DesignSystem
import Domain
import SwiftUI

/// A permission request in full, with its answers: Deny, Reply with feedback, or Allow once. It stays open until
/// pocketd says the request is resolved, so a failed answer keeps what was typed.
@MainActor
struct PermissionSheet: View {
    let request: RequestText
    let who: String
    let machine: String
    let project: String
    let branch: String?
    let feedback: Bool
    let answerable: Bool
    let sent: Bool
    let online: Bool
    let notice: String?
    let allow: () -> Void
    let deny: (String?) -> Void
    @State private var replying = false
    @State private var reply = ""
    @FocusState private var typing: Bool
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        FittedSheet {
            HStack(alignment: .top) {
                RequestGlyph(icon: .hand, size: 48)
                Spacer()
                CircleButton(.close, label: "Close", large: true) { dismiss() }
            }
        } content: {
            VStack(alignment: .leading, spacing: 0) {
                Text(request.title).font(TextStyle.title.weight(.bold).font).foregroundStyle(Palette.text.color).accessibilityAddTraits(.isHeader)
                Text(status).font(Typography.callout).foregroundStyle(Palette.text2.color).padding(.top, 6)
                subject.padding(.top, Space.section)
                if replying {
                    TextField("Tell \(who) what to do instead", text: $reply, axis: .vertical)
                        .lineLimit(1...6)
                        .font(Typography.body)
                        .textFieldStyle(.plain)
                        .focused($typing)
                        .padding(.horizontal, Space.m)
                        .padding(.vertical, 11)
                        .cardBackground(radius: Radius.popover)
                        .padding(.top, Space.m)
                        .onAppear { typing = true }
                }
            }
        } footer: {
            if answerable { buttons }
        }
    }

    private var status: String {
        if !answerable { return "\(who) wants to \(request.wants). Answer it on \(machine)." }
        return online ? "\(who) wants to \(request.wants) on \(machine)." : "Reconnect to \(machine) to answer this request."
    }

    private var subject: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Icon.folder.image(size: 14)
                Text(project)
                if let branch, !branch.isEmpty {
                    Icon.branch.image(size: 13).padding(.leading, Space.xs)
                    Text(branch).truncationMode(.middle)
                }
            }
            .font(Typography.footnote.weight(.medium))
            .foregroundStyle(Palette.text2.color)
            .lineLimit(1)
            .padding(.horizontal, 14)
            .padding(.vertical, 11)
            Palette.line.color.frame(height: Border.width)
            Text(request.subject).font(Typography.footnote.monospaced()).foregroundStyle(Palette.text.color)
                .textSelection(.enabled)
                .padding(14)
            if let diff = request.diff, !diff.lines.isEmpty {
                Palette.line.color.frame(height: Border.width)
                RequestDiff(diff: diff)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .codeCard()
    }

    private var buttons: some View {
        VStack(spacing: Space.s) {
            if let notice {
                Text(notice).font(Typography.footnote).foregroundStyle(Palette.amber.color).frame(maxWidth: .infinity, alignment: .leading)
            }
            ButtonRow(primary: 1.25) {
                Button("Deny", role: .destructive) {
                    Haptics.warning()
                    deny(nil)
                }
                .buttonStyle(ActionButtonStyle(.secondary, shape: .capsule, fullWidth: true))
                if feedback {
                    Button(replying ? "Send" : "Reply") { if replying { deny(reply) } else { replying = true } }
                        .disabled(replying && reply.allSatisfy(\.isWhitespace))
                        .buttonStyle(ActionButtonStyle(.secondary, shape: .capsule, fullWidth: true))
                }
                Button {
                    Haptics.success()
                    allow()
                } label: {
                    if sent { RingSpinner(size: 16, tint: Palette.textInverse) } else { Text("Allow once") }
                }
                .buttonStyle(ActionButtonStyle(.primary, shape: .capsule, fullWidth: true))
                // Return while typing a reply mustn't allow what the reply argues against.
                .keyboardShortcut(replying ? nil : KeyboardShortcut(.return, modifiers: []))
            }
            .disabled(sent || !online)
        }
    }
}
