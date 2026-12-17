//! One private tab per session, tied to the caller and to the local socket.
//! Never acquire a tab by URL or by focus: either could be the user's.
use super::Surface;
use crate::desktop::Desktop;
use agents::browser::Request;
use futures::channel::oneshot;
use gpui_kit::*;
use serde_json::json;
use std::{
    rc::{Rc, Weak},
    time::{Duration, Instant},
};
use web::media::Clip;
use workspace::{Place, Tab, tree::PaneId};

pub(super) struct Driver {
    agent: String,
    page: Weak<Surface>,
    recording: Option<Recording>,
    filling: bool,
}

struct Recording {
    stop: oneshot::Sender<()>,
    task: Task<Clip>,
}

impl Driver {
    pub(super) fn label(&self) -> &'static str {
        if self.capturing() { "● Recording · Stop agent" } else { "Agent · Stop" }
    }

    fn capturing(&self) -> bool {
        self.recording.as_ref().is_some_and(|clip| !clip.stop.is_canceled())
    }
}
impl Drop for Driver {
    fn drop(&mut self) {
        if let Some(page) = self.page.upgrade() {
            page.stop_control()
        }
    }
}

impl Desktop {
    pub(crate) fn disconnect_browser(&mut self, cx: &mut Context<Self>) {
        for b in self.browsers.tabs.values_mut() {
            b.stop_driver()
        }
        cx.notify();
    }

    pub(crate) fn release_closed_browsers(&mut self, cx: &mut Context<Self>) {
        for b in self.browsers.tabs.values_mut() {
            if b.driver.as_ref().is_some_and(|d| self.agents.get(&d.agent).is_none()) {
                b.stop_driver();
                cx.notify();
            }
        }
    }

    pub(crate) fn caller_pane(&self, agent: &str, cx: &App) -> Option<PaneId> {
        let terminal = &self.agents.get(agent)?.terminal_id;
        self.workspaces
            .read(cx)
            .get(&self.session_tree(cx)?)?
            .shown()
            .into_iter()
            .find_map(|(pane, tab)| matches!(tab, Tab::Term(id) if id == terminal).then_some(pane))
    }

    pub(crate) fn credential_page(&self, agent: &str) -> Option<(u64, Rc<Surface>)> {
        self.browsers.tabs.iter().find_map(|(&id, b)| {
            let driver = b.driver.as_ref()?;
            if driver.agent != agent || driver.capturing() || driver.filling || !self.browsers.shown.contains(&id) || b.asking.is_some() {
                return None;
            }
            Some((id, b.page.clone()?))
        })
    }

    // Acquire on the UI thread before yielding to the engine. Even if the
    // caller disconnects, this page cannot serve another agent command.
    pub(crate) fn begin_private_fill(&mut self, agent: &str, id: u64) -> Option<Rc<Surface>> {
        let (_, page) = self.credential_page(agent).filter(|(tab, _)| *tab == id)?;
        self.browsers.tabs.get_mut(&id)?.driver.as_mut()?.filling = true;
        Some(page)
    }

    pub(crate) fn release_private_page(&mut self, id: u64) {
        if let Some(b) = self.browsers.tabs.get_mut(&id) {
            b.stop_driver();
        }
    }

    pub(crate) fn browser_request(&mut self, req: Request, window: &mut Window, cx: &mut Context<Self>) {
        if req.tool == "cancel_secret" {
            return self.withdraw_private(&req.agent_id, &req.id, cx);
        }
        if req.expired() {
            if req.tool == "use_secret" {
                self.outbox.local.browser_result(&req.id, Ok(json!({"ok":false})));
            }
            return;
        }
        if matches!(req.tool.as_str(), "request_secret" | "use_secret") {
            return self.private_request(req, window, cx);
        }
        let out = self.outbox.local.clone();
        let refuse = |why: &str| out.browser_result(&req.id, Err(why.into()));
        let tab = self.browsers.tabs.iter().find_map(|(&id, b)| b.driver.as_ref().filter(|d| d.agent == req.agent_id).map(|_| id));
        let Some(id) = tab else {
            if req.tool != "browser_open" {
                return refuse("Use browser_open first");
            }
            let Some(pane) = self.caller_pane(&req.agent_id, cx) else { return refuse("Show the calling chat on this desktop first") };
            if self.overlay.is_some() {
                return refuse("Dismiss the open dialog before opening a browser");
            }
            let Some(url) = req.args["url"].as_str().and_then(|s| url::Url::parse(s).ok()) else { return refuse("Invalid browser URL") };
            if !matches!(url.scheme(), "http" | "https") || !url.username().is_empty() || url.password().is_some() {
                return refuse("Only HTTP(S) without credentials is supported");
            }
            let place = self.beside_chat(Place::Pane(Some(pane)), cx);
            let Some(tree) = self.place(cx) else { return refuse("Cannot open the browser") };
            let id = self.browsers.open();
            let Some(b) = self.browsers.tabs.get_mut(&id) else { return refuse("Cannot open the browser") };
            b.private = true;
            b.controlled.set(true);
            self.browse(id, "about:blank".into(), window, cx);
            let Some(b) = self.browsers.tabs.get_mut(&id) else { return refuse("Cannot open the browser") };
            let Some(page) = b.page.clone() else {
                self.browsers.tabs.remove(&id);
                return refuse("The in-app browser isn't available");
            };
            if let Err(e) = page.start_control(url.as_str()) {
                self.browsers.tabs.remove(&id);
                return refuse(&e);
            }
            b.driver = Some(Driver { agent: req.agent_id, page: Rc::downgrade(&page), recording: None, filling: false });
            self.publish_browser(&tree, id, place, cx);
            cx.spawn(async move |_, _| {
                out.browser_result(&req.id, page.wait_for_page().await);
            })
            .detach();
            return;
        };
        let shown = self.browsers.shown.contains(&id);
        let Some(b) = self.browsers.tabs.get_mut(&id) else { return refuse("Browser tab closed") };
        if req.tool == "browser_stop" {
            b.stop_driver();
            cx.notify();
            return out.browser_result(&req.id, Ok(json!({"stopped":true})));
        }
        let Some(driver) = b.driver.as_mut() else { return refuse("No browser control") };
        if driver.filling {
            return refuse("Private delivery in progress");
        }
        if req.tool == "browser_record" && req.args["action"] == "stop" {
            let Some(recording) = driver.recording.take() else { return refuse("No recording") };
            let _ = recording.stop.send(());
            cx.notify();
            cx.spawn(async move |_, cx| {
                let clip = recording.task.await;
                let result = cx.background_spawn(async move { clip.finish().await }).await;
                out.browser_result(&req.id, result.map(|path| json!({"path":path})));
            })
            .detach();
            return;
        }
        if !shown || b.asking.is_some() {
            return refuse("Show the browser tab and dismiss any dialogs first");
        }
        let Some(page) = b.page.clone() else { return refuse("Page closed") };
        if req.tool == "browser_record" {
            if driver.recording.is_some() {
                return refuse("Recording already started");
            }
            cx.spawn(async move |this, cx| {
                let clip = cx.background_spawn(async { Clip::start() }).await;
                let result = this.update(cx, |d, cx| {
                    let mut clip = clip?;
                    let driver = d.browsers.tabs.get_mut(&id).and_then(|b| b.driver.as_mut()).ok_or("Browser control ended")?;
                    if req.expired()
                        || driver.filling
                        || driver.agent != req.agent_id
                        || !driver.page.ptr_eq(&Rc::downgrade(&page))
                        || driver.recording.is_some()
                    {
                        return Err("Recording request expired or superseded".into());
                    }
                    let (stop, mut stopped) = oneshot::channel();
                    let weak = driver.page.clone();
                    let task = cx.spawn(async move |this, cx| {
                        let start = Instant::now();
                        while start.elapsed() < Duration::from_secs(60) && matches!(stopped.try_recv(), Ok(None)) {
                            let tick = cx.background_executor().timer(web::media::FRAME_INTERVAL);
                            let Some(page) = weak.upgrade() else { break };
                            if !page.control_visible() {
                                tick.await;
                                continue;
                            }
                            let frame = match page.capture_viewport(true).await {
                                Ok(frame) => frame,
                                Err(_) if !page.control_visible() => {
                                    tick.await;
                                    continue;
                                }
                                Err(_) => break,
                            };
                            if !clip.push(frame) {
                                break;
                            }
                            tick.await;
                        }
                        clip.seal();
                        drop(stopped);
                        let _ = this.update(cx, |_, cx| cx.notify());
                        clip
                    });
                    driver.recording = Some(Recording { stop, task });
                    cx.notify();
                    Ok(json!({"recording":true}))
                });
                if let Ok(reply) = result {
                    out.browser_result(&req.id, reply)
                }
            })
            .detach();
            return;
        }
        if req.tool == "browser_resize" && driver.capturing() {
            return refuse("Stop recording before resizing");
        }
        let reduced = cx.reduce_motion();
        cx.spawn(async move |_, cx| {
            let result = if req.tool == "browser_screenshot" {
                match page.capture_viewport(false).await {
                    Ok(data) => cx.background_spawn(async move { web::media::save_png(data) }).await.map(|path| json!({"path":path})),
                    Err(e) => Err(e),
                }
            } else {
                page.browser_command_with_motion(&req.tool, &req.args, reduced).await
            };
            out.browser_result(&req.id, result);
        })
        .detach();
    }
}
