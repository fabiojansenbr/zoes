import Foundation

/// The scripts the desktop runs in an agent's page, copied from `packages/desktop/crates/web/src/page` so the phone
/// reads and drives a page exactly as the desktop's WKWebView does; a test keeps the copies the same.
enum BrowserScripts {
    static let names = ["control", "pointer", "console", "heard"]

    static func text(_ name: String) -> String {
        guard let url = Bundle.module.url(forResource: name, withExtension: "js", subdirectory: "browser") else { return "" }
        return (try? String(contentsOf: url, encoding: .utf8)) ?? ""
    }

    /// Snapshot and act, given the arguments, the pointer and whether to commit a step: see control.js.
    static let control = text("control")
    static let pointer = text("pointer")
    /// Keeps the page's last console messages for `browser_console`.
    static let console = text("console")
    /// Tells the app the user pressed or typed.
    static let heard = text("heard")
}
