//! The command surface shared by CEF, WebView2 and WKWebView.
use super::Page;
use serde_json::{Value, json};
use std::time::Duration;
use url::Url;

type Response = Result<Value, String>;

pub(super) fn origin(url: &str) -> Option<String> {
    let u = Url::parse(url).ok()?;
    (matches!(u.scheme(), "http" | "https") && u.username().is_empty() && u.password().is_none()).then(|| u.origin().ascii_serialization())
}

impl Page {
    pub async fn wait_for_page(&self) -> Response {
        for _ in 0..100 {
            async_io::Timer::after(Duration::from_millis(60)).await;
            if !self.control_active() {
                return Err("Browser control ended".into());
            }
            if !self.page_loading() && self.check_control().is_ok() {
                return Ok(json!({"opened":true,"url":self.url()}));
            }
        }
        Err("Page not ready. Check the tab or try browser_snapshot.".into())
    }

    /// A base64-encoded image of the viewport, for a PNG or an MP4 frame.
    #[cfg(not(wkwebview))]
    pub async fn capture_viewport(&self, video: bool) -> Result<String, String> {
        let params = if video { json!({"format":"jpeg","quality":78}) } else { json!({"format":"png"}) };
        let mut result = self.command("Page.captureScreenshot", params).await?;
        match result["data"].take() {
            Value::String(data) => Ok(data),
            _ => Err("No image returned".into()),
        }
    }

    pub(in crate::page) fn remove_pointer(&self) {
        self.run("(() => { const key = Symbol.for('zoes.browser.pointer'); window[key]?.host?.remove(); delete window[key]; })()");
    }

    async fn control_step(&self, args: &Value, commit: bool, reduced: bool) -> Response {
        let script = include_str!("control.js");
        let pointer = include_str!("pointer.js");
        let expression = format!("({script})({args}, {}, ({pointer}), {commit}, {reduced})", cfg!(wkwebview));
        self.eval_control(&expression).await
    }

    // Keep private input out of browser_act, its JSON response and its
    // failure messages. The desktop rechecks the same field at delivery.
    pub async fn private_field(&self, site: &str, field: &str, input: Option<(&str, &str)>) -> Option<String> {
        self.check_control().ok()?;
        let url = Url::parse(&self.url()?).ok()?;
        if url.origin().ascii_serialization() != site
            || self.page_loading()
            || !(url.scheme() == "https" || url.scheme() == "http" && matches!(url.host_str(), Some("localhost" | "127.0.0.1" | "[::1]")))
        {
            return None;
        }
        let script = include_str!("private.js");
        let argument = input.map(|(kind, text)| json!({"type":kind,"text":text}));
        let result = self.eval_control(&format!("({script})({},{},{})", json!(site), json!(field), json!(argument))).await.ok()?;
        if let Some((kind, _)) = input {
            return (result["ok"] == true).then(|| kind.into());
        }
        match result["type"].as_str()? {
            kind @ ("Password" | "One-time code") => Some(kind.into()),
            _ => None,
        }
    }

    async fn eval_control(&self, expression: &str) -> Response {
        #[cfg(wkwebview)]
        let value = self.evaluate_control(expression).await?;
        #[cfg(not(wkwebview))]
        let value = self.command("Runtime.evaluate", json!({"expression":expression,"returnByValue":true})).await?["result"]["value"].take();
        if let Some(message) = value["error"].as_str() {
            return Err(message.chars().take(250).collect());
        }
        if !value.is_object() || value.to_string().len() > 120_000 {
            return Err("Cannot inspect this page".into());
        }
        Ok(value)
    }

    pub async fn browser_command(&self, tool: &str, args: &Value) -> Response {
        self.browser_command_with_motion(tool, args, false).await
    }

    pub async fn browser_command_with_motion(&self, tool: &str, args: &Value, reduced: bool) -> Response {
        if tool == "browser_open" {
            if !self.control_visible() {
                return Err("Show the agent's browser tab first".into());
            }
        } else {
            self.check_control()?;
        }
        match tool {
            "browser_open" => {
                let url = args["url"].as_str().ok_or("Missing URL")?;
                if !self.same_origin(url) {
                    return Err("Stop this tab before opening another origin".into());
                }
                self.load(url);
                self.wait_for_page().await
            }
            #[cfg(wkwebview)]
            "browser_resize" => {
                self.remove_pointer();
                self.resize_viewport(args).await
            }
            #[cfg(not(wkwebview))]
            "browser_resize" => {
                self.remove_pointer();
                if args.get("width").is_none() {
                    self.command("Emulation.clearDeviceMetricsOverride", json!({})).await?;
                } else {
                    self.command(
                        "Emulation.setDeviceMetricsOverride",
                        json!({"width":args["width"],"height":args["height"],"deviceScaleFactor":1,"mobile":false}),
                    )
                    .await?;
                }
                Ok(json!({"resized":true}))
            }
            "browser_console" => self.console_messages().await,
            "browser_snapshot" | "browser_act" => {
                let mut value = self.control_step(args, false, reduced).await?;
                if let Some(ms @ 1..=250) = value["moveMs"].as_u64() {
                    // Yield to the webview and recorder. A hidden or released tab
                    // must never execute an action that was still in flight.
                    async_io::Timer::after(Duration::from_millis(ms)).await;
                    self.check_control()?;
                    value = self.control_step(args, true, reduced).await?;
                }
                #[cfg(not(wkwebview))]
                if args["action"] == "click" {
                    let x = value["x"].as_f64().ok_or("Missing click position")?;
                    let y = value["y"].as_f64().ok_or("Missing click position")?;
                    for event in ["mousePressed", "mouseReleased"] {
                        self.command("Input.dispatchMouseEvent", json!({"type":event,"x":x,"y":y,"button":"left","clickCount":1})).await?;
                    }
                    return Ok(json!({"performed":"click"}));
                }
                #[cfg(not(wkwebview))]
                if args["action"] == "press" {
                    let key = args["key"].as_str().unwrap_or_default();
                    let code = match key {
                        "Enter" => 13,
                        "Tab" => 9,
                        "Escape" => 27,
                        "ArrowUp" => 38,
                        "ArrowDown" => 40,
                        _ => return Err("Unsupported key".into()),
                    };
                    for event in ["keyDown", "keyUp"] {
                        let text = if key == "Enter" && event == "keyDown" { "\r" } else { "" };
                        self.command("Input.dispatchKeyEvent", json!({"type":event,"key":key,"code":key,"windowsVirtualKeyCode":code,"text":text})).await?;
                    }
                }
                Ok(value)
            }
            _ => Err("Unknown browser command".into()),
        }
    }
}
