import CoreGraphics

/// How the composer's draft wraps, from its measured heights: what decides where the text stands and how tall it gets.
struct ComposerLines: Equatable {
    /// How tall one line is, and two.
    var one: CGFloat = 0
    var two: CGFloat = 0
    /// The draft's height wrapped beside the buttons, and wrapped over them.
    var beside: CGFloat = 0
    var above: CGFloat = 0
    /// An iPhone on its side: over the keyboard there's no room for the text and the buttons both.
    var short = false

    /// A draft this long offers the expanded composer.
    static let expandable = 4

    var measured: Bool { pitch > 0 && beside > 0 && above > 0 }

    /// Judged beside the buttons alone: over them the text is wider, and could fit one line and flip back.
    var stacks: Bool { !short && rows(beside) > 1 }

    var rows: Int { rows(stacks ? above : beside) }

    var offersExpand: Bool { stacks && rows >= Self.expandable }

    /// The editor's height, scrolling past `maxRows`.
    func height(maxRows: Int) -> CGFloat { one + CGFloat(min(rows, maxRows) - 1) * pitch }

    func fitting(_ height: CGFloat) -> Int { pitch > 0 ? max(Int((height - one) / pitch + 0.01) + 1, 1) : 1 }

    private var pitch: CGFloat { one > 0 ? two - one : 0 }

    private func rows(_ height: CGFloat) -> Int {
        pitch > 0 ? max(Int(((height - one) / pitch).rounded()) + 1, 1) : 1
    }
}
