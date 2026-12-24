import DesignSystem
import SwiftUI

/// Who a reply is from, over it.
@MainActor
struct SpeakerRow: View {
    let who: String
    let provider: String

    var body: some View {
        HStack(spacing: Space.s) {
            AgentTile(provider, size: 22)
            Text(who).font(.system(size: 15, weight: .semibold)).foregroundStyle(Palette.text.color)
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// What the agent is doing, under the reply it works on, with its time ticking; a tap opens the reply's activity.
@MainActor
struct LiveRow: View {
    let live: LiveContent
    let open: () -> Void

    var body: some View {
        DetailsPill(open: open, hint: "Shows the activity so far") {
            RingSpinner(size: 13, tint: Palette.text2)
            Ticking { now in Text(live.label(now: now)).monospacedDigit() }
                .shimmer()
        }
        .accessibilityAddTraits(.updatesFrequently)
    }
}

/// The capsule under a reply that opens what the agent did in it.
@MainActor
struct DetailsPill<Content: View>: View {
    let open: () -> Void
    var hint = "Shows this turn's changes and activity"
    @ViewBuilder let content: Content

    var body: some View {
        Button {
            Haptics.tap()
            open()
        } label: {
            HStack(spacing: 6) {
                content
                Image(systemName: "chevron.right").font(.system(size: 10, weight: .semibold)).foregroundStyle(Palette.text3.color)
            }
            .font(.system(size: 14, weight: .medium))
            .foregroundStyle(Palette.text2.color)
            .lineLimit(1)
            .padding(.horizontal, Space.m)
            .frame(minHeight: 34)
            .background(Palette.fill.color, in: Capsule())
            .padding(.vertical, 5)
            .contentShape(Rectangle())
        }
        .buttonStyle(.pressable)
        .accessibilityHint(hint)
    }
}
