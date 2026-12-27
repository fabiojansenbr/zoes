import ChatModel
import DesignSystem
import SwiftUI

/// Where the agent asked something: the answers it got, which a tap reads again, or that none came.
@MainActor
struct QuestionMarker: View {
    let question: AskedQuestion
    @State private var reading = false

    var body: some View {
        switch question {
        case .answered(let answers):
            DetailsPill(open: { reading = true }, hint: "Shows your answers") {
                Icon.check.image(size: 13).font(.system(size: 12, weight: .semibold)).foregroundStyle(Palette.green.color)
                Text(answers.count == 1 ? "1 answer sent" : "\(answers.count) answers sent")
            }
            .sheet(isPresented: $reading) { AnswersSheet(answers: answers) }
        case .unread(let text):
            Text(text).font(ChatFont.small).foregroundStyle(Palette.text2.color)
        }
    }
}
