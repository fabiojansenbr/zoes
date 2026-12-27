import MarkdownView
import SwiftUI

/// The PR's description as markdown.
@MainActor
struct PrDescription: View {
    let markdown: String
    /// The PR's page, which a link into the repository resolves against.
    let url: String
    let head: String
    @Environment(\.openURL) private var openURL

    init(_ markdown: String, url: String, head: String) {
        self.markdown = markdown
        self.url = url
        self.head = head
    }

    var body: some View {
        MarkdownView(markdown, style: .compact) { link in
            switch link {
            case .web(let url): openURL(url)
            case .file(let path, let line): PullRequestText.blob(url: url, head: head, path: path, line: line).map { openURL($0) }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
