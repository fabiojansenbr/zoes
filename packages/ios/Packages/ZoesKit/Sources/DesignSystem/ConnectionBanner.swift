import Domain
import SwiftUI

/// `marks` are the times `reading` can change, empty while the Mac is there; the banner redraws only then and reads the clock fresh, as a mark may be an older one.
@MainActor
public struct ConnectionBanner: View {
    public enum Reading: Sendable {
        case reconnecting
        /// A dial the user asked for, which they can call off.
        case retrying
        /// `savedAt`, in ms, is when what's on screen last came from the Mac.
        case unreachable(savedAt: Int?)
    }

    let name: String
    let marks: [Date]
    let reading: (Date) -> Reading?
    let retry: () -> Void
    let cancel: () -> Void

    public init(name: String, marks: [Date], reading: @escaping (Date) -> Reading?, retry: @escaping () -> Void, cancel: @escaping () -> Void) {
        self.name = name
        self.marks = marks
        self.reading = reading
        self.retry = retry
        self.cancel = cancel
    }

    public var body: some View {
        if !marks.isEmpty {
            TimelineView(.explicit(marks)) { _ in
                switch reading(.now) {
                case .reconnecting?: Banner.reconnecting(name)
                case .retrying?:
                    Banner("Reconnecting…", leading: .working, actionTitle: "Cancel") {
                        Haptics.tap()
                        cancel()
                    }
                case .unreachable(let savedAt)?:
                    Banner(Self.offline(name, savedAt: savedAt), leading: .icon(.offline), actionTitle: "Retry") {
                        Haptics.tap()
                        retry()
                    }
                case nil: EmptyView()
                }
            }
            .transition(.move(edge: .top).combined(with: .opacity))
        }
    }

    nonisolated static func offline(_ name: String, savedAt: Int?, timeZone: TimeZone = .current) -> String {
        savedAt.map { "Offline · Saved at \(TimeText.clock(ms: $0, timeZone: timeZone))" } ?? "Can’t reach \(name)"
    }
}
