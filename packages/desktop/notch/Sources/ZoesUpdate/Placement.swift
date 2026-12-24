import CoreGraphics
import Foundation

/// Follows Zoes' window only once two looks agree: macOS grows a new window into place.
struct Placement {
    private var last: CGRect?

    mutating func observe(_ frame: CGRect?) -> CGRect? {
        defer { last = frame }
        return frame == last ? frame : nil
    }

    static func largestWindow(of pids: [pid_t], in list: [[CFString: Any]], screenHeight: CGFloat) -> CGRect? {
        list.compactMap { window -> CGRect? in
            guard let pid = window[kCGWindowOwnerPID] as? pid_t, pids.contains(pid), window[kCGWindowLayer] as? Int == 0,
                  let bounds = window[kCGWindowBounds] as? NSDictionary, let frame = CGRect(dictionaryRepresentation: bounds) else { return nil }
            return CGRect(x: frame.minX, y: screenHeight - frame.maxY, width: frame.width, height: frame.height)
        }
        .max { $0.width * $0.height < $1.width * $1.height }
    }
}
