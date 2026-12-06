import DesignSystem
import Domain
import Stores
import SwiftUI

@MainActor
struct FileRowView: View, Equatable {
    let row: FileRow
    let count: Int?

    nonisolated static let indent: CGFloat = 18
    nonisolated static let height: CGFloat = 40

    var body: some View {
        HStack(spacing: Space.s) {
            Group {
                if row.entry.dir {
                    Image(systemName: "chevron.right")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Palette.text3.color)
                        .rotationEffect(.degrees(row.open ? 90 : 0))
                } else {
                    Color.clear
                }
            }
            .frame(width: 13)
            icon
            Text(row.entry.name)
                .font(.system(size: 15, weight: row.entry.dir ? .medium : .regular))
                .foregroundStyle((row.entry.ignored == true ? Palette.text3 : Palette.text).color)
                .lineLimit(1)
                .truncationMode(.middle)
            if row.entry.link == true {
                Image(systemName: "arrow.up.forward").font(.system(size: 10)).foregroundStyle(Palette.text3.color)
            }
            Spacer(minLength: Space.s)
            if row.loading {
                ProgressView().controlSize(.mini)
            }
            if let failure = row.failure {
                Text(failure).font(Typography.footnote).foregroundStyle(Palette.red.color).lineLimit(1)
            } else if let count, row.entry.git == nil {
                Text("\(count)").font(.system(size: 13)).foregroundStyle(Palette.text2.color)
            }
            if let letter = row.entry.git {
                Text(letter)
                    .font(.system(size: 13, weight: .bold, design: .monospaced))
                    .foregroundStyle(GitLetter.color(letter).color)
                    .accessibilityLabel(GitLetter.word(letter))
            }
        }
        .padding(.leading, Space.m + CGFloat(row.depth) * Self.indent)
        .padding(.trailing, row.failure == nil ? Space.m : HitTarget.minimum)
        .frame(minHeight: Self.height)
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder
    private var icon: some View {
        if row.entry.dir, row.open {
            OpenFolderIcon().foregroundStyle(Palette.text2.color).frame(width: 18, height: 18)
        } else {
            FileTypeIcon(row.entry.name, folder: row.entry.dir, size: 18)
        }
    }
}

private struct OpenFolderIcon: View {
    var body: some View {
        Canvas { canvas, box in
            let k = box.width / 24
            canvas.scaleBy(x: k, y: k)
            let stroke = StrokeStyle(lineWidth: 1.5, lineCap: .round, lineJoin: .round)
            for path in Self.paths { canvas.stroke(path, with: .foreground, style: stroke) }
        }
        .accessibilityHidden(true)
    }

    nonisolated static let paths: [Path] = {
        func corner(_ p: inout Path, _ corner: (CGFloat, CGFloat), to: (CGFloat, CGFloat), radius: CGFloat = 2) {
            p.addArc(tangent1End: CGPoint(x: corner.0, y: corner.1), tangent2End: CGPoint(x: to.0, y: to.1), radius: radius)
        }
        var back = Path()
        back.move(to: CGPoint(x: 3.5, y: 17))
        back.addLine(to: CGPoint(x: 3.5, y: 7.5))
        corner(&back, (3.5, 5.5), to: (5.5, 5.5))
        back.addLine(to: CGPoint(x: 9.5, y: 5.5))
        back.addLine(to: CGPoint(x: 11.5, y: 7.5))
        back.addLine(to: CGPoint(x: 17.5, y: 7.5))
        corner(&back, (19.5, 7.5), to: (19.5, 9.5))
        back.addLine(to: CGPoint(x: 19.5, y: 11))
        var front = Path()
        front.move(to: CGPoint(x: 3.5, y: 17))
        front.addLine(to: CGPoint(x: 5.9, y: 11.5))
        front.addQuadCurve(to: CGPoint(x: 7.3, y: 10.6), control: CGPoint(x: 6.4, y: 10.6))
        front.addLine(to: CGPoint(x: 20, y: 10.6))
        front.addQuadCurve(to: CGPoint(x: 20.9, y: 12), control: CGPoint(x: 21.2, y: 10.6))
        front.addLine(to: CGPoint(x: 18.6, y: 17.5))
        front.addQuadCurve(to: CGPoint(x: 16.8, y: 18.7), control: CGPoint(x: 18.2, y: 18.7))
        front.addLine(to: CGPoint(x: 5.2, y: 18.7))
        front.addQuadCurve(to: CGPoint(x: 3.5, y: 17), control: CGPoint(x: 3.5, y: 18.7))
        front.closeSubpath()
        return [back, front]
    }()
}
