import DesignSystem
import Stores

extension ConnectionBanner {
    /// Same as FeaturePairing's `init(host:)`: features don't import each other.
    init(host: HostModel) {
        let retrying = host.retrying
        self.init(name: host.name, marks: host.reachabilityMarks) {
            switch host.reachability(at: $0) {
            case .connecting where retrying, .reconnecting where retrying, .unreachable where retrying: .retrying
            case .reconnecting: .reconnecting
            case .unreachable: .unreachable(savedAt: host.staleAsOf(at: $0))
            default: nil
            }
        } retry: {
            host.retry()
        } cancel: {
            host.cancelRetry()
        }
    }
}
