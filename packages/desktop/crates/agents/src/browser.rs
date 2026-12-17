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

/// The name of the request that stops the one sharing its id. It gets no answer of its own.
pub const CANCEL: &str = "browser_cancel";

/// The one answer a request is owed. pocketd keeps the chat's next request back until it comes, so work dropped
/// partway still answers.
pub struct Reply {
    out: Outbox,
    id: Option<String>,
}

impl Reply {
    pub fn send(mut self, result: Result<Value, String>) {
        if let Some(id) = self.id.take() {
            self.out.browser_result(&id, result)
        }
    }

    pub fn refuse(self, why: &str) {
        self.send(Err(why.into()))
    }
}

impl Drop for Reply {
    fn drop(&mut self) {
        if let Some(id) = self.id.take() {
            self.out.browser_result(&id, Err("Browser control ended".into()))
        }
    }
}

impl Outbox {
    pub fn browser_reply(&self, request: &Request) -> Reply {
        Reply { out: self.clone(), id: Some(request.id.clone()) }
    }

    pub fn browser_result(&self, id: &str, reply: Result<Value, String>) {
        let result = match reply {
            Ok(value) => json!({"value":value}),
            Err(error) => json!({"error":error}),
        };
        let _ = self.0.send(json!({"type":"browser.result","id":id,"result":result}));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_request_is_answered_once_even_when_its_work_is_dropped() {
        let (tx, rx) = std::sync::mpsc::channel();
        let out = Outbox::from(tx);
        let request = |id: &str| Request { id: id.into(), agent_id: "a".into(), tool: "browser_act".into(), args: json!({}), deadline: 0 };
        out.browser_reply(&request("done")).send(Ok(json!({"performed":"click"})));
        out.browser_reply(&request("refused")).refuse("Page closed");
        drop(out.browser_reply(&request("dropped")));
        let sent: Vec<_> = rx.try_iter().map(|m| (m["id"].clone(), m["result"].clone())).collect();
        assert_eq!(
            sent,
            [
                (json!("done"), json!({"value":{"performed":"click"}})),
                (json!("refused"), json!({"error":"Page closed"})),
                (json!("dropped"), json!({"error":"Browser control ended"})),
            ]
        );
    }
}
