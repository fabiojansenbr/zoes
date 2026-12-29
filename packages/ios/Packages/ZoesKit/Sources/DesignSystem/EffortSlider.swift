import SwiftUI

/// With `unsetFirst`, the first stop ("Default") leaves the effort unset and shows no fill.
@MainActor
public struct EffortSlider: View {
    let levels: [String]
    let selection: Int
    let unsetFirst: Bool
    let hint: String?
    let pick: (Int) -> Void
    @State private var drag: Double?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init(levels: [String], selection: Int, unsetFirst: Bool = false, hint: String? = nil, pick: @escaping (Int) -> Void) {
        self.levels = levels
        self.selection = selection
        self.unsetFirst = unsetFirst
        self.hint = hint
        self.pick = pick
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            GeometryReader { geometry in
                track(width: geometry.size.width)
            }
            .frame(height: 24)
            ViewThatFits(in: .horizontal) {
                ForEach(Self.labelSets(shown: shown, count: levels.count), id: \.self) { labels(at: $0) }
            }
            .frame(height: 14)
            .padding(.top, 8)
            if let hint {
                Text(hint).font(.system(size: 12)).foregroundStyle(Palette.text3.color).lineLimit(1).padding(.top, 6)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Effort")
        .accessibilityValue(levels.indices.contains(selection) ? levels[selection] : "")
        .accessibilityAdjustableAction { direction in
            switch direction {
            case .increment: choose(min(selection + 1, levels.count - 1))
            case .decrement: choose(max(selection - 1, 0))
            @unknown default: break
            }
        }
    }

    private func labels(at stops: [Int]) -> some View {
        StopLabels(stops: stops, count: levels.count) {
            ForEach(stops, id: \.self) { index in
                Button { choose(index) } label: {
                    // As wide as when picked, so picking never changes which fit.
                    Text(levels[index])
                        .fontWeight(.medium)
                        .hidden()
                        .overlay {
                            Text(levels[index])
                                .fontWeight(index == shown ? .medium : .regular)
                                .foregroundStyle((index == shown ? Palette.text : Palette.text3).color)
                        }
                        .font(.system(size: 12))
                        .fixedSize()
                        .padding(.vertical, 6)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
    }

    private var shown: Int { drag.map { Int($0.rounded()) } ?? selection }

    private func track(width: CGFloat) -> some View {
        let n = levels.count
        let position = drag ?? Double(selection)
        let x = Self.thumbX(position, count: n, width: width)
        let color = Self.color(at: position, levels: levels)
        let filled = !(unsetFirst && position == 0)
        return ZStack(alignment: .leading) {
            Capsule(style: .circular).fill(Palette.fill.color)
            if filled {
                Capsule(style: .circular)
                    .fill(LinearGradient(colors: [Self.rgb(color), Self.rgb(Self.lighter(color))], startPoint: .leading, endPoint: .trailing))
                    .frame(width: x + 12)
            }
            ForEach(0..<n, id: \.self) { i in
                let stop = Self.thumbX(Double(i), count: n, width: width)
                if abs(stop - x) > 14 {
                    Circle()
                        .fill(filled && stop < x ? Color.white.opacity(0.55) : Palette.text.color.opacity(0.22))
                        .frame(width: 4, height: 4)
                        .offset(x: stop - 2)
                }
            }
            Circle()
                .fill(LinearGradient(colors: [.white, Color(red: 0.933, green: 0.945, blue: 0.965)], startPoint: .top, endPoint: .bottom))
                .overlay(Circle().strokeBorder(Color.black.opacity(0.06), lineWidth: 0.5))
                .shadow(color: Color(red: 0.08, green: 0.09, blue: 0.16).opacity(0.14), radius: 1, y: 1)
                .shadow(color: Color(red: 0.08, green: 0.09, blue: 0.16).opacity(0.12), radius: 5, y: 4)
                .frame(width: 28, height: 28)
                .scaleEffect(drag == nil ? 1 : 1.055)
                .offset(x: x - 14)
        }
        .contentShape(Rectangle())
        .gesture(
            DragGesture(minimumDistance: 0)
                .onChanged { value in
                    let next = Self.position(atX: value.location.x, count: n, width: width)
                    if let drag, Int(drag.rounded()) != Int(next.rounded()) { Haptics.tap() }
                    drag = next
                }
                .onEnded { value in
                    let stop = Int(Self.position(atX: value.location.x, count: n, width: width).rounded())
                    withAnimation(reduceMotion ? .easeOut(duration: 0.15) : .spring(response: 0.3, dampingFraction: 0.7)) { drag = nil }
                    if stop != selection { pick(stop) }
                })
    }

    private func choose(_ index: Int) {
        guard index != selection else { return }
        Haptics.tap()
        pick(index)
    }

    /// From the track's end to its first stop.
    nonisolated static let inset: CGFloat = 12

    nonisolated static func thumbX(_ position: Double, count: Int, width: CGFloat) -> CGFloat {
        guard count > 1 else { return inset }
        return inset + CGFloat(position) * (width - inset * 2) / CGFloat(count - 1)
    }

    nonisolated static func position(atX x: CGFloat, count: Int, width: CGFloat) -> Double {
        guard count > 1, width > inset * 2 else { return 0 }
        return min(max(Double((x - inset) / (width - inset * 2)) * Double(count - 1), 0), Double(count - 1))
    }

    /// The stops to name, most first. `ViewThatFits` traps on two alike.
    nonisolated static func labelSets(shown: Int, count: Int) -> [[Int]] {
        let last = count - 1
        let farEnd = shown * 2 > last ? 0 : last
        return [Array(0..<count), [0, shown, last], [shown, farEnd], [shown]].map { Set($0).sorted() }
            .reduce(into: []) { sets, stops in if !sets.contains(stops) { sets.append(stops) } }
    }

    nonisolated static func labelRoom(_ widths: [CGFloat], stops: [Int], count: Int) -> CGFloat {
        let gap: CGFloat = 4
        /// How far a label reaches from its stop; one at an end is held at the track's edge, so it reaches further in.
        func reach(_ i: Int) -> CGFloat {
            stops[i] == 0 || stops[i] == count - 1 ? max(widths[i] / 2, widths[i] - inset) : widths[i] / 2
        }
        return stops.indices.dropFirst().reduce(widths.max() ?? 0) { room, i in
            max(room, inset * 2 + (reach(i - 1) + gap + reach(i)) * CGFloat(count - 1) / CGFloat(stops[i] - stops[i - 1]))
        }
    }

    nonisolated static let scale: [(names: Set<String>, rgb: UInt32)] = [
        (["low", "minimal", "default"], 0x70859C), (["medium"], 0x6E9CD7), (["high"], 0x8497F4), (["extra high", "xhigh", "very high"], 0xA294EF),
        (["max", "maximum"], 0xBB9FEB),
    ]

    nonisolated static func levelColor(_ level: String, index: Int, count: Int) -> UInt32 {
        if let named = scale.first(where: { $0.names.contains(level.lowercased()) }) { return named.rgb }
        let place = count > 1 ? Double(index) / Double(count - 1) : 0
        return scale[Int((place * Double(scale.count - 1)).rounded())].rgb
    }

    nonisolated static func color(at position: Double, levels: [String]) -> UInt32 {
        guard !levels.isEmpty else { return scale[0].rgb }
        let low = Int(position.rounded(.down)), high = min(low + 1, levels.count - 1)
        let t = position - Double(low)
        return mix(levelColor(levels[low], index: low, count: levels.count), levelColor(levels[high], index: high, count: levels.count), t)
    }

    nonisolated static func lighter(_ rgb: UInt32) -> UInt32 { mix(rgb, 0xFFFFFF, 0.17) }

    nonisolated static func mix(_ a: UInt32, _ b: UInt32, _ t: Double) -> UInt32 {
        func channel(_ shift: UInt32) -> UInt32 {
            let x = Double(a >> shift & 0xFF), y = Double(b >> shift & 0xFF)
            return UInt32((x + (y - x) * t).rounded()) << shift
        }
        return channel(16) | channel(8) | channel(0)
    }

    private static func rgb(_ value: UInt32) -> Color { Token.fixed(value << 8 | 0xFF).color }
}

private struct StopLabels: Layout {
    let stops: [Int]
    let count: Int

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let sizes = subviews.map { $0.sizeThatFits(.unspecified) }
        return CGSize(width: proposal.width ?? EffortSlider.labelRoom(sizes.map(\.width), stops: stops, count: count), height: sizes.map(\.height).max() ?? 0)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (stop, subview) in zip(stops, subviews) {
            let size = subview.sizeThatFits(.unspecified)
            let centre = EffortSlider.thumbX(Double(stop), count: count, width: bounds.width)
            let x = min(max(centre - size.width / 2, 0), bounds.width - size.width)
            subview.place(at: CGPoint(x: bounds.minX + x, y: bounds.midY), anchor: .leading, proposal: .unspecified)
        }
    }
}
