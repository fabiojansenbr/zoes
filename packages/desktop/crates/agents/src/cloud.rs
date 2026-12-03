pub mod relay;

use crate::Event;
use chrono::{Datelike, TimeZone, Timelike};
use serde::Deserialize;

#[derive(Deserialize, Clone, Debug, Default, PartialEq)]
#[serde(default, rename_all = "camelCase")]
pub struct Status {
    pub signed_in: bool,
    pub api_url: String,
    pub device_id: String,
    /// What this Mac calls itself to the api.
    pub device_name: String,
    pub pending: Option<Pending>,
    /// Why the last sign-in ended without signing in; an expired code is none.
    pub error: String,
    pub account: Option<Holder>,
    pub signed_out: Option<SignedOut>,
}

/// Who is signed in.
#[derive(Deserialize, Clone, Debug, PartialEq)]
pub struct Holder {
    pub login: String,
    pub provider: String,
    /// Unix ms.
    pub since: i64,
}

/// Another device signed this Mac out: `by` is its name, none when this Mac did it itself.
#[derive(Deserialize, Clone, Debug, PartialEq)]
pub struct SignedOut {
    pub by: Option<String>,
    /// Unix ms.
    pub at: i64,
}

#[derive(Deserialize, Clone, Debug, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Pending {
    pub user_code: String,
    pub verification_uri: String,
    #[serde(default)]
    pub verification_uri_complete: String,
    /// Unix ms.
    pub expires_at: i64,
}

impl Pending {
    pub fn link(&self) -> &str {
        if self.verification_uri_complete.is_empty() { &self.verification_uri } else { &self.verification_uri_complete }
    }

    /// The page the browser opened, as the user reads it: "api.zoes.app/device".
    pub fn page(&self) -> &str {
        let uri = self.verification_uri.split_once("://").map_or(self.verification_uri.as_str(), |(_, rest)| rest);
        uri.trim_end_matches('/')
    }

    /// "9:41" until it expires, then "0:00".
    pub fn left(&self, now_ms: i64) -> String {
        let s = (self.expires_at - now_ms).max(0) / 1000;
        format!("{}:{:02}", s / 60, s % 60)
    }
}

#[derive(Deserialize, Clone, Copy, Debug, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum Route {
    Network,
    Relay,
}

#[derive(Deserialize, Clone, Debug, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Machine {
    pub host_id: String,
    pub name: String,
    /// Its TLS port's key, base64 SPKI DER.
    #[serde(default)]
    pub public_key: String,
    /// `ip:port` of its TLS port.
    #[serde(default)]
    pub addresses: Vec<String>,
    /// Unix ms.
    pub updated_at: i64,
    #[serde(default)]
    pub os: Option<String>,
    /// Unix ms.
    #[serde(default)]
    pub last_seen_at: Option<i64>,
    /// None until one is chosen.
    #[serde(default)]
    pub route: Option<Route>,
}

#[derive(Deserialize, Clone, Copy, Debug, Default, PartialEq)]
pub struct Relay {
    pub used: usize,
    pub limit: usize,
}

/// The account's machines and how many relay slots they take.
#[derive(Deserialize, Clone, Debug, Default, PartialEq)]
#[serde(default)]
pub struct Fleet {
    pub machines: Vec<Machine>,
    pub relay: Relay,
    /// "relay_full" on the answer to a `cloud.route` the api refused.
    pub refused: Option<String>,
}

/// A device signed in to the account.
#[derive(Deserialize, Clone, Debug, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Device {
    pub id: String,
    /// "desktop" or "phone".
    pub kind: String,
    pub name: String,
    /// Unix ms.
    pub last_seen_at: i64,
    #[serde(default)]
    pub current: bool,
}

impl Device {
    pub fn is_phone(&self) -> bool {
        self.kind == "phone"
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Verb {
    Login,
    Cancel,
    Logout,
    Machines,
    DeleteAccount,
    Devices,
    Revoke,
    Route,
}

impl Verb {
    const ALL: [Verb; 8] = [Verb::Login, Verb::Cancel, Verb::Logout, Verb::Machines, Verb::DeleteAccount, Verb::Devices, Verb::Revoke, Verb::Route];

    pub(crate) fn wire(self) -> &'static str {
        match self {
            Verb::Login => "cloud.login",
            Verb::Cancel => "cloud.cancel",
            Verb::Logout => "cloud.logout",
            Verb::Machines => "cloud.machines",
            Verb::DeleteAccount => "cloud.deleteAccount",
            Verb::Devices => "cloud.devices",
            Verb::Revoke => "cloud.revoke",
            Verb::Route => "cloud.route",
        }
    }

    fn of_id(id: &str) -> Option<Verb> {
        let (tag, _) = id.strip_prefix(CLOUD)?.split_once('-')?;
        Verb::ALL.into_iter().find(|v| v.tag() == tag)
    }

    pub(crate) fn tag(self) -> &'static str {
        self.wire().trim_start_matches("cloud.")
    }
}

pub(crate) const CLOUD: &str = "cloud-";

const RELAY_FULL: &str = "relay_full";

#[derive(Clone, Debug, PartialEq)]
pub enum Reply {
    /// `answers` is the verb whose reply it is; none for a push.
    Status {
        status: Status,
        answers: Option<Verb>,
    },
    Code {
        id: String,
        pending: Pending,
    },
    Machines {
        id: String,
        list: Result<Fleet, String>,
    },
    /// Answers cloud.devices and cloud.revoke.
    Devices {
        id: String,
        list: Result<Vec<Device>, String>,
    },
    Refused {
        verb: Verb,
        id: String,
        message: String,
    },
}

#[derive(Deserialize, Default)]
#[serde(default, rename_all = "camelCase")]
struct Frame {
    id: String,
    message: String,
    devices: Vec<Device>,
}

pub(crate) fn decode(kind: &str, raw: &str) -> Option<Event> {
    let reply = match kind {
        "cloud.status" => {
            let id = serde_json::from_str::<Frame>(raw).ok()?.id;
            Reply::Status { status: serde_json::from_str(raw).ok()?, answers: Verb::of_id(&id) }
        }
        "cloud.login" => Reply::Code { id: serde_json::from_str::<Frame>(raw).ok()?.id, pending: serde_json::from_str(raw).ok()? },
        "cloud.machines" => Reply::Machines { id: serde_json::from_str::<Frame>(raw).ok()?.id, list: Ok(serde_json::from_str(raw).ok()?) },
        "cloud.devices" => {
            let f: Frame = serde_json::from_str(raw).ok()?;
            Reply::Devices { id: f.id, list: Ok(f.devices) }
        }
        "error" => {
            let f: Frame = serde_json::from_str(raw).ok()?;
            match Verb::of_id(&f.id)? {
                Verb::Machines | Verb::Route => Reply::Machines { id: f.id, list: Err(f.message) },
                Verb::Devices => Reply::Devices { id: f.id, list: Err(f.message) },
                verb => Reply::Refused { verb, id: f.id, message: f.message },
            }
        }
        _ => return None,
    };
    Some(Event::Cloud(reply))
}

#[derive(Debug, PartialEq)]
pub enum Stage<'a> {
    /// This Mac's pocketd hasn't said, or doesn't speak `cloud.v1`.
    Unknown,
    SignedOut,
    Pending(&'a Pending),
    SignedIn {
        api: &'a str,
        device: &'a str,
    },
}

/// What the desktop does after a reply.
#[derive(Debug, Default, PartialEq)]
pub struct Then {
    /// The account just signed in, or a device was signed out: list its machines and devices.
    pub list: bool,
    /// The sign-in the user asked for got its code: open its page in the browser.
    pub open: Option<String>,
    /// The api refused a relay slot: ask which machine gives one up.
    pub full: Option<relay::Full>,
}

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Account {
    status: Option<Status>,
    fleet: Option<Result<Fleet, String>>,
    /// The machines request sent since the last sign-in; a reply to any other is stale.
    listing: Option<String>,
    devices: Option<Result<Vec<Device>, String>>,
    /// The devices request sent since the last sign-in.
    listing_devices: Option<String>,
    /// The sign-out of a device under way: its request and the device.
    revoking: Option<(String, String)>,
    /// The route change under way: its request and what it asked.
    routing: Option<(String, relay::RouteAsk)>,
    waiting: Option<Verb>,
    /// The sign-in request still running; a code or refusal for any other is stale.
    signing_in: Option<String>,
    /// Why pocketd refused the last request, and which.
    refused: Option<(Verb, String)>,
}

impl Account {
    pub fn stage(&self) -> Stage<'_> {
        match &self.status {
            None => Stage::Unknown,
            Some(s) if s.signed_in => Stage::SignedIn { api: &s.api_url, device: &s.device_id },
            Some(Status { pending: Some(p), .. }) => Stage::Pending(p),
            Some(_) => Stage::SignedOut,
        }
    }

    pub fn status(&self) -> Option<&Status> {
        self.status.as_ref()
    }

    pub fn holder(&self) -> Option<&Holder> {
        self.status.as_ref().filter(|s| s.signed_in).and_then(|s| s.account.as_ref())
    }

    pub fn device_name(&self) -> &str {
        self.status.as_ref().map_or("", |s| s.device_name.as_str())
    }

    /// Why the last sign-in, cancel, sign-out or delete failed.
    pub fn error(&self) -> Option<&str> {
        match &self.refused {
            Some((Verb::Revoke | Verb::Route, _)) | None => self.status.as_ref().map(|s| s.error.as_str()).filter(|e| !e.is_empty()),
            Some((_, message)) => Some(message),
        }
    }

    /// Why the account's phones can't be shown or the last one couldn't be signed out.
    pub fn phones_error(&self) -> Option<&str> {
        let revoke = self.refused.as_ref().filter(|(v, _)| *v == Verb::Revoke).map(|(_, m)| m.as_str());
        revoke.or_else(|| self.devices().and_then(Result::err))
    }

    /// Why the last route change or sign-out of a device failed.
    pub fn machines_error(&self) -> Option<&str> {
        self.refused.as_ref().filter(|(v, _)| matches!(v, Verb::Route | Verb::Revoke)).map(|(_, m)| m.as_str())
    }

    /// One route change at a time: a second would drop the first one's answer.
    pub fn can_route(&self) -> bool {
        self.routing.is_none()
    }

    /// A machines list was asked for and hasn't come back.
    pub fn awaiting_list(&self) -> bool {
        self.listing.is_some()
    }

    /// The route change under way.
    pub fn routing(&self) -> Option<&relay::RouteAsk> {
        self.routing.as_ref().map(|(_, ask)| ask)
    }

    pub fn waiting(&self) -> Option<Verb> {
        self.waiting
    }

    pub fn fleet(&self) -> Option<Result<&Fleet, &str>> {
        self.fleet.as_ref().map(|m| m.as_ref().map_err(String::as_str))
    }

    pub fn devices(&self) -> Option<Result<&[Device], &str>> {
        self.devices.as_ref().map(|d| d.as_deref().map_err(String::as_str))
    }

    /// The device being signed out.
    pub fn revoking(&self) -> Option<&str> {
        self.revoking.as_ref().map(|(_, device)| device.as_str())
    }

    /// One phone signs out at a time: the account tracks a single sign-out.
    pub fn can_revoke(&self) -> bool {
        self.revoking.is_none()
    }

    pub fn signed_in(&self) -> bool {
        matches!(self.stage(), Stage::SignedIn { .. })
    }

    /// The notice that another device signed this Mac out, unless `seen` is its time, which was shown already.
    pub fn notice(&self, seen: Option<i64>) -> Option<&SignedOut> {
        let s = self.status.as_ref().filter(|s| !s.signed_in)?;
        s.signed_out.as_ref().filter(|n| n.by.is_some() && Some(n.at) != seen)
    }

    /// The link to this Mac's pocketd came up again: what it says next is all that holds.
    pub fn reset(&mut self) {
        *self = Self::default();
    }

    pub fn listing(&mut self, id: String) {
        self.listing = Some(id);
    }

    pub fn listing_devices(&mut self, id: String) {
        self.listing_devices = Some(id);
    }

    pub fn asked(&mut self, verb: Verb, id: String) {
        self.waiting = Some(verb);
        self.signing_in = (verb == Verb::Login).then_some(id);
        self.refused = None;
        if let Some(s) = &mut self.status {
            s.error.clear();
        }
    }

    pub fn route(&mut self, id: String, ask: relay::RouteAsk) {
        self.routing = Some((id, ask));
        self.refused = None;
    }

    pub fn revoke(&mut self, id: String, device: String) {
        self.revoking = Some((id, device));
        self.refused = None;
    }

    fn signed_in_as(&self) -> Option<(String, String)> {
        match self.stage() {
            Stage::SignedIn { api, device } => Some((api.to_owned(), device.to_owned())),
            _ => None,
        }
    }

    /// Takes in a reply. The account signs in, as `pocketd login --force` can as another device, so its machines and
    /// devices are listed again.
    pub fn apply(&mut self, reply: Reply) -> Then {
        let was = self.signed_in_as();
        let (mut open, mut full, mut relist) = (None, None, false);
        match reply {
            Reply::Status { status, answers } => {
                if answers.is_some() && answers == self.waiting {
                    self.waiting = None;
                }
                if self.status.as_ref() != Some(&status) {
                    self.refused = None;
                }
                if status.signed_in || status.pending.is_none() {
                    self.signing_in = None;
                }
                self.status = Some(status);
            }
            Reply::Code { id, pending } => {
                if self.signing_in.as_ref() != Some(&id) {
                    return Then::default();
                }
                if self.waiting == Some(Verb::Login) {
                    self.waiting = None;
                    open = Some(pending.link().to_string());
                }
                let status = self.status.get_or_insert_default();
                if !status.signed_in {
                    (status.pending, status.error) = (Some(pending), String::new());
                }
            }
            Reply::Machines { id, list } if self.routing.as_ref().is_some_and(|(r, _)| *r == id) => {
                let (_, ask) = self.routing.take().expect("a route under way");
                match list {
                    Ok(fresh) => {
                        if fresh.refused.as_deref() == Some(RELAY_FULL) {
                            full = relay::refused(self.fleet.as_ref().and_then(|f| f.as_ref().ok()), &fresh, &ask);
                        }
                        // Newer than any list asked for before it.
                        self.listing = None;
                        self.fleet = Some(Ok(fresh));
                    }
                    Err(message) => self.refused = Some((Verb::Route, message)),
                }
            }
            Reply::Machines { id, list } => {
                if self.listing.as_ref() == Some(&id) {
                    self.listing = None;
                    self.fleet = Some(list);
                }
            }
            Reply::Devices { id, list } => {
                if self.revoking.as_ref().is_some_and(|(r, _)| *r == id) {
                    self.revoking = None;
                    self.listing_devices = None;
                    relist = list.is_ok();
                    self.devices = Some(list);
                } else if self.listing_devices.as_ref() == Some(&id) {
                    self.devices = Some(list);
                }
            }
            Reply::Refused { verb, id, message } => {
                if verb == Verb::Login {
                    if self.signing_in.as_ref() != Some(&id) {
                        return Then::default();
                    }
                    self.signing_in = None;
                }
                if verb == Verb::Revoke {
                    if self.revoking.as_ref().is_none_or(|(r, _)| *r != id) {
                        return Then::default();
                    }
                    self.revoking = None;
                }
                if self.waiting == Some(verb) {
                    self.waiting = None;
                }
                self.refused = Some((verb, message));
            }
        }
        let now = self.signed_in_as();
        if now != was {
            (self.fleet, self.listing, self.devices, self.listing_devices, self.revoking, self.routing) = (None, None, None, None, None, None);
        }
        Then { list: now.is_some() && (now != was || relist), open, full }
    }
}

/// "Zoes relay · 1 of 2 slots used".
pub fn relay_title(relay: Relay) -> String {
    format!("Zoes relay \u{b7} {} of {} slots used", relay.used, relay.limit)
}

/// Who takes the relay's slots: "home-imac uses the relay. Phones don't use a slot."
pub fn relay_line(machines: &[Machine]) -> String {
    let names: Vec<&str> = machines.iter().filter(|m| m.route == Some(Route::Relay)).map(|m| m.name.as_str()).collect();
    let who = match names.as_slice() {
        [] => "No machine uses".to_string(),
        [one] => format!("{one} uses"),
        [rest @ .., last] => format!("{} and {last} use", rest.join(", ")),
    };
    format!("{who} the relay. Phones don't use a slot.")
}

fn plural(n: usize, one: &str, many: &str) -> String {
    format!("{n} {}", if n == 1 { one } else { many })
}

/// "4 machines · 1 phone on this account".
pub fn counts(machines: usize, phones: usize) -> String {
    format!("{} \u{b7} {} on this account", plural(machines, "machine", "machines"), plural(phones, "phone", "phones"))
}

/// Two letters for the account's avatar: "lena-okafor" is LO.
pub fn initials(login: &str) -> String {
    let words: Vec<&str> = login.split(['-', '_', '.']).filter(|w| !w.is_empty()).collect();
    let letters: String = match words.as_slice() {
        [first, second, ..] => first.chars().take(1).chain(second.chars().take(1)).collect(),
        _ => login.chars().filter(|c| c.is_alphanumeric()).take(2).collect(),
    };
    letters.to_uppercase()
}

/// "GitHub", "Google", "Apple".
pub fn provider_name(provider: &str) -> String {
    match provider {
        "github" => "GitHub".into(),
        "google" => "Google".into(),
        "apple" => "Apple".into(),
        other => other.into(),
    }
}

/// "since Nov 18", with the year when it isn't this one.
pub fn since<Tz: TimeZone>(ms: i64, now: i64, tz: &Tz) -> String {
    let (Some(at), Some(now)) = (tz.timestamp_millis_opt(ms).single(), tz.timestamp_millis_opt(now).single()) else { return String::new() };
    const MONTHS: [&str; 12] = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    let day = format!("{} {}", MONTHS[at.month0() as usize], at.day());
    if at.year() == now.year() { format!("since {day}") } else { format!("since {day}, {}", at.year()) }
}

/// "Lena's iPhone signed out Lena's MacBook Pro at 09:12."
pub fn signed_out_line<Tz: TimeZone>(by: &str, device: &str, at: i64, tz: &Tz) -> String {
    let clock = tz.timestamp_millis_opt(at).single().map_or_else(String::new, |t| format!("{:02}:{:02}", t.hour(), t.minute()));
    format!("{by} signed out {device} at {clock}.")
}

/// A phone refreshes its 15-minute token while it's in use, so one seen within this counts as connected.
const CONNECTED_WITHIN: i64 = 20 * 60_000;

/// Whether a phone counts as connected, and its line: "Connected · 14m", "Last seen 2d".
pub fn phone_line(last_seen_at: i64, now: i64) -> (bool, String) {
    if last_seen_at <= 0 {
        return (false, "Not seen yet".into());
    }
    let ago = |m: i64| match m {
        0 => "now".to_string(),
        m if m < 60 => format!("{m}m"),
        m if m < 24 * 60 => format!("{}h", m / 60),
        m => format!("{}d", m / (24 * 60)),
    };
    let since = (now - last_seen_at).max(0);
    if since < CONNECTED_WITHIN { (true, format!("Connected \u{b7} {}", ago(since / 60_000))) } else { (false, format!("Last seen {}", ago(since / 60_000))) }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::Outbox;
    use chrono::{FixedOffset, Utc};
    use serde_json::Value;

    fn reply(raw: &str) -> Reply {
        let kind = serde_json::from_str::<Value>(raw).unwrap()["type"].as_str().unwrap().to_string();
        match decode(&kind, raw) {
            Some(Event::Cloud(r)) => r,
            _ => panic!("not a cloud frame: {raw}"),
        }
    }

    fn status(raw: &str, answers: Option<Verb>) -> Reply {
        let Reply::Status { status, .. } = reply(raw) else { panic!("not a status") };
        Reply::Status { status, answers }
    }

    fn signed_out() -> Account {
        let mut a = Account::default();
        a.apply(reply(golden_text!("server/cloud_status_signed_out.json")));
        a
    }

    fn signed_in() -> Account {
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_status_signed_in.json")));
        a
    }

    fn machine(name: &str, route: Option<Route>) -> Machine {
        Machine {
            host_id: name.into(),
            name: name.into(),
            public_key: String::new(),
            addresses: Vec::new(),
            updated_at: 0,
            os: None,
            last_seen_at: None,
            route,
        }
    }

    const MINUTE: i64 = 60_000;

    #[test]
    fn cloud_frames_decode_from_pocketds_goldens() {
        let Reply::Status { status, answers } = reply(golden_text!("server/cloud_status_signed_in.json")) else { panic!("no status") };
        assert_eq!((status.signed_in, status.api_url.as_str(), status.device_id.as_str(), answers), (true, "https://api.zoes.app", "dev-1", None));
        assert_eq!(status.device_name, "Lena's MacBook Pro");
        assert_eq!(status.account, Some(Holder { login: "lena-okafor".into(), provider: "github".into(), since: 1_795_478_400_000 }));
        let Reply::Status { status, .. } = reply(golden_text!("server/cloud_status_pending.json")) else { panic!("no status") };
        assert_eq!(status.pending.unwrap().link(), "https://api.zoes.app/device?code=WDJ-MJH");
        let Reply::Status { status, .. } = reply(golden_text!("server/cloud_status_failed.json")) else { panic!("no status") };
        assert_eq!(status.error, "the api answered 500");
        let Reply::Status { status, .. } = reply(golden_text!("server/cloud_status_signed_out_by.json")) else { panic!("no status") };
        assert_eq!(status.signed_out, Some(SignedOut { by: Some("Lena's iPhone".into()), at: 1_796_288_400_000 }));
        let Reply::Status { status, .. } = reply(golden_text!("server/cloud_status_signed_out_by_itself.json")) else { panic!("no status") };
        assert_eq!(status.signed_out, Some(SignedOut { by: None, at: 1_796_288_400_000 }));
        let Reply::Code { id, pending: p } = reply(golden_text!("server/cloud_login.json")) else { panic!("no code") };
        assert_eq!(id, "c2");
        assert_eq!((p.user_code.as_str(), p.expires_at), ("WDJ-MJH", 1_800_000_600_000));
        let Reply::Machines { id, list: Ok(fleet) } = reply(golden_text!("server/cloud_machines.json")) else { panic!("no machines") };
        assert_eq!((id.as_str(), fleet.relay), ("c3", Relay { used: 1, limit: 2 }));
        let m = &fleet.machines;
        assert_eq!((m[0].public_key.as_str(), m[1].public_key.as_str()), ("MFkw", "MFkx"));
        assert_eq!(
            (m[0].name.as_str(), m[0].os.as_deref(), m[0].last_seen_at, m[0].route),
            ("home-imac", Some("macOS 14.7"), Some(1_800_000_100_000), Some(Route::Relay))
        );
        assert_eq!((m[1].addresses.len(), m[1].os.as_deref(), m[1].route), (0, None, None));
        let Reply::Devices { id, list: Ok(devices) } = reply(golden_text!("server/cloud_devices.json")) else { panic!("no devices") };
        assert_eq!(id, "c5");
        assert_eq!(
            devices.iter().map(|d| (d.name.as_str(), d.is_phone(), d.current)).collect::<Vec<_>>(),
            [("Lena's MacBook Pro", false, true), ("Lena's iPhone", true, false)]
        );
    }

    #[test]
    fn every_cloud_frame_gets_past_the_links_own_read() {
        for raw in [
            golden_text!("server/cloud_status_signed_in.json"),
            golden_text!("server/cloud_status_signed_out_by.json"),
            golden_text!("server/cloud_machines.json"),
            golden_text!("server/cloud_devices.json"),
            golden_text!("server/cloud_login.json"),
        ] {
            assert!(serde_json::from_str::<crate::event::Frame>(raw).is_ok(), "{raw}");
        }
    }

    #[test]
    fn a_status_or_refusal_names_the_verb_it_answers_and_other_errors_are_not_ours() {
        let answered = r#"{"type":"cloud.status","id":"cloud-logout-4","signedIn":false,"apiUrl":"","deviceId":""}"#;
        assert!(matches!(reply(answered), Reply::Status { answers: Some(Verb::Logout), .. }));
        let deleted = r#"{"type":"cloud.status","id":"cloud-deleteAccount-9","signedIn":false,"apiUrl":"","deviceId":""}"#;
        assert!(matches!(reply(deleted), Reply::Status { answers: Some(Verb::DeleteAccount), .. }));
        let refused = r#"{"type":"error","id":"cloud-login-2","message":"can't reach https://api.zoes.app"}"#;
        assert_eq!(reply(refused), Reply::Refused { verb: Verb::Login, id: "cloud-login-2".into(), message: "can't reach https://api.zoes.app".into() });
        let failed = r#"{"type":"error","id":"cloud-machines-3","message":"api said 503"}"#;
        assert_eq!(reply(failed), Reply::Machines { id: "cloud-machines-3".into(), list: Err("api said 503".into()) });
        let failed = r#"{"type":"error","id":"cloud-devices-3","message":"api said 503"}"#;
        assert_eq!(reply(failed), Reply::Devices { id: "cloud-devices-3".into(), list: Err("api said 503".into()) });
        assert!(decode("error", r#"{"type":"error","id":"host-2","message":"x"}"#).is_none());
        assert!(decode("error", r#"{"type":"error","id":"cloud-nope-2","message":"x"}"#).is_none());
    }

    #[test]
    fn a_link_without_the_code_filled_in_falls_back_to_the_plain_page() {
        let p =
            Pending { user_code: "A".into(), verification_uri: "https://api.zoes.app/device".into(), verification_uri_complete: String::new(), expires_at: 0 };
        assert_eq!(p.link(), "https://api.zoes.app/device");
        assert_eq!(p.page(), "api.zoes.app/device");
    }

    #[test]
    fn the_code_counts_down_in_minutes_and_seconds_and_stops_at_zero() {
        let p = Pending { user_code: "WDJ-MJH".into(), verification_uri: String::new(), verification_uri_complete: String::new(), expires_at: 600_000 };
        assert_eq!(p.left(19_000), "9:41");
        assert_eq!(p.left(591_000), "0:09");
        assert_eq!(p.left(700_000), "0:00");
    }

    #[test]
    fn nothing_shows_until_pocketd_says() {
        assert_eq!(Account::default().stage(), Stage::Unknown);
        assert_eq!(signed_out().stage(), Stage::SignedOut);
    }

    #[test]
    fn signing_in_waits_then_shows_the_code_whether_the_reply_or_the_push_comes_first() {
        let pending = || status(golden_text!("server/cloud_status_pending.json"), None);
        let code = || reply(golden_text!("server/cloud_login.json"));
        for order in [[code(), pending()], [pending(), code()]] {
            let mut a = signed_out();
            a.asked(Verb::Login, "c2".into());
            assert_eq!(a.waiting(), Some(Verb::Login));
            for r in order {
                assert!(!a.apply(r).list);
                let Stage::Pending(p) = a.stage() else { panic!("not pending: {:?}", a.stage()) };
                assert_eq!(p.user_code, "WDJ-MJH", "either one alone shows the code");
            }
            assert_eq!(a.waiting(), None, "the code ends the wait");
        }
    }

    #[test]
    fn only_the_code_of_the_sign_in_the_user_asked_for_opens_the_browser() {
        let mut a = signed_out();
        a.asked(Verb::Login, "c2".into());
        assert_eq!(a.apply(status(golden_text!("server/cloud_status_pending.json"), None)).open, None, "a push opens nothing");
        assert_eq!(a.apply(reply(golden_text!("server/cloud_login.json"))).open.as_deref(), Some("https://api.zoes.app/device?code=WDJ-MJH"));
        assert_eq!(a.apply(reply(golden_text!("server/cloud_login.json"))).open, None, "once");
        let mut other = signed_out();
        assert_eq!(other.apply(reply(golden_text!("server/cloud_login.json"))).open, None, "`pocketd login`'s code isn't ours");
    }

    #[test]
    fn a_login_reply_that_lands_after_its_cancel_brings_no_code_back() {
        let mut a = signed_out();
        a.asked(Verb::Login, "c2".into());
        a.apply(status(golden_text!("server/cloud_status_pending.json"), None));
        a.asked(Verb::Cancel, "cloud-cancel-3".into());
        a.apply(status(golden_text!("server/cloud_status_signed_out.json"), Some(Verb::Cancel)));
        a.apply(reply(golden_text!("server/cloud_login.json")));
        assert_eq!((a.stage(), a.waiting()), (Stage::SignedOut, None));
    }

    #[test]
    fn an_approved_code_signs_in_and_lists_the_machines_and_devices_once() {
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_login.json")));
        assert!(a.apply(reply(golden_text!("server/cloud_status_signed_in.json"))).list, "signing in lists them");
        assert_eq!(a.stage(), Stage::SignedIn { api: "https://api.zoes.app", device: "dev-1" });
        assert_eq!(a.holder().map(|h| h.login.as_str()), Some("lena-okafor"));
        assert!(!a.apply(reply(golden_text!("server/cloud_status_signed_in.json"))).list, "a repeated push asks no more");
        assert_eq!((a.fleet(), a.devices()), (None, None));
        a.listing("c3".into());
        a.listing_devices("c5".into());
        a.apply(reply(golden_text!("server/cloud_machines.json")));
        a.apply(reply(golden_text!("server/cloud_devices.json")));
        assert_eq!(a.fleet().unwrap().unwrap().machines.len(), 2);
        assert_eq!(a.devices().unwrap().unwrap().len(), 2);
    }

    #[test]
    fn an_expired_code_goes_back_to_signed_out_with_no_error() {
        let mut a = signed_out();
        a.asked(Verb::Login, "c2".into());
        a.apply(reply(golden_text!("server/cloud_login.json")));
        a.apply(reply(golden_text!("server/cloud_status_signed_out.json")));
        assert_eq!((a.stage(), a.error(), a.waiting()), (Stage::SignedOut, None, None));
    }

    #[test]
    fn a_failed_sign_in_shows_why_until_the_next_try() {
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_login.json")));
        a.apply(reply(golden_text!("server/cloud_status_failed.json")));
        assert_eq!((a.stage(), a.error()), (Stage::SignedOut, Some("the api answered 500")));
        a.asked(Verb::Login, "cloud-login-4".into());
        assert_eq!(a.error(), None, "trying again clears it");
    }

    #[test]
    fn a_refused_sign_in_ends_the_wait_and_shows_why() {
        let mut a = signed_out();
        a.asked(Verb::Login, "cloud-login-1".into());
        a.apply(Reply::Refused { verb: Verb::Login, id: "cloud-login-0".into(), message: "an earlier sign-in's".into() });
        assert_eq!((a.waiting(), a.error()), (Some(Verb::Login), None), "a refusal of an earlier sign-in is stale");
        a.apply(Reply::Refused { verb: Verb::Login, id: "cloud-login-1".into(), message: "can't reach the api".into() });
        assert_eq!((a.waiting(), a.error(), a.stage()), (None, Some("can't reach the api"), Stage::SignedOut));
        a.apply(reply(golden_text!("server/cloud_status_signed_out.json")));
        assert_eq!(a.error(), Some("can't reach the api"), "a push that changes nothing keeps it");
        a.apply(reply(golden_text!("server/cloud_status_signed_in.json")));
        assert_eq!(a.error(), None, "signing in some other way, as `pocketd login`, ends it");
    }

    #[test]
    fn cancel_and_sign_out_wait_for_their_own_reply_not_a_push() {
        let mut a = signed_in();
        a.listing("c3".into());
        a.apply(reply(golden_text!("server/cloud_machines.json")));
        a.asked(Verb::Logout, "cloud-logout-5".into());
        a.apply(status(golden_text!("server/cloud_status_signed_in.json"), None));
        assert_eq!(a.waiting(), Some(Verb::Logout));
        a.apply(status(golden_text!("server/cloud_status_signed_out.json"), Some(Verb::Logout)));
        assert_eq!((a.waiting(), a.stage(), a.fleet()), (None, Stage::SignedOut, None));
    }

    #[test]
    fn deleting_the_account_waits_for_its_reply_and_drops_the_machines_and_devices() {
        let mut a = signed_in();
        a.listing("c3".into());
        a.listing_devices("c5".into());
        a.apply(reply(golden_text!("server/cloud_machines.json")));
        a.apply(reply(golden_text!("server/cloud_devices.json")));
        a.asked(Verb::DeleteAccount, "cloud-deleteAccount-7".into());
        assert_eq!(a.waiting(), Some(Verb::DeleteAccount));
        a.apply(status(golden_text!("server/cloud_status_signed_out.json"), Some(Verb::DeleteAccount)));
        assert_eq!((a.waiting(), a.stage(), a.fleet(), a.devices(), a.holder()), (None, Stage::SignedOut, None, None, None));
    }

    #[test]
    fn a_refused_delete_keeps_the_account_and_says_why() {
        let mut a = signed_in();
        a.asked(Verb::DeleteAccount, "cloud-deleteAccount-7".into());
        a.apply(Reply::Refused { verb: Verb::DeleteAccount, id: "cloud-deleteAccount-7".into(), message: "api said 503".into() });
        assert_eq!((a.waiting(), a.signed_in(), a.error()), (None, true, Some("api said 503")));
    }

    #[test]
    fn a_listing_sent_before_a_sign_out_cannot_bring_the_phone_back() {
        let mut a = signed_in();
        a.listing_devices("c5".into());
        a.apply(reply(golden_text!("server/cloud_devices.json")));
        a.listing_devices("c6".into());
        a.revoke("cloud-revoke-8".into(), "d2".into());
        a.apply(Reply::Devices { id: "cloud-revoke-8".into(), list: Ok(Vec::new()) });
        a.apply(Reply::Devices { id: "c6".into(), list: reply_devices() });
        assert_eq!(a.devices(), Some(Ok(&[][..])));
    }

    #[test]
    fn a_listing_sent_while_a_phone_signs_out_cannot_bring_it_back() {
        let mut a = signed_in();
        a.revoke("cloud-revoke-8".into(), "d2".into());
        a.listing_devices("c6".into());
        a.apply(Reply::Devices { id: "cloud-revoke-8".into(), list: Ok(Vec::new()) });
        a.apply(Reply::Devices { id: "c6".into(), list: reply_devices() });
        assert_eq!(a.devices(), Some(Ok(&[][..])));
    }

    #[test]
    fn a_second_phone_waits_for_the_first_to_sign_out() {
        let mut a = signed_in();
        assert!(a.can_revoke());
        a.revoke("cloud-revoke-8".into(), "d2".into());
        assert!(!a.can_revoke());
        a.apply(Reply::Refused { verb: Verb::Revoke, id: "cloud-revoke-8".into(), message: "api said 503".into() });
        assert!(a.can_revoke());
    }

    #[test]
    fn a_failed_device_list_is_said_beside_the_phones() {
        let mut a = signed_in();
        a.listing_devices("c5".into());
        a.apply(Reply::Devices { id: "c5".into(), list: Err("api said 503".into()) });
        assert_eq!(a.phones_error(), Some("api said 503"));
    }

    fn reply_devices() -> Result<Vec<Device>, String> {
        let Reply::Devices { list, .. } = reply(golden_text!("server/cloud_devices.json")) else { panic!("no devices") };
        list
    }

    #[test]
    fn signing_out_a_phone_waits_for_the_new_list_and_a_failure_shows_on_its_own() {
        let mut a = signed_in();
        a.listing_devices("c5".into());
        a.apply(reply(golden_text!("server/cloud_devices.json")));
        a.revoke("cloud-revoke-8".into(), "d2".into());
        assert_eq!(a.revoking(), Some("d2"));
        a.apply(Reply::Devices { id: "cloud-revoke-8".into(), list: Ok(Vec::new()) });
        assert_eq!((a.revoking(), a.devices()), (None, Some(Ok(&[][..]))));
        a.revoke("cloud-revoke-9".into(), "d3".into());
        a.apply(Reply::Refused { verb: Verb::Revoke, id: "cloud-revoke-9".into(), message: "api said 503".into() });
        assert_eq!((a.revoking(), a.phones_error(), a.error()), (None, Some("api said 503"), None));
    }

    #[test]
    fn signing_in_again_as_another_device_or_api_drops_the_old_lists_and_lists_again() {
        let mut a = signed_in();
        a.listing("c3".into());
        a.apply(reply(golden_text!("server/cloud_machines.json")));
        assert!(a.fleet().is_some());
        let device = r#"{"type":"cloud.status","signedIn":true,"apiUrl":"https://api.zoes.app","deviceId":"dev-2"}"#;
        assert!(a.apply(reply(device)).list, "`pocketd login --force` signed in afresh");
        assert_eq!(a.fleet(), None);
        a.listing("c3".into());
        a.apply(reply(golden_text!("server/cloud_machines.json")));
        assert!(a.fleet().is_some());
        let api = r#"{"type":"cloud.status","signedIn":true,"apiUrl":"https://staging.zoes.app","deviceId":"dev-2"}"#;
        assert!(a.apply(reply(api)).list);
        assert_eq!(a.fleet(), None);
    }

    #[test]
    fn a_machines_reply_to_an_earlier_request_is_dropped() {
        let fleet = |name: &str| Fleet { machines: vec![machine(name, None)], ..Fleet::default() };
        let mut a = signed_in();
        a.listing("cloud-machines-1".into());
        a.apply(reply(r#"{"type":"cloud.status","signedIn":true,"apiUrl":"https://api.zoes.app","deviceId":"dev-2"}"#));
        a.listing("cloud-machines-2".into());
        a.apply(Reply::Machines { id: "cloud-machines-1".into(), list: Ok(fleet("old")) });
        assert_eq!(a.fleet(), None, "the list of the sign-in before");
        a.apply(Reply::Machines { id: "cloud-machines-1".into(), list: Err("api said 503".into()) });
        assert_eq!(a.fleet(), None, "nor its failure");
        a.apply(Reply::Machines { id: "cloud-machines-2".into(), list: Ok(fleet("new")) });
        assert_eq!(a.fleet(), Some(Ok(&fleet("new"))));
    }

    #[test]
    fn a_failed_machines_list_shows_in_place_and_keeps_the_account_signed_in() {
        let mut a = signed_in();
        a.listing("cloud-machines-3".into());
        a.apply(Reply::Machines { id: "cloud-machines-3".into(), list: Err("api said 503".into()) });
        assert_eq!((a.fleet(), a.error(), a.signed_in()), (Some(Err("api said 503")), None, true));
    }

    #[test]
    fn a_new_link_forgets_the_account_and_the_wait() {
        let mut a = signed_out();
        a.asked(Verb::Login, "cloud-login-6".into());
        a.reset();
        assert_eq!((a.stage(), a.waiting()), (Stage::Unknown, None));
    }

    #[test]
    fn being_signed_out_by_another_device_is_told_once_per_time() {
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_status_signed_out_by.json")));
        let at = 1_796_288_400_000;
        assert_eq!(a.notice(None), Some(&SignedOut { by: Some("Lena's iPhone".into()), at }));
        assert_eq!(a.notice(Some(at)), None, "already shown");
        assert!(a.notice(Some(at - 1)).is_some(), "a later sign-out is told again");
        let mut itself = signed_out();
        itself.apply(reply(golden_text!("server/cloud_status_signed_out_by_itself.json")));
        assert_eq!(itself.notice(None), None, "the user did it");
        assert_eq!(signed_in().notice(None), None);
    }

    #[test]
    fn the_relay_row_names_the_machines_on_it() {
        assert_eq!(relay_title(Relay { used: 1, limit: 2 }), "Zoes relay \u{b7} 1 of 2 slots used");
        assert_eq!(relay_title(Relay { used: 0, limit: 2 }), "Zoes relay \u{b7} 0 of 2 slots used");
        let on = |names: &[(&str, Option<Route>)]| relay_line(&names.iter().map(|(n, r)| machine(n, *r)).collect::<Vec<_>>());
        assert_eq!(on(&[("studio-mini", Some(Route::Network)), ("home-imac", Some(Route::Relay))]), "home-imac uses the relay. Phones don't use a slot.");
        assert_eq!(
            on(&[("home-imac", Some(Route::Relay)), ("build-box", Some(Route::Relay))]),
            "home-imac and build-box use the relay. Phones don't use a slot."
        );
        assert_eq!(on(&[("studio-mini", None)]), "No machine uses the relay. Phones don't use a slot.");
    }

    #[test]
    fn the_account_counts_its_machines_and_phones() {
        assert_eq!(counts(4, 1), "4 machines \u{b7} 1 phone on this account");
        assert_eq!(counts(1, 0), "1 machine \u{b7} 0 phones on this account");
        assert_eq!(counts(0, 2), "0 machines \u{b7} 2 phones on this account");
    }

    #[test]
    fn the_account_shows_as_initials_its_provider_and_since_when() {
        assert_eq!(initials("lena-okafor"), "LO");
        assert_eq!(initials("mingo023"), "MI");
        assert_eq!(initials("j"), "J");
        assert_eq!(provider_name("github"), "GitHub");
        assert_eq!(provider_name("google"), "Google");
        assert_eq!(provider_name("apple"), "Apple");
        assert_eq!(provider_name("gitlab"), "gitlab");
        let nov_18 = Utc.with_ymd_and_hms(2026, 11, 18, 12, 0, 0).unwrap().timestamp_millis();
        let dec_3 = Utc.with_ymd_and_hms(2026, 12, 3, 12, 0, 0).unwrap().timestamp_millis();
        let next_year = Utc.with_ymd_and_hms(2027, 2, 1, 12, 0, 0).unwrap().timestamp_millis();
        assert_eq!(since(nov_18, dec_3, &Utc), "since Nov 18");
        assert_eq!(since(nov_18, next_year, &Utc), "since Nov 18, 2026");
    }

    #[test]
    fn the_sign_out_notice_says_who_and_when_in_local_time() {
        let at = Utc.with_ymd_and_hms(2026, 12, 3, 7, 12, 0).unwrap().timestamp_millis();
        let east = FixedOffset::east_opt(2 * 3600).unwrap();
        assert_eq!(signed_out_line("Lena's iPhone", "Lena's MacBook Pro", at, &east), "Lena's iPhone signed out Lena's MacBook Pro at 09:12.");
    }

    #[test]
    fn a_phone_seen_since_its_last_token_counts_as_connected() {
        let now = 10_000 * MINUTE;
        assert_eq!(phone_line(now - 14 * MINUTE, now), (true, "Connected \u{b7} 14m".into()));
        assert_eq!(phone_line(now, now), (true, "Connected \u{b7} now".into()));
        assert_eq!(phone_line(now - 2 * 24 * 60 * MINUTE, now), (false, "Last seen 2d".into()));
        assert_eq!(phone_line(0, now), (false, "Not seen yet".into()));
    }

    #[test]
    fn cloud_verbs_send_pocketds_goldens_but_their_ids() {
        let (tx, rx) = std::sync::mpsc::channel();
        let out = Outbox::from(tx);
        let sent = |verb: Verb| {
            out.cloud(verb);
            let mut m: Value = rx.try_recv().unwrap();
            assert_eq!(Verb::of_id(m["id"].as_str().unwrap()), Some(verb));
            m["id"] = "c1".into();
            m
        };
        let golden = |raw: &str| serde_json::from_str::<Value>(raw).unwrap();
        assert_eq!(sent(Verb::Login), golden(golden_text!("client/cloud_login.json")));
        assert_eq!(sent(Verb::Cancel), golden(golden_text!("client/cloud_cancel.json")));
        assert_eq!(sent(Verb::Logout), golden(golden_text!("client/cloud_logout.json")));
        assert_eq!(sent(Verb::Machines), golden(golden_text!("client/cloud_machines.json")));
        assert_eq!(sent(Verb::DeleteAccount), golden(golden_text!("client/cloud_delete_account.json")));
        assert_eq!(sent(Verb::Devices), golden(golden_text!("client/cloud_devices.json")));
        out.cloud_revoke("d2");
        let mut m: Value = rx.try_recv().unwrap();
        assert_eq!(Verb::of_id(m["id"].as_str().unwrap()), Some(Verb::Revoke));
        m["id"] = "c1".into();
        assert_eq!(m, golden(golden_text!("client/cloud_revoke.json")));
    }

    #[test]
    fn a_route_sends_pocketds_goldens_but_their_ids() {
        let (tx, rx) = std::sync::mpsc::channel();
        let out = Outbox::from(tx);
        let golden = |raw: &str| serde_json::from_str::<Value>(raw).unwrap();
        for (from, want) in [(None, golden_text!("client/cloud_route.json")), (Some("9b1c"), golden_text!("client/cloud_route_from.json"))] {
            out.cloud_route(&relay::RouteAsk { host: "7f3a".into(), route: Route::Relay, from: from.map(Into::into) });
            let mut m: Value = rx.try_recv().unwrap();
            assert_eq!(Verb::of_id(m["id"].as_str().unwrap()), Some(Verb::Route));
            m["id"] = "c1".into();
            assert_eq!(m, golden(want));
        }
    }

    fn routed(a: &mut Account, id: &str, raw: &str) -> Then {
        let Reply::Machines { list, .. } = reply(raw) else { panic!("no machines") };
        a.apply(Reply::Machines { id: id.into(), list })
    }

    #[test]
    fn a_relay_refused_with_a_slot_shown_free_opens_the_dialog_naming_who_took_it() {
        let mut a = signed_in();
        a.listing("cloud-machines-1".into());
        let before = Fleet { machines: vec![machine("office", Some(Route::Network))], relay: Relay { used: 1, limit: 2 }, refused: None };
        a.apply(Reply::Machines { id: "cloud-machines-1".into(), list: Ok(before) });
        let ask = relay::RouteAsk { host: "7f3a".into(), route: Route::Relay, from: None };
        a.route("cloud-route-2".into(), ask.clone());
        assert_eq!(a.routing(), Some(&ask));
        let then = routed(&mut a, "cloud-route-2", golden_text!("server/cloud_machines_relay_full.json"));
        assert_eq!(then.full.map(|f| f.holders), Some(vec![("7f3a".to_string(), "home-imac".to_string())]), "pocketd's relay_full golden asks");
        assert_eq!(a.routing(), None);
        let mut a = signed_in();
        a.listing("cloud-machines-1".into());
        let mut office = machine("office", Some(Route::Network));
        office.host_id = "7f3a".into();
        let before = Fleet { machines: vec![office.clone(), machine("imac", Some(Route::Relay))], relay: Relay { used: 1, limit: 2 }, refused: None };
        a.apply(Reply::Machines { id: "cloud-machines-1".into(), list: Ok(before) });
        a.route("cloud-route-2".into(), ask);
        let after = Fleet {
            machines: vec![office, machine("imac", Some(Route::Relay)), machine("devbox-2", Some(Route::Relay))],
            relay: Relay { used: 2, limit: 2 },
            refused: Some("relay_full".into()),
        };
        let then = a.apply(Reply::Machines { id: "cloud-route-2".into(), list: Ok(after) });
        let full = then.full.expect("the dialog");
        assert_eq!(full.title(), "Both relay slots were just taken");
        assert_eq!(full.lead(), "Another device on your account just moved devbox-2 to the Zoes relay. office is still on your network.");
        assert_eq!(a.fleet().unwrap().unwrap().relay.used, 2, "the fresh list is the one shown");
    }

    #[test]
    fn a_route_answer_outranks_a_list_asked_for_before_it() {
        let mut a = signed_in();
        a.listing("cloud-machines-1".into());
        a.route("cloud-route-2".into(), relay::RouteAsk { host: "7f3a".into(), route: Route::Relay, from: None });
        let then = routed(&mut a, "cloud-route-2", golden_text!("server/cloud_machines.json"));
        assert_eq!(then.full, None, "nothing was refused");
        assert_eq!(a.fleet().unwrap().unwrap().machines[0].name, "home-imac");
        a.apply(Reply::Machines { id: "cloud-machines-1".into(), list: Ok(Fleet::default()) });
        assert_eq!(a.fleet().unwrap().unwrap().machines.len(), 2, "the older list is dropped");
    }

    #[test]
    fn one_route_change_runs_at_a_time() {
        let mut a = signed_in();
        assert!(a.can_route());
        a.route("cloud-route-1".into(), relay::RouteAsk { host: "7f3a".into(), route: Route::Network, from: None });
        assert!(!a.can_route(), "a second would drop the first one's answer");
        routed(&mut a, "cloud-route-1", golden_text!("server/cloud_machines.json"));
        assert!(a.can_route());
    }

    #[test]
    fn a_list_is_awaited_until_its_reply_lands() {
        let mut a = signed_in();
        assert!(!a.awaiting_list());
        a.listing("cloud-machines-1".into());
        assert!(a.awaiting_list(), "asking again now would drop this one's answer");
        a.apply(Reply::Machines { id: "cloud-machines-1".into(), list: Ok(Fleet::default()) });
        assert!(!a.awaiting_list());
    }

    #[test]
    fn a_failed_route_shows_on_machines_not_on_the_account() {
        let mut a = signed_in();
        a.route("cloud-route-1".into(), relay::RouteAsk { host: "7f3a".into(), route: Route::Network, from: None });
        a.apply(reply(r#"{"type":"error","id":"cloud-route-1","message":"the api answered 500"}"#));
        assert_eq!((a.machines_error(), a.error(), a.routing()), (Some("the api answered 500"), None, None));
    }

    #[test]
    fn signing_a_device_out_lists_the_machines_again() {
        let mut a = signed_in();
        a.revoke("cloud-revoke-1".into(), "d2".into());
        let then = a.apply(Reply::Devices { id: "cloud-revoke-1".into(), list: Ok(Vec::new()) });
        assert!(then.list);
        a.revoke("cloud-revoke-2".into(), "d2".into());
        let then = a.apply(Reply::Refused { verb: Verb::Revoke, id: "cloud-revoke-2".into(), message: "no".into() });
        assert_eq!((then.list, a.machines_error()), (false, Some("no")));
    }
}
