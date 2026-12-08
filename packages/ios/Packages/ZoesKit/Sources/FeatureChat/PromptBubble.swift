import ChatModel
import DesignSystem
import Domain
import ImageIO
import SwiftUI

@MainActor
struct PromptBubble: View {
    let text: String
    let images: [String]
    let at: Int?
    /// Edit from here, when the chat can go back to before this prompt.
    var editFrom: (() -> Void)?

    var body: some View {
        let _ = BodyCount.hit("PromptBubble")
        BubbleBody(text: text, images: images)
            .contextMenu {
                Button("Copy", systemImage: "doc.on.doc") { Clipboard.copy(text) }
                if let editFrom {
                    Button("Edit from here", systemImage: "pencil") { editFrom() }
                }
            }
            .accessibilityHint(at.map { "Sent \(TimeText.clock(ms: $0))" } ?? "")
    }
}

/// The bubble itself, shared by prompts in the transcript and sends on their way.
@MainActor
struct BubbleBody: View {
    static let maxWidth: CGFloat = 300
    static let lineHeight: CGFloat = 24

    let text: String
    let images: [String]
    @State private var expanded = false
    @State private var fullHeight: CGFloat = 0
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var collapses: Bool { fullHeight > CGFloat(Bubble.collapsedLines) * Self.lineHeight + 1 }

    var body: some View {
        VStack(alignment: .trailing, spacing: 6) {
            if !images.isEmpty { ImageTiles(paths: images) }
            if !text.isEmpty {
                VStack(alignment: .leading, spacing: Space.s) {
                    BubbleText(text: text)
                        .frame(maxHeight: collapses && !expanded ? CGFloat(Bubble.collapsedLines) * Self.lineHeight : nil, alignment: .top)
                        .clipped()
                        .mask {
                            if collapses && !expanded {
                                LinearGradient(stops: [.init(color: .black, location: 0.6), .init(color: .clear, location: 1)], startPoint: .top, endPoint: .bottom)
                            } else {
                                Color.black
                            }
                        }
                        .background(alignment: .topLeading) {
                            BubbleText(text: text).hidden()
                                .onHeight { fullHeight = $0 }
                        }
                    if collapses {
                        Button {
                            let tween = Bubble.tween(fullHeight - CGFloat(Bubble.collapsedLines) * Self.lineHeight)
                            withAnimation(reduceMotion ? nil : .timingCurve(0.22, 1, 0.36, 1, duration: tween)) {
                                expanded.toggle()
                            }
                        } label: {
                            HStack(spacing: Space.xs) {
                                Text(expanded ? "Show less" : "Show more")
                                Image(systemName: expanded ? "chevron.up" : "chevron.down").imageScale(.small)
                            }
                            .font(ChatFont.caption.weight(.medium))
                            .foregroundStyle(Palette.text2.color)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(Palette.fill.color, in: UnevenRoundedRectangle(topLeadingRadius: 20, bottomLeadingRadius: 20, bottomTrailingRadius: 6, topTrailingRadius: 20, style: .continuous))
                .frame(maxWidth: Self.maxWidth, alignment: .trailing)
            }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
    }
}

/// A prompt's paragraphs and quotes, with skills and files as chips, links underlined and code in mono.
@MainActor
struct BubbleText: View {
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s) {
            ForEach(Array(Bubble.blocks(text).enumerated()), id: \.offset) { _, block in
                let line = Self.styled(block.segments)
                    .lineSpacing(BubbleBody.lineHeight - 17 * 1.19)
                    .foregroundStyle((block.kind == .quote ? Palette.text2 : Palette.text).color)
                    .fixedSize(horizontal: false, vertical: true)
                    .promptChips(block.segments)
                if block.kind == .quote {
                    line
                        .padding(.leading, PromptStyle.quoteInset)
                        .overlay(alignment: .leading) {
                            Capsule().fill(Palette.text.color.opacity(PromptStyle.barOpacity)).frame(width: PromptStyle.barWidth)
                        }
                } else {
                    line
                }
            }
        }
        .font(ChatFont.bubble)
        .textSelection(.enabled)
    }

    static func styled(_ segments: [Bubble.Segment]) -> Text {
        segments.reduce(Text(verbatim: "")) { acc, s in
            switch s.kind {
            case .plain: Text("\(acc)\(Text(verbatim: s.text))")
            case .command: Text("\(acc)\(chip(s.text, .chip))")
            case .mention: Text("\(acc)\(chip("@" + s.text, .chip))")
            case .code: Text("\(acc)\(chip(s.text, .code))")
            case .link(let url): Text("\(acc)\(link(s.text, url))")
            }
        }
    }

    private static func chip(_ text: String, _ kind: PromptStyle.Chip) -> Text {
        // Thin spaces pad the fill; they take the chip's mark so the renderer boxes them with it.
        let pad = Text(verbatim: "\u{2009}")
        let body = Text(verbatim: text)
            .font(.system(size: kind == .chip ? PromptStyle.chipSize : PromptStyle.codeSize, weight: kind == .chip ? .medium : .regular, design: .monospaced))
            .foregroundStyle((kind == .chip ? Palette.accent : Palette.text).color)
        let whole = Text("\(pad)\(body)\(pad)")
        if #available(macOS 15, *) { return whole.customAttribute(BubbleChip(kind: kind)) }
        return whole
    }

    private static func link(_ text: String, _ url: String) -> Text {
        var piece = AttributedString(text)
        piece.link = URL(string: url)
        piece.foregroundColor = Palette.accent.color
        piece.underlineStyle = .single
        return Text(piece)
    }
}

extension View {
    /// Boxes the chips and code in `segments`; only text holding them takes the renderer.
    @ViewBuilder
    func promptChips(_ segments: [Bubble.Segment]) -> some View {
        if #available(macOS 15, *), segments.contains(where: { $0.kind.isChip || $0.kind == .code }) {
            textRenderer(BubbleChipRenderer())
        } else {
            self
        }
    }
}

/// The phone sees only an image's path on the Mac, so a tile names the file, unless `promptImages` can load it.
@MainActor
struct ImageTiles: View {
    let paths: [String]

    var body: some View {
        HStack(spacing: 6) {
            ForEach(paths, id: \.self) { ImageTile(path: $0) }
        }
    }
}

extension EnvironmentValues {
    /// Set only by gallery scenes, as the phone can't read them.
    @Entry var promptImages: [String: Data] = [:]
}

@MainActor
private struct ImageTile: View {
    let path: String
    @Environment(\.promptImages) private var images
    @State private var image: CGImage?

    var body: some View {
        Group {
            if let image {
                Image(decorative: image, scale: 1).interpolation(.none).resizable().scaledToFill()
            } else {
                VStack(spacing: 2) {
                    Icon.photo.image(size: 18).font(.system(size: 16))
                    Text(FileChip.name(path)).font(.system(size: 11)).lineLimit(1).truncationMode(.middle)
                }
                .foregroundStyle(Palette.text2.color)
                .padding(4)
            }
        }
        .frame(width: 64, height: 64)
        .cardBackground(Palette.fill2, radius: Radius.card, line: Palette.line)
        .clipShape(RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
        .accessibilityLabel(path)
        .task(id: path) {
            guard let data = images[path] else { return }
            image = await Self.decode(data)
        }
    }

    nonisolated private static func decode(_ data: Data) async -> CGImage? {
        CGImageSourceCreateWithData(data as CFData, nil).flatMap { CGImageSourceCreateImageAtIndex($0, 0, nil) }
    }
}
