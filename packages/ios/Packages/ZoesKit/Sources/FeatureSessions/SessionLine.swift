import DesignSystem
import Domain
import SwiftUI

/// The line under a row's title: what the session wants, then where it runs.
struct SessionLine: Hashable {
    enum Part: Hashable {
        case state(String, Token)
        case project(String)
        case branch(String)
        case local(String)
        case thread
        case text(String)
    }

    var pinned = false
    var parts: [Part]

    var isEmpty: Bool { !pinned && parts.isEmpty }
}

@MainActor
struct SessionLineView: View {
    let line: SessionLine
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.projectFace) private var face
    @ScaledMetric(relativeTo: .subheadline) private var fontSize: CGFloat = 15

    init(_ line: SessionLine) {
        self.line = line
    }

    var body: some View {
        let stacked = typeSize.isAccessibilitySize
        let layout = stacked ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2)) : AnyLayout(HStackLayout(spacing: 6))
        layout {
            if line.pinned {
                Icon.pin.image(size: 13).foregroundStyle(Palette.text3.color).accessibilityLabel("Pinned")
            }
            ForEach(Array(line.parts.enumerated()), id: \.offset) { index, part in
                if index > 0, !stacked { Text("·").foregroundStyle(Palette.text3.color).accessibilityHidden(true) }
                view(part)
            }
        }
        .font(.system(size: fontSize))
        .foregroundStyle(Palette.text2.color)
        .lineLimit(stacked ? 2 : 1)
    }

    @ViewBuilder
    private func view(_ part: Part) -> some View {
        switch part {
        case .state(let text, let color):
            Text(text).fontWeight(.medium).foregroundStyle(color.color).layoutPriority(2)
        case .project(let name):
            HStack(spacing: 6) {
                ProjectMark(name: name, face: face(name))
                Text(name)
            }
            .layoutPriority(1)
        case .branch(let name): labelled(name, .branch)
        case .local(let name): labelled(name, .laptop)
        case .thread: labelled("Thread", .sessions)
        case .text(let text): Text(text).truncationMode(.middle)
        }
    }

    private typealias Part = SessionLine.Part

    private func labelled(_ text: String, _ icon: Icon) -> some View {
        HStack(spacing: 5) {
            icon.image(size: 14).foregroundStyle(Palette.text3.color).accessibilityHidden(true)
            Text(text).truncationMode(.middle)
        }
    }
}

/// A project's icon at a line of text's height, without the tile.
@MainActor
private struct ProjectMark: View {
    let name: String
    let face: ProjectFace

    var body: some View {
        if case .pixel(let icon) = face, let image = icon.image {
            Image(decorative: image, scale: 1).interpolation(.none).resizable().frame(width: 16, height: 16)
        } else {
            ProjectInitial(name)
        }
    }
}
