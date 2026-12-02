/// Which of a cloud machine's addresses to dial: the `api`'s order, each tried in turn before a backoff (decision 14).
/// A certificate with the wrong key gets the list fetched once more, then that address is skipped.
public struct DirectRoute: Hashable, Sendable {
    public enum Failure: Sendable {
        case dropped
        case wrongKey
    }

    public enum Step: Hashable, Sendable {
        /// Dial the next address now.
        case next
        /// Every address had its turn: wait out the backoff, then start again from the first.
        case backoff
        /// Fetch the machine again, then dial from the first address.
        case refetch
    }

    public private(set) var addresses: [String]
    public private(set) var pin: String
    private var next = 0
    private var tried = 0
    private var skipped: Set<String> = []
    private var refetched = false

    /// `addresses` are `ip:port` of the machine's TLS port; repeats and malformed ones are dropped.
    public init(addresses: [String], pin: String) {
        var seen: Set<String> = []
        self.addresses = addresses.filter { PairingLink.isHost($0) && seen.insert($0).inserted }
        self.pin = pin
    }

    private var open: [String] { addresses.filter { !skipped.contains($0) } }

    /// The address to dial now; nil when the machine lists none left to try.
    public var current: String? {
        let open = open
        return open.isEmpty ? nil : open[next % open.count]
    }

    public mutating func failed(_ failure: Failure) -> Step {
        if failure == .wrongKey, let current {
            if !refetched {
                refetched = true
                return .refetch
            }
            skipped.insert(current)
        } else {
            next += 1
        }
        tried += 1
        guard tried >= addresses.count || open.isEmpty else { return .next }
        restart()
        // A new round may find the machine's key changed again, so it may fetch once more.
        skipped = []
        refetched = false
        return .backoff
    }

    /// The link came up: the next dial starts again from the first address.
    public mutating func connected() {
        restart()
    }

    /// The machine as the `api` lists it now.
    public mutating func refetched(addresses: [String], pin: String) {
        let fresh = DirectRoute(addresses: addresses, pin: pin)
        self.addresses = fresh.addresses
        self.pin = pin
        restart()
    }

    private mutating func restart() {
        next = 0
        tried = 0
    }
}
