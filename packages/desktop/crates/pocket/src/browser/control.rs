//! One private tab per session, tied to the caller and to the socket of the
//! pocketd it runs under, this machine's or a host's. A host's agent gets the
//! host's `localhost`, never this machine's or its network. Never acquire a tab by URL or by focus: either could be the user's.
use super::Surface;
use crate::desktop::Desktop;
use crate::side_panel::ports::{Opens, opens};
use agents::browser::{self, Reply, Request};
use futures::channel::oneshot;
use gpui_kit::*;
use serde_json::{Value, json};
use std::{
    path::PathBuf,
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
    /// What the last recording came to, for a stop whose answer never reached the chat.
    recorded: Option<Value>,
    running: Option<Running>,
}

struct Recording {
    stop: oneshot::Sender<()>,
    /// The clip, and why it ended before it was asked to.
    task: Task<(Clip, Option<String>)>,
}

/// Tells the page its recording ended when dropped.
struct RecordingFlag(std::rc::Weak<Surface>);

impl Drop for RecordingFlag {
    fn drop(&mut self) {
        if let Some(page) = self.0.upgrade() {
            page.set_recording(false);
        }
    }
}

/// The request under way. Dropping it ends the work and answers the request.
struct Running {
    request: String,
    /// Stops the work at its next step. Finishing a recording has none: the clip would go with it.
    stop: Option<oneshot::Sender<()>>,
    _task: Task<()>,
}

impl Driver {
    pub(super) fn follows(&self, url: &str) -> bool {
        !self.filling && web_page(url).is_some()
    }

    fn capturing(&self) -> bool {
        self.recording.as_ref().is_some_and(|clip| !clip.stop.is_canceled())
    }
}

const ASKING: &str = "The page asked the user a question in the browser tab and waits for their answer. Retrying won't help: ask the user to answer it.";

/// `url`, if an agent may open it.
fn web_page(url: &str) -> Option<url::Url> {
    let url = url::Url::parse(url).ok()?;
    (matches!(url.scheme(), "http" | "https") && url.username().is_empty() && url.password().is_none()).then_some(url)
}

/// Why an agent on the host `name` may not open `url`, if it may not. `ports` is how the host's own servers open here.
fn off_limits(url: &str, name: &str, ports: &Opens) -> Option<String> {
    if web::is_loopback(url) {
        return match ports {
            _ if !web::AGENTS_REACH_HOSTS => Some(format!("Only Zoes on Linux opens {name}'s localhost for its agents. Public sites open here.")),
            Opens::Not(why) => Some(why.clone()),
            _ => None,
        };
    }
    web::is_local(url)
        .then(|| format!("{url} is on the network of the user's computer, not {name}'s. For a server on {name}, use its localhost. Public sites also open."))
}

/// Hands the agent on `host` the file at `path` here: a copy in the host's own files, as it can't read this machine's.
/// The one here goes once copied, and stays for the user when it couldn't be.
fn deliver(path: PathBuf, host: Option<&str>) -> Result<PathBuf, String> {
    let Some(host) = host else { return Ok(path) };
    let sent = match hosts::remote::connected(host) {
        Some(client) => client.send_file(&path, "attachments/browser").map_err(|e| e.to_string()),
        None => Err("lost the host".into()),
    };
    match sent {
        Ok(there) => {
            let _ = std::fs::remove_file(&path);
            Ok(there.into())
        }
        Err(e) => Err(format!("Couldn't copy it to the agent's machine ({e}). It is on the user's computer at {}", path.display())),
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
    /// Takes the tabs from the agents of `host`, or this machine's, whose pocketd went away.
    pub(crate) fn disconnect_browser(&mut self, host: Option<&str>, cx: &mut Context<Self>) {
        for b in self.browsers.tabs.values_mut() {
            if b.driver.as_ref().is_some_and(|d| hosts::session::untag(&d.agent).0 == host) {
                b.stop_driver()
            }
        }
        cx.notify();
    }

    /// An agent's page shows its glow and pill only while the agent works: between turns it keeps the tab, idle.
    pub(crate) fn rest_browsers(&self) {
        for b in self.browsers.tabs.values() {
            let (Some(driver), Some(page)) = (&b.driver, &b.page) else { continue };
            // Waiting on the user's permission is still the agent's turn.
            page.rest(self.agents.get(&driver.agent).is_none_or(|a| !matches!(a.status.as_str(), "working" | "needsYou")));
        }
    }

    pub(crate) fn release_closed_browsers(&mut self, cx: &mut Context<Self>) {
        for b in self.browsers.tabs.values_mut() {
            if b.driver.as_ref().is_some_and(|d| self.agents.get(&d.agent).is_none()) {
                b.stop_driver();
                cx.notify();
            }
        }
    }

    fn cancel_browser_request(&mut self, req: &Request, cx: &mut Context<Self>) {
        self.withdraw_private(&req.agent_id, &req.id, cx);
        for driver in self.browsers.tabs.values_mut().filter_map(|b| b.driver.as_mut()) {
            if let Some(stop) = driver.running.as_mut().filter(|r| r.request == req.id).and_then(|r| r.stop.take()) {
                let _ = stop.send(());
            }
        }
    }

    /// The pane showing the calling chat, be it its own tab or one of its owner's opened on it.
    pub(crate) fn caller_pane(&self, agent: &str, cx: &App) -> Option<PaneId> {
        let terminal = &self.agents.get(agent)?.terminal_id;
        self.workspaces
            .read(cx)
            .get(&self.session_tree(cx)?)?
            .shown()
            .into_iter()
            .find_map(|(pane, tab)| matches!(tab, Tab::Term(id) if self.delegated_term(id) == *terminal).then_some(pane))
    }

    pub(crate) fn credential_page(&self, agent: &str) -> Option<(u64, Rc<Surface>)> {
        self.browsers.tabs.iter().find_map(|(&id, b)| {
            let driver = b.driver.as_ref()?;
            if driver.agent != agent
                || driver.capturing()
                || driver.filling
                || !self.browsers.shown.contains(&id)
                || b.asking.is_some()
                || b.page.as_ref().is_some_and(|p| p.taken_over())
            {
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

    /// How to answer `req`: through the pocketd that sent it. `None` once its host is unlinked, with nobody to answer.
    pub(crate) fn browser_reply(&self, req: &Request) -> Option<Reply> {
        Some(self.outbox.of_agent(&req.agent_id)?.browser_reply(req))
    }

    /// `off_limits` for `url` asked by `agent`; this machine's own agents open any.
    fn refused_address(&self, agent: &str, url: &str) -> Option<String> {
        let host = hosts::session::untag(agent).0?;
        let name = self.host_name(host);
        off_limits(url, &name, &opens(Some((host, &name)), self.fleet.hosts.links.online(host), &self.fleet.hosts.previews, web::AGENTS_REACH_HOSTS))
    }

    pub(crate) fn browser_request(&mut self, req: Request, window: &mut Window, cx: &mut Context<Self>) {
        if req.tool == browser::CANCEL {
            return self.cancel_browser_request(&req, cx);
        }
        if req.expired() {
            if let Some(reply) = self.browser_reply(&req) {
                reply.refuse("Browser request expired");
            }
            return;
        }
        if matches!(req.tool.as_str(), "request_secret" | "use_secret") {
            return self.private_request(req, window, cx);
        }
        let Some(reply) = self.browser_reply(&req) else { return };
        let host = hosts::session::untag(&req.agent_id).0.map(str::to_owned);
        if req.tool == "browser_open"
            && let Some(why) = req.args["url"].as_str().and_then(|url| self.refused_address(&req.agent_id, url))
        {
            return reply.refuse(&why);
        }
        let tab = self.browsers.tabs.iter().find_map(|(&id, b)| b.driver.as_ref().filter(|d| d.agent == req.agent_id).map(|_| id));
        let Some(id) = tab else {
            if req.tool != "browser_open" {
                return reply.refuse("Use browser_open first");
            }
            let Some(pane) = self.caller_pane(&req.agent_id, cx) else { return reply.refuse(browser::NOT_SHOWN) };
            if self.overlay.is_some() {
                return reply.refuse("Dismiss the open dialog before opening a browser");
            }
            let Some(url) = req.args["url"].as_str().and_then(web_page) else {
                return reply.refuse("Only HTTP(S) without credentials is supported");
            };
            let place = self.beside_chat(Place::Pane(Some(pane)), cx);
            let Some(tree) = self.place(cx) else { return reply.refuse("Cannot open the browser") };
            let id = self.browsers.open();
            let Some(b) = self.browsers.tabs.get_mut(&id) else { return reply.refuse("Cannot open the browser") };
            b.private = true;
            b.reach = host.filter(|_| web::AGENTS_REACH_HOSTS).map(|host| web::Reach { host });
            b.controlled.set(true);
            self.browse(id, "about:blank".into(), window, cx);
            let Some(b) = self.browsers.tabs.get_mut(&id) else { return reply.refuse("Cannot open the browser") };
            let Some(page) = b.page.clone() else {
                self.browsers.tabs.remove(&id);
                return reply.refuse("The in-app browser isn't available");
            };
            page.reduce_motion(cx.reduce_motion());
            if let Err(e) = page.start_control(url.as_str()) {
                self.browsers.tabs.remove(&id);
                return reply.refuse(&e);
            }
            let weak = Rc::downgrade(&page);
            let (stop, stopped) = oneshot::channel();
            let task = cx.spawn(async move |_, _| reply.finish(page.first_look(), stopped, page.settled()).await);
            b.driver = Some(Driver {
                agent: req.agent_id,
                page: weak,
                recording: None,
                recorded: None,
                filling: false,
                running: Some(Running { request: req.id, stop: Some(stop), _task: task }),
            });
            self.publish_browser(&tree, id, place, cx);
            return;
        };
        let shown = self.browsers.shown.contains(&id);
        let Some(b) = self.browsers.tabs.get_mut(&id) else { return reply.refuse("Browser tab closed") };
        if req.tool == "browser_stop" {
            b.stop_driver();
            cx.notify();
            return reply.send(Ok(json!({"stopped":true})));
        }
        let Some(driver) = b.driver.as_mut() else { return reply.refuse("No browser control") };
        if driver.filling {
            return reply.refuse("Private delivery in progress");
        }
        if req.tool == "browser_record" && req.args["action"] == "stop" {
            let Some(recording) = driver.recording.take() else {
                return match driver.recorded.clone() {
                    Some(clip) => reply.send(Ok(clip)),
                    None => reply.refuse("No recording"),
                };
            };
            let _ = recording.stop.send(());
            cx.notify();
            let task = cx.spawn(async move |this, cx| {
                let (clip, cut) = recording.task.await;
                let result = cx.background_spawn(async move { deliver(clip.finish().await?, host.as_deref()) }).await;
                let result = result.map(|path| match cut {
                    Some(why) => json!({"path":path,"endedEarly":why}),
                    None => json!({"path":path}),
                });
                let _ = this.update(cx, |d, _| {
                    if let Some(driver) = d.browsers.tabs.get_mut(&id).and_then(|b| b.driver.as_mut()) {
                        driver.recorded = result.as_ref().ok().cloned();
                    }
                });
                reply.send(result);
            });
            driver.running = Some(Running { request: req.id, stop: None, _task: task });
            return;
        }
        if !shown {
            return reply.refuse(web::HIDDEN);
        }
        if b.asking.is_some() {
            return reply.refuse(ASKING);
        }
        let Some(page) = b.page.clone() else { return reply.refuse("Page closed") };
        // A request is the agent at work, whatever its status says yet.
        page.rest(false);
        if req.tool == "browser_record" {
            if driver.recording.is_some() {
                return reply.refuse("Recording already started");
            }
            if page.taken_over() {
                return reply.refuse("The user took over the browser. Wait until they hand it back, then take a browser_snapshot.");
            }
            let request = req.id.clone();
            let (stop, stopped) = oneshot::channel();
            let task = cx.spawn(async move |this, cx| {
                let start = async {
                    let clip = cx.background_spawn(async { Clip::start() }).await;
                    this.update(cx, |d, cx| {
                        let mut clip = clip?;
                        let driver = d.browsers.tabs.get_mut(&id).and_then(|b| b.driver.as_mut()).ok_or("Browser control ended")?;
                        if req.expired()
                            || driver.filling
                            || driver.agent != req.agent_id
                            || !driver.page.ptr_eq(&Rc::downgrade(&page))
                            || driver.recording.is_some()
                            || page.taken_over()
                        {
                            return Err("Recording request expired or superseded".into());
                        }
                        let (stop, mut stopped) = oneshot::channel();
                        let weak = driver.page.clone();
                        page.set_recording(true);
                        let task = cx.spawn(async move |this, cx| {
                            // Cleared however the capture ends, a dropped task included.
                            let _recording = RecordingFlag(weak.clone());
                            let start = Instant::now();
                            let mut cut = None;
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
                                    Err(why) => {
                                        cut = Some(why);
                                        break;
                                    }
                                };
                                if !clip.push(frame) {
                                    break;
                                }
                                tick.await;
                            }
                            clip.seal();
                            drop(stopped);
                            let _ = this.update(cx, |_, cx| cx.notify());
                            (clip, cut)
                        });
                        driver.recording = Some(Recording { stop, task });
                        driver.recorded = None;
                        cx.notify();
                        Ok(json!({"recording":true}))
                    })
                    .unwrap_or_else(|_| Err("Browser control ended".into()))
                };
                reply.finish(start, stopped, async {}).await
            });
            driver.running = Some(Running { request, stop: Some(stop), _task: task });
            return;
        }
        if req.tool == "browser_resize" && driver.capturing() {
            return reply.refuse("Stop recording before resizing");
        }
        let reduced = cx.reduce_motion();
        let request = req.id.clone();
        let (stop, stopped) = oneshot::channel();
        let task = cx.spawn(async move |_, cx| {
            let work = async {
                if req.tool == "browser_screenshot" {
                    let data = page.capture_viewport(false).await?;
                    cx.background_spawn(async move { deliver(web::media::save_png(data)?, host.as_deref()) }).await.map(|path| json!({"path":path}))
                } else {
                    page.browser_command_with_motion(&req.tool, &req.args, reduced).await
                }
            };
            reply.finish(work, stopped, page.settled()).await
        });
        driver.running = Some(Running { request, stop: Some(stop), _task: task });
    }
}

#[cfg(test)]
mod tests {
    use super::{deliver, off_limits, web_page};
    use crate::side_panel::ports::Opens;

    #[test]
    fn a_hosts_agent_opens_its_own_localhost_and_public_sites_but_not_this_network() {
        let here = Opens::Host(web::Reach { host: "devbox".into() });
        let refused = |url: &str| off_limits(url, "Devbox", &here);
        assert_eq!(refused("https://zoes.dev"), None);
        for url in ["http://192.168.0.1", "http://0.0.0.0:3000", "http://router/", "http://nas.local"] {
            assert!(refused(url).is_some_and(|why| why.contains("Devbox")), "{url}");
        }
        assert_eq!(refused("http://localhost:3000").is_none(), web::AGENTS_REACH_HOSTS);
        assert!(off_limits("http://localhost:3000", "Devbox", &Opens::Not("Devbox is offline".into())).is_some());
        assert_eq!(off_limits("https://zoes.dev", "Devbox", &Opens::Not("Devbox is offline".into())), None);
    }

    #[test]
    fn a_file_that_cannot_reach_the_agents_host_stays_and_is_named() {
        let file = std::env::temp_dir().join(format!("zoes-deliver-{}", std::process::id()));
        std::fs::write(&file, "png").unwrap();
        assert_eq!(deliver(file.clone(), None), Ok(file.clone()));
        let why = deliver(file.clone(), Some("nowhere")).unwrap_err();
        assert!(why.contains(&*file.to_string_lossy()) && file.exists(), "{why}");
        std::fs::remove_file(file).unwrap();
    }

    #[test]
    fn an_agent_goes_along_only_to_web_pages_without_credentials() {
        assert!(web_page("http://localhost:3000").is_some() && web_page("https://zoes.dev").is_some());
        for url in ["file:///tmp/a", "about:blank", "https://me:secret@example.org", "zoes.dev"] {
            assert!(web_page(url).is_none(), "{url}");
        }
    }
}
