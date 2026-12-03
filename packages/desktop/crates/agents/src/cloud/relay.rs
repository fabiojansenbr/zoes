//! How each of the account's machines is reached, and the relay's two slots.

use super::{Device, Fleet, Machine, Relay, Route};
use crate::direct::Reach;

/// A `cloud.route` to send.
#[derive(Clone, Debug, PartialEq)]
pub struct RouteAsk {
    pub host: String,
    pub route: Route,
    /// The machine whose relay slot moves to `host`.
    pub from: Option<String>,
}

/// What picking a route for a machine does.
#[derive(Clone, Debug, PartialEq)]
pub enum Choice {
    /// It's reached that way already.
    Same,
    Send(RouteAsk),
    /// Both slots are taken: ask which machine gives up its slot.
    Full(Full),
}

/// The "Both relay slots are in use" dialog, for the machine `name` that wants a slot.
#[derive(Clone, Debug, PartialEq)]
pub struct Full {
    pub host: String,
    pub name: String,
    /// The machines holding a slot, by host id and name.
    pub holders: Vec<(String, String)>,
    /// The machine another device just moved to the relay, when the api refused a slot this list showed free.
    pub raced: Option<String>,
    /// `host` is reached on the network, so the race leaves it there.
    on_network: bool,
    pub picked: Option<String>,
}

impl Full {
    fn new(fleet: &Fleet, machine: &Machine, raced: Option<String>) -> Self {
        let holders = fleet.machines.iter().filter(|m| m.route == Some(Route::Relay)).map(|m| (m.host_id.clone(), m.name.clone())).collect();
        Self { host: machine.host_id.clone(), name: machine.name.clone(), holders, raced, on_network: machine.route == Some(Route::Network), picked: None }
    }

    pub fn title(&self) -> &'static str {
        if self.raced.is_some() { "Both relay slots were just taken" } else { "Both relay slots are in use" }
    }

    fn picked_name(&self) -> Option<&str> {
        let picked = self.picked.as_ref()?;
        self.holders.iter().find(|(id, _)| id == picked).map(|(_, name)| name.as_str())
    }

    pub fn lead(&self) -> String {
        let name = &self.name;
        match (&self.raced, self.picked_name()) {
            (Some(raced), _) if self.on_network => {
                format!("Another device on your account just moved {raced} to the Zoes relay. {name} is still on your network.")
            }
            (Some(raced), _) => format!("Another device on your account just moved {raced} to the Zoes relay."),
            (None, Some(from)) => format!("Move the relay from {from} to {name}, or reach {name} on your network."),
            (None, None) => format!("Move the relay from one machine to {name}, or reach {name} on your network."),
        }
    }

    pub fn note(&self) -> String {
        match self.picked_name() {
            Some(from) => format!("{from} shows Not reached until you choose how to reach it."),
            None => "The machine you move it from shows Not reached until you choose how to reach it.".into(),
        }
    }

    pub fn pick(&mut self, host: &str) {
        if self.holders.iter().any(|(id, _)| id == host) {
            self.picked = Some(host.to_string());
        }
    }

    /// "Move relay here", once a machine is picked.
    pub fn move_here(&self) -> Option<RouteAsk> {
        self.picked.as_ref().map(|from| RouteAsk { host: self.host.clone(), route: Route::Relay, from: Some(from.clone()) })
    }

    /// "Use your network".
    pub fn use_network(&self) -> RouteAsk {
        RouteAsk { host: self.host.clone(), route: Route::Network, from: None }
    }
}

/// Picking `route` for `host`: the relay with no slot free, as this list counts them, asks first.
pub fn choose(fleet: &Fleet, host: &str, route: Route) -> Choice {
    let Some(machine) = fleet.machines.iter().find(|m| m.host_id == host) else { return Choice::Same };
    if machine.route == Some(route) {
        return Choice::Same;
    }
    if route == Route::Relay && fleet.relay.used >= fleet.relay.limit {
        return Choice::Full(Full::new(fleet, machine, None));
    }
    Choice::Send(RouteAsk { host: host.to_string(), route, from: None })
}

/// The dialog for a refused `ask`, from the fresh list the api sent with the refusal. A machine on the relay there that
/// wasn't in `before` is the one another device just moved; with none, a move's `from` had lost its slot and the
/// dialog asks again.
pub fn refused(before: Option<&Fleet>, after: &Fleet, ask: &RouteAsk) -> Option<Full> {
    let machine = after.machines.iter().find(|m| m.host_id == ask.host)?;
    let held = |f: &Fleet, id: &str| f.machines.iter().any(|m| m.host_id == id && m.route == Some(Route::Relay));
    let raced = after
        .machines
        .iter()
        .find(|m| m.route == Some(Route::Relay) && m.host_id != ask.host && before.is_some_and(|b| !held(b, &m.host_id)))
        .map(|m| m.name.clone());
    Some(Full::new(after, machine, raced))
}

/// What a route's button says.
pub fn route_label(route: Option<Route>) -> &'static str {
    match route {
        Some(Route::Network) => "On your network",
        Some(Route::Relay) => "Zoes relay",
        None => "Choose",
    }
}

/// The Machines header: "Zoes relay · 1 of 2 slots used · Phones don't use a slot".
pub fn relay_header(relay: Relay) -> String {
    format!("{} \u{b7} Phones don't use a slot", super::relay_title(relay))
}

/// The relay option's small print: "Works from anywhere, no setup. Uses 1 of 2 slots. End-to-end encrypted."
pub fn relay_option_line(relay: Relay) -> String {
    format!("Works from anywhere, no setup. Uses 1 of {} slots. End-to-end encrypted.", relay.limit)
}

/// "1 of 2 slots used".
pub fn slots_used(relay: Relay) -> String {
    format!("{} of {} slots used", relay.used, relay.limit)
}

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
/// that link. A machine with no route isn't dialled.
pub fn machine_line(m: &Machine, reach: Option<&Reach>, sessions_seen: Option<usize>, now: i64) -> Line {
    let joined = |parts: Vec<String>| parts.into_iter().filter(|p| !p.is_empty()).collect::<Vec<_>>().join(" \u{b7} ");
    let os = m.os.clone().unwrap_or_default();
    if m.route.is_none() {
        return Line { dot: Dot::Waiting, text: "Not reached \u{b7} choose how to reach it".into(), advice: None };
    }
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

/// A relay holder's line in the dialog: "Connected · Zoes relay · 3 sessions".
pub fn holder_line(reach: Option<&Reach>, sessions_seen: Option<usize>) -> (Dot, String) {
    match reach {
        Some(Reach::Connected { .. }) => {
            let count = sessions_seen.map(|n| format!(" \u{b7} {}", sessions(n))).unwrap_or_default();
            (Dot::Live, format!("Connected \u{b7} Zoes relay{count}"))
        }
        Some(Reach::Unreachable(_)) => (Dot::Off, "Not reached \u{b7} Zoes relay".into()),
        Some(Reach::Connecting) | None => (Dot::Waiting, "Zoes relay".into()),
    }
}

/// The device a machine signed in as: the one desktop device of its name, or none when that isn't sure.
pub fn device_of<'a>(machine: &str, devices: &'a [Device]) -> Option<&'a Device> {
    let mut named = devices.iter().filter(|d| !d.is_phone() && d.name == machine);
    let one = named.next()?;
    named.next().is_none().then_some(one)
}

/// `device_of`, unless another of `machines` has the same name: a machine renamed to another's would sign that one out.
pub fn device_of_machine<'a>(machine: &str, machines: &[&str], devices: &'a [Device]) -> Option<&'a Device> {
    (machines.iter().filter(|m| **m == machine).count() == 1).then(|| device_of(machine, devices)).flatten()
}

/// The first machine in `fleet` that isn't one of the `known` host ids: one that joined since they were read.
pub fn joined<'a>(known: &[String], fleet: &'a Fleet) -> Option<&'a Machine> {
    fleet.machines.iter().find(|m| !known.contains(&m.host_id))
}

#[cfg(test)]
mod tests {
    use super::*;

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

    fn fleet(machines: Vec<Machine>) -> Fleet {
        let used = machines.iter().filter(|m| m.route == Some(Route::Relay)).count();
        Fleet { machines, relay: Relay { used, limit: 2 }, refused: None }
    }

    fn ask(host: &str, route: Route, from: Option<&str>) -> RouteAsk {
        RouteAsk { host: host.into(), route, from: from.map(Into::into) }
    }

    #[test]
    fn the_relay_with_a_slot_free_is_sent_and_with_none_free_asks_which_machine_gives_one_up() {
        let one = fleet(vec![machine("studio", Some(Route::Relay)), machine("office", Some(Route::Network))]);
        assert_eq!(choose(&one, "office", Route::Relay), Choice::Send(ask("office", Route::Relay, None)));
        let two = fleet(vec![machine("studio", Some(Route::Relay)), machine("imac", Some(Route::Relay)), machine("office", Some(Route::Network))]);
        let Choice::Full(full) = choose(&two, "office", Route::Relay) else { panic!("no dialog") };
        assert_eq!(full.title(), "Both relay slots are in use");
        assert_eq!(full.holders, [("studio".to_string(), "studio-mac".to_string()), ("imac".to_string(), "imac-mac".to_string())]);
        assert_eq!(choose(&two, "office", Route::Network), Choice::Same, "it's on the network already");
        assert_eq!(choose(&two, "studio", Route::Network), Choice::Send(ask("studio", Route::Network, None)), "leaving the relay never asks");
    }

    #[test]
    fn move_relay_here_waits_for_a_pick_and_names_the_machine_it_leaves() {
        let two = fleet(vec![machine("studio", Some(Route::Relay)), machine("imac", Some(Route::Relay)), machine("office", Some(Route::Network))]);
        let Choice::Full(mut full) = choose(&two, "office", Route::Relay) else { panic!("no dialog") };
        assert_eq!(full.move_here(), None);
        assert_eq!(full.lead(), "Move the relay from one machine to office-mac, or reach office-mac on your network.");
        assert_eq!(full.note(), "The machine you move it from shows Not reached until you choose how to reach it.");
        full.pick("office");
        assert_eq!(full.move_here(), None, "only a holder can be picked");
        full.pick("imac");
        assert_eq!(full.move_here(), Some(ask("office", Route::Relay, Some("imac"))));
        assert_eq!(full.lead(), "Move the relay from imac-mac to office-mac, or reach office-mac on your network.");
        assert_eq!(full.note(), "imac-mac shows Not reached until you choose how to reach it.");
        assert_eq!(full.use_network(), ask("office", Route::Network, None));
    }

    #[test]
    fn a_refusal_names_the_machine_another_device_just_moved_to_the_relay() {
        let before = fleet(vec![machine("imac", Some(Route::Relay)), machine("office", Some(Route::Network)), machine("devbox", None)]);
        let after = fleet(vec![machine("imac", Some(Route::Relay)), machine("office", Some(Route::Network)), machine("devbox", Some(Route::Relay))]);
        let full = refused(Some(&before), &after, &ask("office", Route::Relay, None)).unwrap();
        assert_eq!(full.title(), "Both relay slots were just taken");
        assert_eq!(full.lead(), "Another device on your account just moved devbox-mac to the Zoes relay. office-mac is still on your network.");
        assert_eq!(full.holders.len(), 2, "the fresh list's holders");
    }

    #[test]
    fn a_refused_move_whose_machine_lost_its_slot_asks_again_without_a_race_to_name() {
        let list = fleet(vec![machine("studio", Some(Route::Relay)), machine("imac", Some(Route::Relay)), machine("office", None)]);
        let full = refused(Some(&list), &list, &ask("office", Route::Relay, Some("gone"))).unwrap();
        assert_eq!((full.title(), full.raced.as_deref()), ("Both relay slots are in use", None));
        let raced = refused(None, &list, &ask("office", Route::Relay, None)).unwrap();
        assert_eq!(raced.raced, None, "with no list to compare there's no one to name");
        let not_on_network = fleet(vec![machine("imac", Some(Route::Relay)), machine("devbox", Some(Route::Relay)), machine("office", None)]);
        let full = refused(Some(&list), &not_on_network, &ask("office", Route::Relay, None)).unwrap();
        assert_eq!(full.lead(), "Another device on your account just moved devbox-mac to the Zoes relay.");
        assert_eq!(refused(Some(&list), &fleet(vec![]), &ask("office", Route::Relay, None)), None, "the machine left the account");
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
        assert_eq!((unrouted.dot, unrouted.text.as_str()), (Dot::Waiting, "Not reached \u{b7} choose how to reach it"));
    }

    #[test]
    fn a_relay_holder_says_how_it_is_doing_in_the_dialog() {
        let up = Reach::Connected { address: "a".into() };
        assert_eq!(holder_line(Some(&up), Some(3)), (Dot::Live, "Connected \u{b7} Zoes relay \u{b7} 3 sessions".into()));
        assert_eq!(holder_line(Some(&up), None), (Dot::Live, "Connected \u{b7} Zoes relay".into()));
        assert_eq!(holder_line(None, None), (Dot::Waiting, "Zoes relay".into()));
    }

    #[test]
    fn the_relay_reads_as_the_design_writes_it() {
        let relay = Relay { used: 1, limit: 2 };
        assert_eq!(relay_header(relay), "Zoes relay \u{b7} 1 of 2 slots used \u{b7} Phones don't use a slot");
        assert_eq!(relay_option_line(relay), "Works from anywhere, no setup. Uses 1 of 2 slots. End-to-end encrypted.");
        assert_eq!(slots_used(relay), "1 of 2 slots used");
        assert_eq!([route_label(Some(Route::Network)), route_label(Some(Route::Relay)), route_label(None)], ["On your network", "Zoes relay", "Choose"]);
    }

    #[test]
    fn a_machine_signs_out_through_the_one_desktop_device_of_its_name() {
        let device = |id: &str, kind: &str, name: &str| Device { id: id.into(), kind: kind.into(), name: name.into(), last_seen_at: 0, current: false };
        let devices =
            [device("d1", "desktop", "studio-mini"), device("d2", "phone", "home-imac"), device("d3", "desktop", "twin"), device("d4", "desktop", "twin")];
        assert_eq!(device_of("studio-mini", &devices).map(|d| d.id.as_str()), Some("d1"));
        assert_eq!(device_of("home-imac", &devices), None, "a phone is never a machine");
        assert_eq!(device_of("twin", &devices), None, "two of the name could sign out the wrong one");
        assert_eq!(device_of("nobody", &devices), None);
        assert_eq!(device_of_machine("studio-mini", &["studio-mini", "home-imac"], &devices).map(|d| d.id.as_str()), Some("d1"));
        assert_eq!(
            device_of_machine("studio-mini", &["studio-mini", "studio-mini"], &devices),
            None,
            "a machine renamed to another's name could sign the other out"
        );
    }

    #[test]
    fn a_machine_that_joined_is_the_first_one_not_listed_when_the_sheet_opened() {
        let list = fleet(vec![machine("studio", None), machine("devbox2", None)]);
        assert_eq!(joined(&["studio".into(), "devbox2".into()], &list), None);
        assert_eq!(joined(&["studio".into()], &list).map(|m| m.host_id.as_str()), Some("devbox2"));
    }
}
