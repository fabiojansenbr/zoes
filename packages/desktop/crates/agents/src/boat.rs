//! The Boat account whose cloud machines this Mac's pocketd links as hosts, as its `boat.*` messages carry it.

use crate::Event;
use serde::Deserialize;

pub(crate) const BOAT: &str = "boat-";

/// The Boat account; `account`, `plan` and `balance` (dollars) are known while connected and Boat answers.
#[derive(Deserialize, Clone, Debug, Default, PartialEq)]
pub struct Account {
    pub connected: bool,
    /// Who is signed in, as Boat names them.
    #[serde(default)]
    pub account: Option<String>,
    #[serde(default)]
    pub plan: Option<String>,
    #[serde(default)]
    pub balance: Option<f64>,
    /// On Boat's free trial, which stops a machine two hours after each wake.
    #[serde(default)]
    pub trial: bool,
}

/// How a `boat.*` or Boat host verb went.
#[derive(Clone, Debug, PartialEq)]
pub enum Reply {
    Account {
        request: String,
        account: Account,
    },
    /// Where to authorize Zoes on boat.dev; answers a `boat.signin`.
    SignIn {
        request: String,
        url: String,
    },
    Done(String),
    Failed {
        request: String,
        message: String,
    },
}

/// The machine sizes Boat sells, smallest first; the last two need a bigger plan.
pub const SIZES: [&str; 4] = ["small", "default", "large", "xlarge"];

#[derive(Deserialize, Default)]
#[serde(default)]
struct Frame {
    id: String,
    message: String,
    url: String,
}

pub(crate) fn decode(kind: &str, raw: &str) -> Option<Event> {
    if kind == "boat.account" {
        let f: Frame = serde_json::from_str(raw).ok()?;
        return Some(Event::Boat(Reply::Account { request: f.id, account: serde_json::from_str(raw).ok()? }));
    }
    if kind == "boat.signin" {
        let f: Frame = serde_json::from_str(raw).ok()?;
        return Some(Event::Boat(Reply::SignIn { request: f.id, url: f.url }));
    }
    if !matches!(kind, "error" | "ack") {
        return None;
    }
    let f: Frame = serde_json::from_str(raw).ok()?;
    if !f.id.starts_with(BOAT) {
        return None;
    }
    Some(Event::Boat(if kind == "ack" { Reply::Done(f.id) } else { Reply::Failed { request: f.id, message: f.message } }))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::Outbox;
    use serde_json::Value;

    macro_rules! golden_text {
        ($name:literal) => {
            include_str!(concat!("../../../../pocketd/internal/proto/testdata/golden/", $name))
        };
    }

    #[test]
    fn boat_frames_become_boat_replies() {
        let account = |raw: &str| match decode("boat.account", raw) {
            Some(Event::Boat(Reply::Account { request, account })) => (request, account),
            _ => panic!("no account"),
        };
        assert_eq!(
            account(golden_text!("server/boat_account.json")),
            ("b1".into(), Account { connected: true, account: Some("mingo".into()), plan: Some("plan_20".into()), balance: Some(14.8), trial: false })
        );
        assert_eq!(account(golden_text!("server/boat_account_disconnected.json")), ("b2".into(), Account::default()));
        let reply = |kind: &str, raw: &str| match decode(kind, raw) {
            Some(Event::Boat(r)) => r,
            _ => panic!("no reply"),
        };
        let refused = r#"{"type":"error","id":"boat-3","message":"Boat turned the sign-in down","code":"boat_signin"}"#;
        assert_eq!(reply("error", refused), Reply::Failed { request: "boat-3".into(), message: "Boat turned the sign-in down".into() });
        let Reply::SignIn { request, url } = reply("boat.signin", golden_text!("server/boat_signin.json")) else { panic!("no sign-in") };
        assert_eq!(request, "s1");
        assert!(url.starts_with("https://boat.dev/api/boat/oauth2/authorize?"));
        let (_, trial) = account(golden_text!("server/boat_account_trial.json"));
        assert_eq!(trial, Account { connected: true, account: Some("mingo".into()), plan: Some("trial".into()), balance: Some(14.8), trial: true });
        assert_eq!(reply("ack", r#"{"type":"ack","id":"boat-4"}"#), Reply::Done("boat-4".into()));
        assert!(decode("ack", r#"{"type":"ack","id":"host-4"}"#).is_none(), "a host verb's answer");
    }

    #[test]
    fn boat_verbs_read_as_pocketds_goldens() {
        let (tx, rx) = std::sync::mpsc::channel();
        let out = Outbox::from(tx);
        let sent = |id: String| {
            let mut m: Value = rx.try_recv().unwrap();
            assert!(id.starts_with(BOAT));
            assert_eq!(m["id"], id.as_str());
            m["id"] = Value::Null;
            m
        };
        let golden = |raw: &str| {
            let mut m: Value = serde_json::from_str(raw).unwrap();
            m["id"] = Value::Null;
            m
        };
        assert_eq!(sent(out.boat_status()), golden(golden_text!("client/boat_status.json")));
        assert_eq!(sent(out.boat_signin()), golden(golden_text!("client/boat_signin.json")));
        assert_eq!(sent(out.boat_signin_cancel()), golden(golden_text!("client/boat_signin_cancel.json")));
        assert_eq!(sent(out.boat_disconnect()), golden(golden_text!("client/boat_disconnect.json")));
        assert_eq!(sent(out.boat_create("cloud-1", "default", None)), golden(golden_text!("client/boat_create.json")));
        assert_eq!(sent(out.host_wake("cloud-1")), golden(golden_text!("client/host_wake.json")));
        assert_eq!(sent(out.host_sleep("cloud-1")), golden(golden_text!("client/host_sleep.json")));
    }
}
