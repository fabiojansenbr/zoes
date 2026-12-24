import SwiftUI

/// A prompt as the chat shows it once sent, for a session that has no chat yet.
@MainActor
public struct SentPrompt: View {
    let text: String
    let images: [String]

    public init(text: String, images: [String]) {
        self.text = text
        self.images = images
    }

    public var body: some View { BubbleBody(text: text, images: images) }
}
