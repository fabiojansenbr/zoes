//! The ports listening under a pocketd's terminals, from `ports.list`, and stopping one with `port.stop`.

use crate::Event;
use crate::ids::{NEXT, PORT_STOP};
use crate::outbox::Outbox;
use serde::Deserialize;
use serde_json::json;
use std::sync::atomic::Ordering;

/// A listener whose process descends from one of pocketd's terminals.
#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default, rename_all = "camelCase")]
pub struct Port {
    pub pid: i64,
    pub pgid: i64,
    pub port: u16,
    pub address: String,
    pub terminal_id: String,
    pub cwd: String,
    pub argv: Vec<String>,
    /// Unix seconds.
    pub started_at: i64,
}

#[derive(Deserialize, Default)]
#[serde(default)]
struct Frame {
    id: String,
    ports: Vec<Port>,
    pid: i64,
    message: String,
}

pub(super) fn decode(kind: &str, raw: &str) -> Option<Event> {
    if !matches!(kind, "ports.list" | "port.stopped" | "error") {
        return None;
    }
    let f: Frame = serde_json::from_str(raw).ok()?;
    match kind {
        "ports.list" => Some(Event::Ports(f.ports)),
        "port.stopped" => Some(Event::PortStopped { request: f.id, stopped: Ok(f.pid) }),
        "error" if f.id.starts_with(PORT_STOP) => Some(Event::PortStopped { request: f.id, stopped: Err(f.message) }),
        _ => None,
    }
}

pub(super) fn list_request() -> serde_json::Value {
    json!({"type": "ports.list", "id": format!("ports-{}", NEXT.fetch_add(1, Ordering::Relaxed))})
}

impl Outbox {
    /// Asks pocketd to stop the process listening as `pid`; returns the request's id, which its answer carries.
    pub fn port_stop(&self, pid: i64) -> String {
        let id = format!("{PORT_STOP}{}", NEXT.fetch_add(1, Ordering::Relaxed));
        let _ = self.0.send(json!({"type": "port.stop", "id": id, "pid": pid}));
        id
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::Agents;

    const LIST: &str = r#"{"type":"ports.list","id":"r1","ports":[{"pid":4242,"pgid":4240,"port":5173,"address":"127.0.0.1","terminalId":"t1","cwd":"/abs/worktree/path","argv":["node","/abs/node_modules/.bin/vite"],"startedAt":1765180000}]}"#;

    #[test]
    fn a_ports_list_decodes_each_listener() {
        let Some(Event::Ports(ports)) = decode("ports.list", LIST) else { panic!("no ports") };
        assert_eq!(
            ports,
            [Port {
                pid: 4242,
                pgid: 4240,
                port: 5173,
                address: "127.0.0.1".into(),
                terminal_id: "t1".into(),
                cwd: "/abs/worktree/path".into(),
                argv: vec!["node".into(), "/abs/node_modules/.bin/vite".into()],
                started_at: 1765180000,
            }]
        );
    }

    #[test]
    fn a_stop_answers_with_its_pid_or_pocketds_refusal() {
        let stopped = decode("port.stopped", r#"{"type":"port.stopped","id":"portstop-2","pid":4242}"#);
        assert!(matches!(stopped, Some(Event::PortStopped { request, stopped: Ok(4242) }) if request == "portstop-2"));
        let refused = decode("error", r#"{"type":"error","id":"portstop-3","code":"port_unknown","message":"No such port"}"#);
        assert!(matches!(refused, Some(Event::PortStopped { stopped: Err(m), .. }) if m == "No such port"));
        assert!(decode("error", r#"{"type":"error","id":"create-1","message":"x"}"#).is_none());
    }

    #[test]
    fn each_pocketd_keeps_its_own_list_until_it_reconnects() {
        let mut a = Agents::default();
        let Some(list) = decode("ports.list", LIST) else { panic!("no ports") };
        a.apply(list);
        a.apply_from(Some("devbox"), Event::Ports(Vec::new()));
        assert_eq!((a.ports[""].len(), a.ports["devbox"].len()), (1, 0));
        a.apply(Event::Connected { scopes: vec![], caps: vec![], version: String::new() });
        assert!(!a.ports.contains_key("") && a.ports.contains_key("devbox"));
    }
}
