import ChatModel
import DesignSystem
import Stores
import SwiftUI

/// A session on its way, laid out as its chat will be: the prompt, then its steps where the reply goes.
@MainActor
struct StartingThread: View {
    let creation: Creation?
    let rise: CGFloat
    let sent: AnyView?
    let edit: () -> Void
    let retry: () -> Void
    @State private var risen = false
    @State private var shown = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    /// Its agent is still coming up while this shows, though pocketd is done starting it.
    private var running: Creation? {
        var creation = creation
        creation?.done = false
        return creation
    }

    var body: some View {
        let rows = LaunchRow.rows(running)
        ScrollView {
            VStack(alignment: .leading, spacing: 22) {
                if let sent {
                    sent
                        // Else its text stays behind while the bubble rises.
                        .geometryGroup()
                        .offset(y: risen || reduceMotion ? 0 : max(rise - 68, 0))
                }
                StartingCard(rows: rows, failed: creation?.error != nil, edit: edit, retry: retry)
                    .opacity(shown ? 1 : 0)
                    .offset(y: shown || reduceMotion ? 0 : 10)
            }
            .padding(.horizontal, Space.l)
            .padding(.top, 2 * ListPadding.top)
            .padding(.bottom, ListPadding.bottom)
        }
        .scrollBounceBehavior(.basedOnSize)
        .scrollDismissesKeyboard(.interactively)
        .animation(reduceMotion ? nil : .smooth(duration: 0.25), value: rows)
        .onAppear {
            guard rise > 0 else { return (risen, shown) = (true, true) }
            withAnimation(.timingCurve(0.22, 1, 0.36, 1, duration: 0.46)) { risen = true }
            withAnimation(.easeOut(duration: 0.26).delay(0.24)) { shown = true }
        }
    }
}

@MainActor
private struct StartingCard: View {
    let rows: [LaunchRow]
    let failed: Bool
    let edit: () -> Void
    let retry: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 21, style: .continuous)
        VStack(alignment: .leading, spacing: 9) {
            Text(failed ? "Couldn’t start the session" : "Starting session").font(.system(size: 16, weight: .semibold)).foregroundStyle(Palette.text.color)
                .padding(.bottom, 2)
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in step(row) }
            if failed {
                if let why = rows.first(where: { $0.mark == .failed })?.note {
                    Text(why).font(.system(size: 13, design: .monospaced)).foregroundStyle(Palette.text2.color).textSelection(.enabled)
                        .padding(.horizontal, Space.m).padding(.vertical, 10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(Palette.fill2.color, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                }
                HStack(spacing: Space.s) {
                    Button("Edit setup", action: edit).buttonStyle(.action(.secondary, fullWidth: true))
                    Button("Try again", action: retry).buttonStyle(.action(.primary, fullWidth: true))
                }
                .padding(.top, 5)
            }
        }
        .padding(.horizontal, 17)
        .padding(.top, 15)
        .padding(.bottom, Space.l)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
    }

    private func step(_ row: LaunchRow) -> some View {
        HStack(spacing: 10) {
            Group {
                switch row.mark {
                case .done: Icon.check.image(size: 16).font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.green.color)
                case .running: StatusGlyph(.working)
                case .failed: Image(systemName: "xmark").font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.red.color)
                case .later: Circle().fill(Palette.text3.color).frame(width: 6, height: 6).opacity(0.5)
                }
            }
            .frame(width: 18, height: 20)
            Text(row.label).font(.system(size: 15)).lineLimit(1).layoutPriority(1)
                .foregroundStyle((row.mark == .failed ? Palette.red : row.mark == .running ? Palette.text : row.mark == .done ? Palette.text2 : Palette.text3).color)
            if row.mark != .failed, let note = row.note, !note.isEmpty {
                Text(note).font(.system(size: 13)).foregroundStyle(Palette.text3.color).lineLimit(1).truncationMode(.middle)
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityValue(row.mark == .done ? "Done" : row.mark == .running ? "In progress" : row.mark == .failed ? "Failed" : "Not started")
    }
}
