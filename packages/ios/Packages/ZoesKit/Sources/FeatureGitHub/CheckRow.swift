import DesignSystem
import SwiftUI
import Wire

@MainActor
struct CheckRow: View {
    let run: CheckRun
    @Environment(\.openURL) private var openURL

    nonisolated static func status(_ outcome: String) -> String {
        switch outcome {
        case "failed": "Failed"
        case "pending": "Running"
        case "skipped": "Skipped"
        default: "Passed"
        }
    }

    @ViewBuilder private var mark: some View {
        switch run.outcome {
        case "failed": StatusGlyph(.status(.failed))
        case "pending": StatusGlyph(.status(.working))
        case "skipped": StatusGlyph(.status(.idle))
        default: Seal()
        }
    }

    var body: some View {
        Button {
            if let url = run.url.flatMap(URL.init(string:)) { openURL(url) }
        } label: {
            HStack(spacing: Space.m) {
                mark.frame(width: 18)
                VStack(alignment: .leading, spacing: Space.xxs) {
                    Text(run.name).font(.system(size: 15, weight: .medium)).foregroundStyle(Palette.text.color).lineLimit(1)
                    Text(Self.status(run.outcome)).textStyle(.meta).foregroundStyle(Palette.text2.color)
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, Space.m)
            .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("\(run.name), \(run.outcome)")
    }
}
