import CoreGraphics

/// The metrics of a flat list's rows: a tile, then the text, edge to edge on the screen's background.
public enum FlatRow {
    public static let margin: CGFloat = 20
    public static let tile: CGFloat = 44
    public static let gap: CGFloat = 13
    public static let textInset = margin + tile + gap
}
