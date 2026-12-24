import Foundation

enum BrowserLink {
    /// App Store pages stay with the system, which opens them in the App Store app.
    private static let storeHosts: Set = ["apps.apple.com", "itunes.apple.com"]

    static func opensInApp(_ url: URL) -> Bool {
        guard isWeb(url), let host = url.host()?.lowercased() else { return false }
        return !storeHosts.contains(host)
    }

    static func isWeb(_ url: URL) -> Bool {
        ["http", "https"].contains(url.scheme?.lowercased())
    }

    enum Move: Equatable {
        case load
        case leave
        case stop
    }

    /// What the browser does when its main frame is sent to `url`. `file` is the HTML preview it started from, if any: only
    /// a tapped link leaves that page, never its own script.
    static func move(to url: URL, tapped: Bool, onFile: Bool, file: URL?) -> Move {
        if url.scheme?.lowercased() == "about" { return .load }
        if url.isFileURL { return file.map { url.path == $0.path } == true ? .load : .stop }
        if tapped, !opensInApp(url) { return .leave }
        guard isWeb(url) else { return .stop }
        return onFile && !tapped ? .stop : .load
    }
}

struct BrowserTitle: Equatable {
    var name: String
    var detail: String
    var secure = false

    static func web(_ url: URL, title: String, loading: Bool, secure: Bool) -> BrowserTitle {
        let host = url.host() ?? url.absoluteString
        let title = title.trimmingCharacters(in: .whitespacesAndNewlines)
        return BrowserTitle(
            name: host.hasPrefix("www.") ? String(host.dropFirst(4)) : host,
            detail: !title.isEmpty ? title : loading ? "Loading…" : "Web page",
            secure: secure && url.scheme?.lowercased() == "https")
    }
}
