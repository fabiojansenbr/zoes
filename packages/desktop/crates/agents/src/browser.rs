//! A short-lived, local desktop request. Results carry paths, never frame bytes.
use crate::Outbox;
use serde::Deserialize;
use serde_json::{Value, json};
use std::time::{SystemTime, UNIX_EPOCH};

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Request {
    pub id: String,
    pub agent_id: String,
    pub tool: String,
    pub args: Value,
    pub deadline: u64,
}

impl Request {
    pub fn expired(&self) -> bool {
        SystemTime::now().duration_since(UNIX_EPOCH).map_or(true, |d| d.as_millis() >= u128::from(self.deadline))
    }
}

impl Outbox {
    pub fn browser_result(&self, id: &str, reply: Result<Value, String>) {
        let result = match reply {
            Ok(value) => json!({"value":value}),
            Err(error) => json!({"error":error}),
        };
        let _ = self.0.send(json!({"type":"browser.result","id":id,"result":result}));
    }
}
