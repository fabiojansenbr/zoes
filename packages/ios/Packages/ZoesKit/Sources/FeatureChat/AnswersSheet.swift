import ChatModel
import DesignSystem
import SwiftUI

/// What the user answered, as the agent's own result keeps it.
@MainActor
struct AnswersSheet: View {
    let answers: [Answer]
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        FittedSheet {
            HStack {
                Text("Your answers").font(TextStyle.title.weight(.bold).font).foregroundStyle(Palette.text.color).accessibilityAddTraits(.isHeader)
                Spacer()
                CircleButton(.close, label: "Close", large: true) { dismiss() }
            }
        } content: {
            VStack(alignment: .leading, spacing: Space.section) {
                ForEach(answers, id: \.question) { answer in
                    VStack(alignment: .leading, spacing: Space.xs) {
                        Text(titleAndBody(answer.question).title).font(Typography.callout.weight(.semibold)).foregroundStyle(Palette.text.color)
                        Text(answer.text).font(Typography.callout).foregroundStyle(Palette.text2.color).textSelection(.enabled)
                    }
                    .accessibilityElement(children: .combine)
                }
            }
        } footer: {
            EmptyView()
        }
    }
}
