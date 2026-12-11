//! Signing an agent in on a host with the vendor's own login, as pocketd's `host.agent_login` messages carry it.

use crate::Event;
use serde::Deserialize;

pub(crate) const LOGIN: &str = "login-";

/// How a login on a host goes.
#[derive(Clone, Debug, PartialEq)]
pub enum Reply {
    /// Where to authorize `provider`'s login on `host`.
    Url {
        request: String,
        host: String,
        provider: String,
        url: String,
    },
    Done {
        host: String,
        provider: String,
        ok: bool,
        message: Option<String>,
    },
    Failed {
        request: String,
        message: String,
    },
}

#[derive(Deserialize, Default)]
#[serde(default, rename_all = "camelCase")]
struct Frame {
    id: String,
    host_id: String,
    provider: String,
    url: String,
    ok: bool,
    message: Option<String>,
}

pub(crate) fn decode(kind: &str, raw: &str) -> Option<Event> {
    if !matches!(kind, "host.agent_login" | "host.agent_login.done" | "error") {
        return None;
    }
    let f: Frame = serde_json::from_str(raw).ok()?;
    Some(Event::AgentLogin(match kind {
        "host.agent_login" => Reply::Url { request: f.id, host: f.host_id, provider: f.provider, url: f.url },
        "host.agent_login.done" => Reply::Done { host: f.host_id, provider: f.provider, ok: f.ok, message: f.message },
        _ if f.id.starts_with(LOGIN) => Reply::Failed { request: f.id, message: f.message.unwrap_or_default() },
        _ => return None,
    }))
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

    fn reply(kind: &str, raw: &str) -> Reply {
        match decode(kind, raw) {
            Some(Event::AgentLogin(r)) => r,
            _ => panic!("no reply"),
        }
    }

    #[test]
    fn login_frames_become_replies() {
        let Reply::Url { request, host, provider, url } = reply("host.agent_login", golden_text!("server/host_agent_login.json")) else { panic!("no url") };
        assert_eq!((request.as_str(), host.as_str(), provider.as_str()), ("l1", "cloud-1", "claude"));
        assert!(url.starts_with("https://claude.com/cai/oauth/authorize?"));
        assert_eq!(
            reply("host.agent_login.done", golden_text!("server/host_agent_login_done.json")),
            Reply::Done { host: "cloud-1".into(), provider: "claude".into(), ok: true, message: None }
        );
        assert_eq!(
            reply("host.agent_login.done", golden_text!("server/host_agent_login_failed.json")),
            Reply::Done { host: "cloud-1".into(), provider: "codex".into(), ok: false, message: Some("codex login ended before it signed in".into()) }
        );
        let refused = r#"{"type":"error","id":"login-2","message":"No such host"}"#;
        assert_eq!(reply("error", refused), Reply::Failed { request: "login-2".into(), message: "No such host".into() });
        assert!(decode("error", r#"{"type":"error","id":"host-2","message":"x"}"#).is_none());
    }

    #[test]
    fn login_verbs_read_as_pocketds_goldens() {
        let (tx, rx) = std::sync::mpsc::channel();
        let out = Outbox::from(tx);
        let sent = |id: String, golden: &str| {
            let mut m: Value = rx.try_recv().unwrap();
            assert!(id.starts_with(LOGIN));
            assert_eq!(m["id"], id.as_str());
            m["id"] = Value::Null;
            let mut want: Value = serde_json::from_str(golden).unwrap();
            want["id"] = Value::Null;
            assert_eq!(m, want);
        };
        sent(out.host_agent_login("cloud-1", "claude"), golden_text!("client/host_agent_login.json"));
        sent(out.host_agent_login_cancel("cloud-1"), golden_text!("client/host_agent_login_cancel.json"));
    }
}
