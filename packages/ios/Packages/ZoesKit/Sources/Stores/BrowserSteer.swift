import Foundation
import Network

/// Who steers an agent's tab on the phone, as the desktop's `Steer` does. The agent and its user share it: either may
/// follow a link to any site, and the agent looks again after the user steps in.
@MainActor
public final class BrowserSteer {
    /// How long the user leaves the page alone before the agent goes on.
    public static let idle: Duration = .seconds(2)
    /// How long after the user's touch a navigation still counts as theirs.
    static let follows: Duration = .seconds(2)

    private let now: () -> ContinuousClock.Instant
    public private(set) var active = false
    /// The local servers opened in this tab. A site may send the tab back to one, as a sign-in does.
    private var opened: Set<String> = []
    /// Whether the page on screen is a local server's, and whether the one on its way is.
    private var here = false
    private var bound = false
    /// What the user has done to the page, and how much of it the agent has looked at.
    public private(set) var acts: UInt64 = 0
    private var seen: UInt64 = 0
    private var lastAct: ContinuousClock.Instant?
    /// The user's last touch the app itself saw, which no page can fake.
    private var hand: ContinuousClock.Instant?
    /// The agent's last step on the page.
    private var step: ContinuousClock.Instant?
    /// Navigations the tab let through, so a click can tell it led somewhere.
    public private(set) var moves: UInt64 = 0
    private var blockedSite: String?
    /// The user took the page over, holding the agent off until they hand it back.
    public private(set) var taken = false

    public init(now: @escaping () -> ContinuousClock.Instant = { .now }) {
        self.now = now
    }

    public func start() {
        stop()
        active = true
    }

    public func stop() {
        active = false
        taken = false
        opened = []
        blockedSite = nil
        here = false
        bound = false
        lastAct = nil
        hand = nil
        step = nil
        seen = acts
    }

    /// The user or the agent asked for `url` by its address, which needs no leave.
    public func open(_ url: URL) {
        if active, BrowserAddress.isLocal(url), let site = BrowserAddress.origin(url) { opened.insert(site) }
    }

    /// Whether the tab, or a frame in its page, may go to `url`. A website can't take it to a local server the tab never
    /// opened, where the agent could be led to act on what only the user's network reaches; the user's own touch can.
    public func allows(_ url: URL, frame: Bool = false) -> Bool {
        guard active else { return true }
        guard let site = BrowserAddress.origin(url) else { return false }
        let local = BrowserAddress.isLocal(url)
        if local {
            if !(here && bound), !opened.contains(site), !byHand {
                blockedSite = site
                return false
            }
            opened.insert(site)
        }
        if !frame {
            bound = local
            moves += 1
        }
        return true
    }

    /// A page committed.
    public func arrive(_ url: URL) {
        here = BrowserAddress.isLocal(url)
        bound = here
    }

    /// The page on its way never came.
    public func stay() {
        bound = here
    }

    /// The user touched the page, as the app saw it.
    public func touch() {
        guard active else { return }
        hand = now()
        heard()
    }

    /// The page says the user pressed or typed. It could be lying, so this only holds the agent back.
    public func heard() {
        guard active else { return }
        lastAct = now()
        acts += 1
    }

    public func stepped() {
        step = now()
    }

    private var byHand: Bool {
        guard let hand, now() - hand < Self.follows else { return false }
        return step.map { $0 < hand } ?? true
    }

    /// The agent has looked at the page as it was after `acts`.
    public func see(_ acts: UInt64) {
        seen = acts
    }

    /// The user did something to the page the agent hasn't looked at.
    public var unseen: Bool { acts != seen }

    public var userBusy: Bool { lastAct.map { now() - $0 < Self.idle } ?? false }

    public var wasBlocked: Bool { blockedSite != nil }

    /// Why the tab stayed where it was, told once.
    public func blocked() -> String? {
        guard let site = blockedSite else { return nil }
        blockedSite = nil
        return "The page tried to open \(site.prefix(120)), a local address this tab hasn't opened. Only if the user asked for it, use browser_open."
    }

    /// The user takes the page over, or hands it back. The agent then looks again: the page may have moved on.
    public func take(_ on: Bool) {
        if taken, !on { acts += 1 }
        taken = on && active
    }
}

/// What the phone's tab makes of an address.
public enum BrowserAddress {
    /// The origin of a web page without credentials, the only kind an agent opens.
    public static func origin(_ url: URL) -> String? {
        guard let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https", let host = url.host, !host.isEmpty,
            url.user == nil, url.password == nil
        else { return nil }
        let shown = host.contains(":") ? "[\(host)]" : host
        let port = url.port.flatMap { (scheme == "http" && $0 == 80) || (scheme == "https" && $0 == 443) ? nil : $0 }
        return "\(scheme)://\(shown.lowercased())" + (port.map { ":\($0)" } ?? "")
    }

    /// A web page an agent may open: HTTP(S) without credentials.
    public static func page(_ text: String) -> URL? {
        guard let url = URL(string: text), origin(url) != nil else { return nil }
        return url
    }

    /// Whether `url` names a server only this phone or its network reaches. Goes by the name: one that resolves to such
    /// an address isn't looked up.
    public static func isLocal(_ url: URL) -> Bool {
        guard var host = url.host?.lowercased(), !host.isEmpty else { return false }
        if host.hasPrefix("["), host.hasSuffix("]") { host = String(host.dropFirst().dropLast()) }
        if let v4 = IPv4Address(host), host.split(separator: ".").count == 4 { return local(v4) }
        if let v6 = IPv6Address(host) {
            let bytes = [UInt8](v6.rawValue)
            let first = UInt16(bytes[0]) << 8 | UInt16(bytes[1])
            return v6.isLoopback || v6 == .any || first & 0xfe00 == 0xfc00 || first & 0xffc0 == 0xfe80 || v6.asIPv4.map(local) == true
        }
        let name = host.hasSuffix(".") ? String(host.dropLast()) : host
        return !name.contains(".") || [".localhost", ".local", ".internal", ".lan", ".home.arpa", ".ts.net"].contains { name.hasSuffix($0) }
    }

    /// Whether `url` names this phone itself, which isn't where the agent's servers run.
    public static func isLoopback(_ url: URL) -> Bool {
        guard var host = url.host?.lowercased() else { return false }
        if host.hasPrefix("["), host.hasSuffix("]") { host = String(host.dropFirst().dropLast()) }
        if let v4 = IPv4Address(host), host.split(separator: ".").count == 4 { return v4.rawValue.first == 127 || v4 == .any }
        if let v6 = IPv6Address(host) { return v6.isLoopback || v6 == .any }
        let name = host.hasSuffix(".") ? String(host.dropLast()) : host
        return name == "localhost" || name.hasSuffix(".localhost")
    }

    private static func local(_ ip: IPv4Address) -> Bool {
        let b = [UInt8](ip.rawValue)
        // 100.64/10 is the carrier range Tailscale gives its machines.
        return b[0] == 127 || b[0] == 10 || b[0] == 0 || (b[0] == 172 && (16..<32).contains(b[1])) || (b[0] == 192 && b[1] == 168)
            || (b[0] == 169 && b[1] == 254) || (b[0] == 100 && (64..<128).contains(b[1]))
    }
}
