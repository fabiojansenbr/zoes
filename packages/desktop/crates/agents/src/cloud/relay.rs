//! How each of the account's machines is reached.

use super::Machine;
use crate::direct::Reach;

/// How a machine row's dot shows.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Dot {
    Live,
    Waiting,
    Off,
}

/// A machine row's line under its name, and the advice under that when it can't be reached.
#[derive(Clone, Debug, PartialEq)]
pub struct Line {
    pub dot: Dot,
    pub text: String,
    pub advice: Option<String>,
}

fn sessions(n: usize) -> String {
    if n == 1 { "1 session".into() } else { format!("{n} sessions") }
}

/// "3h", "5m", "2d".
fn ago(ms: i64) -> String {
    match ms.max(0) / 60_000 {
        0 => "now".into(),
        m if m < 60 => format!("{m}m"),
        m if m < 24 * 60 => format!("{}h", m / 60),
        m => format!("{}d", m / (24 * 60)),
    }
}

/// What an account machine's row says. `reach` is this Mac's own link to it; `sessions` is how many it reports over
/// that link.
pub fn machine_line(m: &Machine, reach: Option<&Reach>, sessions_seen: Option<usize>, now: i64) -> Line {
    let joined = |parts: Vec<String>| parts.into_iter().filter(|p| !p.is_empty()).collect::<Vec<_>>().join(" \u{b7} ");
    let os = m.os.clone().unwrap_or_default();
    match reach {
        Some(Reach::Connected { .. }) => {
            Line { dot: Dot::Live, text: joined(vec!["Connected".into(), os, sessions_seen.map(sessions).unwrap_or_default()]), advice: None }
        }
        Some(Reach::Unreachable(_)) => {
            let seen = m.last_seen_at.map(|at| format!("Last seen {}", ago(now - at))).unwrap_or_else(|| "Not reached".into());
            let advice = format!("Can't reach {}. Install Tailscale on both devices, or join the same network.", m.name);
            Line { dot: Dot::Off, text: joined(vec![seen, os]), advice: Some(advice) }
        }
        Some(Reach::Connecting) | None => Line { dot: Dot::Waiting, text: "Connecting\u{2026}".into(), advice: None },
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::cloud::Route;

    const MINUTE: i64 = 60_000;

    fn machine(id: &str, route: Option<Route>) -> Machine {
        Machine {
            host_id: id.into(),
            name: format!("{id}-mac"),
            public_key: String::new(),
            addresses: Vec::new(),
            updated_at: 0,
            os: None,
            last_seen_at: None,
            route,
        }
    }

    #[test]
    fn a_machine_row_says_how_this_mac_reaches_it() {
        let now = 1_800_000_000_000;
        let mut m = machine("studio", Some(Route::Network));
        m.os = Some("macOS 15.1".into());
        m.last_seen_at = Some(now - 3 * 60 * MINUTE);
        let up = Reach::Connected { address: "100.64.0.9:4518".into() };
        assert_eq!(machine_line(&m, Some(&up), Some(3), now).text, "Connected \u{b7} macOS 15.1 \u{b7} 3 sessions");
        assert_eq!(machine_line(&m, Some(&up), Some(1), now).text, "Connected \u{b7} macOS 15.1 \u{b7} 1 session");
        assert_eq!(machine_line(&m, Some(&up), None, now).text, "Connected \u{b7} macOS 15.1", "no count until the link sends its sessions");
        let down = machine_line(&m, Some(&Reach::Unreachable("Can't reach 100.64.0.9".into())), Some(3), now);
        assert_eq!((down.dot, down.text.as_str()), (Dot::Off, "Last seen 3h \u{b7} macOS 15.1"));
        assert_eq!(down.advice.as_deref(), Some("Can't reach studio-mac. Install Tailscale on both devices, or join the same network."));
        assert_eq!(machine_line(&m, None, None, now).dot, Dot::Waiting);
        let unrouted = machine_line(&machine("imac", None), Some(&up), Some(2), now);
        assert_eq!(unrouted.text, "Connected \u{b7} 2 sessions", "every machine is dialed on the network, whatever its route");
    }
}
