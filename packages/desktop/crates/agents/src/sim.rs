//! The page pocketd serves to show and drive iOS Simulators and Android emulators, from `sim.open`, and the devices agents open.

use crate::Event;
use crate::ids::{NEXT, SIM};
use crate::outbox::Outbox;
use serde::Deserialize;
use serde_json::json;
use std::sync::atomic::Ordering;

/// A device an agent opened.
#[derive(Clone, Debug, Default, PartialEq, Deserialize)]
#[serde(default)]
pub struct Shown {
    #[serde(rename = "agentId")]
    pub agent: String,
    /// The host it runs on; empty for this machine.
    #[serde(rename = "hostId")]
    pub host: String,
    pub udid: String,
}

#[derive(Deserialize, Default)]
#[serde(default)]
struct Frame {
    id: String,
    url: String,
    message: String,
}

pub(super) fn decode(kind: &str, raw: &str) -> Option<Event> {
    if kind == "sim.show" {
        return serde_json::from_str(raw).ok().map(Event::SimShow);
    }
    if !matches!(kind, "sim.opened" | "error") {
        return None;
    }
    let f: Frame = serde_json::from_str(raw).ok()?;
    match kind {
        "sim.opened" => Some(Event::SimOpened(Ok(f.url))),
        "error" if f.id.starts_with(SIM) => Some(Event::SimOpened(Err(f.message))),
        _ => None,
    }
}

impl Outbox {
    /// Asks pocketd for the devices' page; `Event::SimOpened` answers.
    pub fn sim_open(&self) {
        let _ = self.0.send(json!({"type": "sim.open", "id": format!("{SIM}{}", NEXT.fetch_add(1, Ordering::Relaxed))}));
    }
}

#[cfg(test)]
mod tests {
    use super::{Shown, decode};
    use crate::Event;

    #[test]
    fn a_device_an_agent_opened_names_its_chat_and_its_machine() {
        let raw = r#"{"type":"sim.show","agentId":"a1","hostId":"mac-mini","udid":"U1"}"#;
        assert!(serde_json::from_str::<crate::event::Frame>(raw).is_ok(), "the link drops what doesn't read as a frame");
        let Some(Event::SimShow(shown)) = decode("sim.show", raw) else { panic!("not read") };
        assert_eq!(shown, Shown { agent: "a1".into(), host: "mac-mini".into(), udid: "U1".into() });
    }
}
