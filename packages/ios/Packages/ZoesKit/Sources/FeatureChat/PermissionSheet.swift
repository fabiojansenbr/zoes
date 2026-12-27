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
    @Environment(\.dynamicTypeSize) private var typeSize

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
                if answerable && typeSize.isAccessibilitySize { buttons.padding(.top, Space.section) }
            }
        } footer: {
            if answerable && !typeSize.isAccessibilitySize { buttons }
        }
    }

    private var status: String {
        if !answerable { return "\(who) wants to \(request.wants). Answer it on \(machine)." }
        return online ? "\(who) wants to \(request.wants) on \(machine)." : "Reconnect to \(machine) to answer this request."
    }

    private var subject: some View {
        VStack(alignment: .leading, spacing: 0) {
            let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 6)) : AnyLayout(HStackLayout(spacing: 6))
            layout {
                HStack(spacing: 6) {
                    Icon.folder.image(size: 14)
                    Text(project)
                }
                if let branch, !branch.isEmpty {
                    HStack(spacing: 6) {
                        Icon.branch.image(size: 13)
                        Text(branch)
                    }
                }
            }
            .font(Typography.footnote.weight(.medium))
            .foregroundStyle(Palette.text2.color)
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
            ViewThatFits(in: .horizontal) {
                HStack(spacing: Space.s) { actions }
                VStack(spacing: Space.s) { actions }
            }
            .font(Typography.groupHeader)
            .controlSize(.large)
            .buttonBorderShape(.capsule)
            .disabled(sent || !online)
        }
    }

    @ViewBuilder
    private var actions: some View {
        Button(role: .destructive) {
            Haptics.warning()
            deny(nil)
        } label: {
            Text("Deny").frame(maxWidth: .infinity)
        }
        .buttonStyle(.bordered)
        .tint(Palette.red.color)
        if feedback {
            Button {
                if replying { deny(reply) } else { replying = true }
            } label: {
                Text(replying ? "Send" : "Reply").frame(maxWidth: .infinity)
            }
            .disabled(replying && reply.allSatisfy(\.isWhitespace))
            .buttonStyle(.bordered)
        }
        Button {
            Haptics.success()
            allow()
        } label: {
            Group {
                if sent { RingSpinner(size: 16, tint: Palette.textInverse) } else { Text("Allow once").fixedSize(horizontal: true, vertical: false) }
            }
            .foregroundStyle(Palette.textInverse.color)
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(.borderedProminent)
        .tint(Palette.text.color)
        // Return while typing a reply mustn't allow what the reply argues against.
        .keyboardShortcut(replying ? nil : KeyboardShortcut(.return, modifiers: []))
    }
}
