import DesignSystem
import SwiftUI

/// The line heading a settled reply, "Claude worked for 1m 4s"; a tap opens or shuts its work.
@MainActor
struct FoldRow: View {
    let label: String
    let open: Bool
    /// The reply just settled: its label fades in.
    let settled: Bool
    let toggle: () -> Void
    @State private var shown = true

    var body: some View {
        Button {
            Haptics.tap()
            toggle()
        } label: {
            FoldLine(label: label, open: open).frame(minHeight: 36)
        }
        .buttonStyle(.plain)
        .opacity(shown ? 1 : 0)
        .onChange(of: settled, initial: true) { _, settled in
            guard settled else { return }
            shown = false
            withAnimation(.easeOut(duration: 0.24)) { shown = true }
        }
        .accessibilityHint(open ? "Hides the work" : "Shows the work")
    }
}

/// What the agent is doing, under the reply it works on: its mark and a shimmering label whose time ticks.
@MainActor
struct LiveRow: View {
    let live: LiveContent
    let provider: String

    var body: some View {
        HStack(spacing: 6) {
            AgentTile(provider, size: 16)
            Ticking { now in Text(live.label(now: now)).monospacedDigit() }
            .shimmer()
        }
        .font(ChatFont.fold)
        .foregroundStyle(Palette.text2.color)
        .frame(minHeight: 36)
        .accessibilityAddTraits(.updatesFrequently)
    }
}
