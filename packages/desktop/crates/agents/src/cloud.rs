use crate::Event;
use serde::Deserialize;

#[derive(Deserialize, Clone, Debug, Default, PartialEq)]
#[serde(default, rename_all = "camelCase")]
pub struct Status {
    pub signed_in: bool,
    pub api_url: String,
    pub device_id: String,
    pub pending: Option<Pending>,
    /// Why the last sign-in ended without signing in.
    pub error: String,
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
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Verb {
    Login,
    Cancel,
    Logout,
    Machines,
}

impl Verb {
    const ALL: [Verb; 4] = [Verb::Login, Verb::Cancel, Verb::Logout, Verb::Machines];

    pub(crate) fn wire(self) -> &'static str {
        match self {
            Verb::Login => "cloud.login",
            Verb::Cancel => "cloud.cancel",
            Verb::Logout => "cloud.logout",
            Verb::Machines => "cloud.machines",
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
        list: Result<Vec<Machine>, String>,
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
    machines: Vec<Machine>,
}

pub(crate) fn decode(kind: &str, raw: &str) -> Option<Event> {
    let reply = match kind {
        "cloud.status" => {
            let id = serde_json::from_str::<Frame>(raw).ok()?.id;
            Reply::Status { status: serde_json::from_str(raw).ok()?, answers: Verb::of_id(&id) }
        }
        "cloud.login" => Reply::Code { id: serde_json::from_str::<Frame>(raw).ok()?.id, pending: serde_json::from_str(raw).ok()? },
        "cloud.machines" => {
            let f: Frame = serde_json::from_str(raw).ok()?;
            Reply::Machines { id: f.id, list: Ok(f.machines) }
        }
        "error" => {
            let f: Frame = serde_json::from_str(raw).ok()?;
            match Verb::of_id(&f.id)? {
                Verb::Machines => Reply::Machines { id: f.id, list: Err(f.message) },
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

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Account {
    status: Option<Status>,
    machines: Option<Result<Vec<Machine>, String>>,
    /// The machines request sent since the last sign-in; a reply to any other is stale.
    listing: Option<String>,
    waiting: Option<Verb>,
    /// The sign-in request still running; a code or refusal for any other is stale.
    signing_in: Option<String>,
    /// Why pocketd refused the last sign-in, cancel or sign-out.
    refused: Option<String>,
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

    pub fn error(&self) -> Option<&str> {
        self.refused.as_deref().or(self.status.as_ref().map(|s| s.error.as_str()).filter(|e| !e.is_empty()))
    }

    pub fn waiting(&self) -> Option<Verb> {
        self.waiting
    }

    pub fn machines(&self) -> Option<Result<&[Machine], &str>> {
        self.machines.as_ref().map(|m| m.as_deref().map_err(String::as_str))
    }

    pub fn signed_in(&self) -> bool {
        matches!(self.stage(), Stage::SignedIn { .. })
    }

    /// The link to this Mac's pocketd came up again: what it says next is all that holds.
    pub fn reset(&mut self) {
        *self = Self::default();
    }

    pub fn listing(&mut self, id: String) {
        self.listing = Some(id);
    }

    pub fn asked(&mut self, verb: Verb, id: String) {
        self.waiting = Some(verb);
        self.signing_in = (verb == Verb::Login).then_some(id);
        self.refused = None;
        if let Some(s) = &mut self.status {
            s.error.clear();
        }
    }

    fn signed_in_as(&self) -> Option<(String, String)> {
        match self.stage() {
            Stage::SignedIn { api, device } => Some((api.to_owned(), device.to_owned())),
            _ => None,
        }
    }

    /// Takes in a reply; true when the account just signed in, as `pocketd login --force` can as another device, so
    /// its machines should be listed.
    pub fn apply(&mut self, reply: Reply) -> bool {
        let was = self.signed_in_as();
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
                    return false;
                }
                if self.waiting == Some(Verb::Login) {
                    self.waiting = None;
                }
                let status = self.status.get_or_insert_default();
                if !status.signed_in {
                    (status.pending, status.error) = (Some(pending), String::new());
                }
            }
            Reply::Machines { id, list } => {
                if self.listing.as_ref() == Some(&id) {
                    self.machines = Some(list);
                }
            }
            Reply::Refused { verb, id, message } => {
                if verb == Verb::Login {
                    if self.signing_in.as_ref() != Some(&id) {
                        return false;
                    }
                    self.signing_in = None;
                }
                if self.waiting == Some(verb) {
                    self.waiting = None;
                }
                self.refused = Some(message);
            }
        }
        let now = self.signed_in_as();
        if now != was {
            (self.machines, self.listing) = (None, None);
        }
        now.is_some() && now != was
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::Outbox;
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

    #[test]
    fn cloud_frames_decode_from_pocketds_goldens() {
        let Reply::Status { status, answers } = reply(golden_text!("server/cloud_status_signed_in.json")) else { panic!("no status") };
        assert_eq!((status.signed_in, status.api_url.as_str(), status.device_id.as_str(), answers), (true, "https://api.zoes.app", "dev-1", None));
        let Reply::Status { status, .. } = reply(golden_text!("server/cloud_status_pending.json")) else { panic!("no status") };
        assert_eq!(status.pending.unwrap().link(), "https://api.zoes.app/device?code=ABCD-EFGH");
        let Reply::Status { status, .. } = reply(golden_text!("server/cloud_status_failed.json")) else { panic!("no status") };
        assert_eq!(status.error, "the code expired before it was approved; run login again");
        let Reply::Code { id, pending: p } = reply(golden_text!("server/cloud_login.json")) else { panic!("no code") };
        assert_eq!(id, "c2");
        assert_eq!((p.user_code.as_str(), p.expires_at), ("ABCD-EFGH", 1_800_000_600_000));
        let Reply::Machines { id, list: Ok(list) } = reply(golden_text!("server/cloud_machines.json")) else { panic!("no machines") };
        assert_eq!(id, "c3");
        assert_eq!((list[0].public_key.as_str(), list[1].public_key.as_str()), ("MFkw", "MFkx"));
        assert_eq!(
            (list[0].name.as_str(), list[0].addresses.as_slice(), list[1].addresses.len()),
            ("Studio", ["100.64.0.5".to_string(), "192.168.1.20".to_string()].as_slice(), 0)
        );
    }

    #[test]
    fn a_status_or_refusal_names_the_verb_it_answers_and_other_errors_are_not_ours() {
        let answered = r#"{"type":"cloud.status","id":"cloud-logout-4","signedIn":false,"apiUrl":"","deviceId":""}"#;
        assert!(matches!(reply(answered), Reply::Status { answers: Some(Verb::Logout), .. }));
        let refused = r#"{"type":"error","id":"cloud-login-2","message":"can't reach https://api.zoes.app"}"#;
        assert_eq!(reply(refused), Reply::Refused { verb: Verb::Login, id: "cloud-login-2".into(), message: "can't reach https://api.zoes.app".into() });
        let failed = r#"{"type":"error","id":"cloud-machines-3","message":"api said 503"}"#;
        assert_eq!(reply(failed), Reply::Machines { id: "cloud-machines-3".into(), list: Err("api said 503".into()) });
        assert!(decode("error", r#"{"type":"error","id":"host-2","message":"x"}"#).is_none());
        assert!(decode("error", r#"{"type":"error","id":"cloud-nope-2","message":"x"}"#).is_none());
    }

    #[test]
    fn a_link_without_the_code_filled_in_falls_back_to_the_plain_page() {
        let p =
            Pending { user_code: "A".into(), verification_uri: "https://api.zoes.app/device".into(), verification_uri_complete: String::new(), expires_at: 0 };
        assert_eq!(p.link(), "https://api.zoes.app/device");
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
                assert!(!a.apply(r));
                let Stage::Pending(p) = a.stage() else { panic!("not pending: {:?}", a.stage()) };
                assert_eq!(p.user_code, "ABCD-EFGH", "either one alone shows the code");
            }
            assert_eq!(a.waiting(), None, "the code ends the wait");
        }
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
    fn an_approved_code_signs_in_and_asks_for_the_machines_once() {
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_login.json")));
        assert!(a.apply(reply(golden_text!("server/cloud_status_signed_in.json"))), "signing in lists the machines");
        assert_eq!(a.stage(), Stage::SignedIn { api: "https://api.zoes.app", device: "dev-1" });
        assert!(!a.apply(reply(golden_text!("server/cloud_status_signed_in.json"))), "a repeated push asks no more");
        assert_eq!(a.machines(), None);
        a.listing("c3".into());
        a.apply(reply(golden_text!("server/cloud_machines.json")));
        assert_eq!(a.machines().unwrap().unwrap().len(), 2);
    }

    #[test]
    fn an_expired_code_shows_why_and_signs_out() {
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_login.json")));
        a.apply(reply(golden_text!("server/cloud_status_failed.json")));
        assert_eq!(a.stage(), Stage::SignedOut);
        assert_eq!(a.error(), Some("the code expired before it was approved; run login again"));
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
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_status_signed_in.json")));
        a.listing("c3".into());
        a.apply(reply(golden_text!("server/cloud_machines.json")));
        a.asked(Verb::Logout, "cloud-logout-5".into());
        a.apply(status(golden_text!("server/cloud_status_signed_in.json"), None));
        assert_eq!(a.waiting(), Some(Verb::Logout));
        a.apply(status(golden_text!("server/cloud_status_signed_out.json"), Some(Verb::Logout)));
        assert_eq!((a.waiting(), a.stage(), a.machines()), (None, Stage::SignedOut, None));
    }

    #[test]
    fn signing_in_again_as_another_device_or_api_drops_the_old_machines_and_lists_again() {
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_status_signed_in.json")));
        a.listing("c3".into());
        a.apply(reply(golden_text!("server/cloud_machines.json")));
        assert!(a.machines().is_some());
        let device = r#"{"type":"cloud.status","signedIn":true,"apiUrl":"https://api.zoes.app","deviceId":"dev-2"}"#;
        assert!(a.apply(reply(device)), "`pocketd login --force` signed in afresh");
        assert_eq!(a.machines(), None);
        a.listing("c3".into());
        a.apply(reply(golden_text!("server/cloud_machines.json")));
        assert!(a.machines().is_some());
        let api = r#"{"type":"cloud.status","signedIn":true,"apiUrl":"https://staging.zoes.app","deviceId":"dev-2"}"#;
        assert!(a.apply(reply(api)));
        assert_eq!(a.machines(), None);
    }

    #[test]
    fn a_machines_reply_to_an_earlier_request_is_dropped() {
        let machine = |name: &str| Machine { host_id: "h".into(), name: name.into(), public_key: String::new(), addresses: Vec::new(), updated_at: 0 };
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_status_signed_in.json")));
        a.listing("cloud-machines-1".into());
        a.apply(reply(r#"{"type":"cloud.status","signedIn":true,"apiUrl":"https://api.zoes.app","deviceId":"dev-2"}"#));
        a.listing("cloud-machines-2".into());
        a.apply(Reply::Machines { id: "cloud-machines-1".into(), list: Ok(vec![machine("old")]) });
        assert_eq!(a.machines(), None, "the list of the sign-in before");
        a.apply(Reply::Machines { id: "cloud-machines-1".into(), list: Err("api said 503".into()) });
        assert_eq!(a.machines(), None, "nor its failure");
        a.apply(Reply::Machines { id: "cloud-machines-2".into(), list: Ok(vec![machine("new")]) });
        assert_eq!(a.machines(), Some(Ok(&[machine("new")][..])));
    }

    #[test]
    fn a_failed_machines_list_shows_in_place_and_keeps_the_account_signed_in() {
        let mut a = signed_out();
        a.apply(reply(golden_text!("server/cloud_status_signed_in.json")));
        a.listing("cloud-machines-3".into());
        a.apply(Reply::Machines { id: "cloud-machines-3".into(), list: Err("api said 503".into()) });
        assert_eq!((a.machines(), a.error(), a.signed_in()), (Some(Err("api said 503")), None, true));
    }

    #[test]
    fn a_new_link_forgets_the_account_and_the_wait() {
        let mut a = signed_out();
        a.asked(Verb::Login, "cloud-login-6".into());
        a.reset();
        assert_eq!((a.stage(), a.waiting()), (Stage::Unknown, None));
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
    }
}
