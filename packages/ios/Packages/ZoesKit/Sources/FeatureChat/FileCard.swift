import DesignSystem
import Domain
import FileIcons
import Foundation
import MarkdownModel
import MarkdownView
import SwiftUI

/// A file a reply links on a line of its own, drawn as a card.
struct SentFile: Equatable {
    let link: MarkdownLink
    let name: String
    /// Its type and folder, `PDF · /home/dev/out`.
    let detail: String

    /// nil for a link to the web, to a session or to a folder.
    init?(_ destination: String) {
        guard let link = MarkdownLink.target(destination), case .file(let path, _) = link, !path.hasSuffix("/") else { return nil }
        self.link = link
        name = FileText.baseName(path)
        let type = (name as NSString).pathExtension.uppercased()
        detail = [type, FileText.folder(path)].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// The files of markdown that is one paragraph of nothing but links to files; nil for anything else.
    static func all(in markdown: String) -> [SentFile]? {
        let trimmed = markdown.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("["), trimmed.hasSuffix(")"), let blocks = MarkdownCache.shared.documentIfCheap(markdown)?.blocks,
            blocks.count == 1, case .paragraph(let inlines) = blocks[0].block, let links = inlines.onlyLinks
        else { return nil }
        let files = links.compactMap(SentFile.init)
        return files.count == links.count ? files : nil
    }
}

@MainActor
struct FileCard: View {
    let file: SentFile
    let open: () -> Void

    var body: some View {
        Button {
            Haptics.tap()
            open()
        } label: {
            HStack(spacing: Space.m) {
                MaterialIcon(file.name, size: 24)
                VStack(alignment: .leading, spacing: 2) {
                    Text(file.name).font(.system(size: 17)).foregroundStyle(Palette.text.color)
                    if !file.detail.isEmpty {
                        Text(file.detail).font(ChatFont.caption).foregroundStyle(Palette.text2.color)
                    }
                }
                .lineLimit(1)
                .truncationMode(.middle)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, Space.m)
            .frame(minHeight: 56)
            .cardBackground()
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.vertical, 2)
    }
}
