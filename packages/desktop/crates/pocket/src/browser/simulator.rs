use crate::add_to_chat::default_target;
use crate::chat::Route;
use crate::desktop::Desktop;
use crate::desktop::chrome::Screen;
use agents::sim::Shown;
use gpui_kit::*;
use std::path::PathBuf;
use workspace::{Place, Tab, tree::PaneId};

const XCODE: &str = "macappstore://apps.apple.com/app/xcode/id497799835";

/// What the devices' page asks of the app.
#[derive(Debug, PartialEq)]
enum Post {
    Shot(PathBuf),
    Ask(String),
    AppStore,
}

fn post(body: &str) -> Option<Post> {
    let v: serde_json::Value = serde_json::from_str(body).ok()?;
    let field = |k: &str| v.get(k).and_then(|f| f.as_str()).filter(|f| !f.is_empty()).map(str::to_string);
    match v.get("kind")?.as_str()? {
        "sim.shot" => field("path").map(|p| Post::Shot(p.into())),
        "sim.ask" => field("text").map(Post::Ask),
        "sim.appstore" => Some(Post::AppStore),
        _ => None,
    }
}

/// The page, on `shown` when an agent opened a device. The page reads it from the hash, so one already up changes device without loading again.
fn page_url(url: &str, dark: bool, shown: Option<&Shown>) -> String {
    let page = format!("{url}?theme={}", if dark { "dark" } else { "light" });
    match shown {
        Some(s) => {
            format!("{page}#{}", url::form_urlencoded::Serializer::new(String::new()).append_pair("host", &s.host).append_pair("device", &s.udid).finish())
        }
        None => page,
    }
}

/// Where a new Devices tab goes.
#[derive(Debug, PartialEq)]
enum Spot {
    /// Shown at a place, as any tab the user opens is.
    Shown(Place),
    /// In this pane behind the tab it shows.
    Behind(PaneId),
}

/// Where an agent's device opens its tab, `place` being where the chat's pane `chat` opens what its + menu picks: there, but in the chat's own pane it would cover the chat, so it waits behind it.
fn device_spot(chat: PaneId, place: Place) -> Spot {
    match place {
        Place::Pane(Some(pane)) if pane == chat => Spot::Behind(chat),
        place => Spot::Shown(place),
    }
}

/// Whether the devices' page loading in `tab` takes the keys: not in the tab an agent's device goes to, which the user didn't ask for.
fn takes_keys(tab: u64, agents: Option<u64>) -> bool {
    agents != Some(tab)
}

/// Whether a post from a page now at `at` speaks for the devices: any page may post, so only pocketd's own counts.
fn trusted(at: Option<&str>, home: Option<&str>) -> bool {
    matches!((at, home), (Some(at), Some(home)) if at.starts_with(home))
}

impl Desktop {
    /// The Devices tab: shown where it is, else opened at `place`.
    pub(crate) fn open_simulator(&mut self, place: Place, window: &mut Window, cx: &mut Context<Self>) {
        if !self.agents.sim_offered() {
            self.fail("This machine's Zoes can't show devices yet. Update Zoes and try again.", cx);
            return cx.notify();
        }
        let Some(tree) = self.place(cx) else { return };
        // Asked again each time: pocketd's token changes when it restarts, which leaves an open tab on a dead page.
        self.outbox.local.sim_open();
        if let Some((_, pane, i)) = self.sim_tab(&tree, cx) {
            self.select_tab(pane, i, window, cx);
            return;
        }
        self.new_sim_tab(&tree, Spot::Shown(place), cx);
        self.screen = Screen::Sessions;
        self.new_form.update(cx, |f, cx| f.set_shown(false, cx));
        self.save_soon(cx);
        cx.notify();
    }

    /// The Devices tab of `tree`'s workspace, and where it is.
    fn sim_tab(&mut self, tree: &str, cx: &mut Context<Self>) -> Option<(u64, PaneId, usize)> {
        let sims: Vec<u64> = self.browsers.tabs.iter().filter(|(_, b)| b.sim).map(|(id, _)| *id).collect();
        let mut tab = 0;
        let (pane, i) = self.workspace(tree, cx, |w| {
            w.tree.find(|t| match t {
                Tab::Web(id) if sims.contains(id) => {
                    tab = *id;
                    true
                }
                _ => false,
            })
        })?;
        Some((tab, pane, i))
    }

    fn new_sim_tab(&mut self, tree: &str, spot: Spot, cx: &mut Context<Self>) -> u64 {
        let id = self.browsers.open();
        if let Some(b) = self.browsers.tabs.get_mut(&id) {
            (b.sim, b.loading) = (true, true);
        }
        self.workspace(tree, cx, |w| match spot {
            Spot::Shown(place) => w.open_web(id, place),
            Spot::Behind(pane) => _ = w.tree.push(pane, Tab::Web(id)),
        });
        id
    }

    /// Shows the device an agent opened beside its chat, if that chat is on screen. The keys stay where the user has them.
    pub(crate) fn show_device(&mut self, shown: Shown, cx: &mut Context<Self>) {
        let Some(chat) = self.caller_pane(&shown.agent, cx).filter(|_| self.agents.sim_offered()) else { return };
        let Some(tree) = self.place(cx) else { return };
        let focused = self.focused_pane(cx);
        let id = match self.sim_tab(&tree, cx) {
            Some((id, pane, i)) => {
                // In the chat's own pane it would cover the chat.
                if pane != chat {
                    self.workspace(&tree, cx, |w| w.tree.select(pane, i));
                }
                id
            }
            None => {
                let place = self.beside_chat(Place::Pane(Some(chat)), cx);
                self.new_sim_tab(&tree, device_spot(chat, place), cx)
            }
        };
        self.workspace(&tree, cx, |w| w.tree.focus(focused));
        self.browsers.sim_next = Some((id, shown));
        self.outbox.local.sim_open();
        self.save_soon(cx);
        cx.notify();
    }

    /// pocketd's answer to `sim.open`: the Devices tabs not on that page yet load it, and the one an agent's device goes to shows it.
    pub(crate) fn sim_opened(&mut self, url: Result<String, String>, window: &mut Window, cx: &mut Context<Self>) {
        match url {
            Ok(url) => {
                self.browsers.sim_url = Some(url.clone());
                let next = self.browsers.sim_next.take();
                let on_it = |b: &super::Browser| trusted(b.page.as_ref().and_then(|p| p.url()).as_deref(), Some(&url));
                if let Some((id, shown)) = &next
                    && let Some(page) = self.browsers.tabs.get(id).filter(|b| on_it(b)).and_then(|b| b.page.as_ref())
                {
                    page.load(&page_url(&url, theme::is_dark(), Some(shown)));
                }
                let waiting: Vec<u64> = self.browsers.tabs.iter().filter(|(_, b)| b.sim && !on_it(b)).map(|(id, _)| *id).collect();
                let agents = next.as_ref().map(|(tab, _)| *tab);
                for id in waiting {
                    let shown = next.as_ref().filter(|(tab, _)| *tab == id).map(|(_, shown)| shown);
                    self.load_tab(id, page_url(&url, theme::is_dark(), shown), takes_keys(id, agents), window, cx);
                }
            }
            Err(reason) => self.fail(format!("Couldn't open the devices: {reason}"), cx),
        }
        cx.notify();
    }

    pub(super) fn on_sim_post(&mut self, id: u64, body: &str, cx: &mut Context<Self>) {
        let Some(b) = self.browsers.tabs.get(&id).filter(|b| b.sim) else { return };
        let at = b.page.as_ref().and_then(|p| p.url());
        if !trusted(at.as_deref(), self.browsers.sim_url.as_deref()) {
            return;
        }
        match post(body) {
            Some(Post::Shot(path)) => self.sim_to_chat(Ask::Attach(path), cx),
            Some(Post::Ask(text)) => self.sim_to_chat(Ask::Prompt(text), cx),
            Some(Post::AppStore) => cx.open_url(XCODE),
            None => {}
        }
    }

    /// Hands the page's ask to the chat a quote would go to; a TUI agent has it pasted.
    fn sim_to_chat(&mut self, ask: Ask, cx: &mut Context<Self>) {
        if self.agents.observe_only() {
            return;
        }
        let choices = self.chat_choices(cx);
        let target = self.chat_target(&choices, cx).or_else(|| default_target(None, self.session(), &choices));
        let Some((agent, terminal, provider)) = target.and_then(|t| self.agents.get(&t).map(|a| (t.clone(), a.terminal_id.clone(), a.provider.clone()))) else {
            self.fail("No agent here to send it to. Start a session first.", cx);
            return cx.notify();
        };
        match (self.route(&terminal, cx), ask) {
            (Route::Chat, Ask::Attach(path)) => self.chat_draft_edit(&agent, cx, |d| d.drop_files(&[path])),
            (Route::Chat, Ask::Prompt(text)) => self.chat_command(&agent, chat::Command::Send(text), cx),
            (Route::Paste, Ask::Attach(path)) => self.send_input(&terminal, &term::paste_bytes(&path.to_string_lossy(), true), cx),
            (Route::Paste, Ask::Prompt(text)) => {
                self.send_input(&terminal, &term::paste_bytes(&text, true), cx);
                cx.spawn(async move |this, cx| {
                    cx.background_executor().timer(crate::add_to_chat::SEND_AFTER).await;
                    this.update(cx, |d, cx| d.send_input(&terminal, b"\r", cx))
                })
                .detach();
            }
            (Route::Blocked, _) => {
                self.fail("This agent can't take pasted text right now.", cx);
                return cx.notify();
            }
        }
        self.flash_added(provider, cx);
        cx.notify();
    }
}

enum Ask {
    Attach(PathBuf),
    Prompt(String),
}

#[cfg(test)]
mod tests {
    use super::{Post, Shown, Spot, device_spot, page_url, post, takes_keys, trusted};
    use workspace::Place;
    use workspace::tree::Edge;

    #[test]
    fn the_page_follows_the_apps_appearance() {
        assert_eq!(page_url("http://127.0.0.1:7777/sim/t/", true, None), "http://127.0.0.1:7777/sim/t/?theme=dark");
        assert_eq!(page_url("http://127.0.0.1:7777/sim/t/", false, None), "http://127.0.0.1:7777/sim/t/?theme=light");
    }

    #[test]
    fn an_agents_device_is_named_in_the_hash() {
        let shown = Shown { agent: "a1".into(), host: "mac mini".into(), udid: "avd:Pixel&9".into() };
        assert_eq!(page_url("http://h/sim/t/", true, Some(&shown)), "http://h/sim/t/?theme=dark#host=mac+mini&device=avd%3APixel%269");
    }

    #[test]
    fn only_pocketds_own_page_speaks_for_the_devices() {
        let home = Some("http://127.0.0.1:7777/sim/t/");
        assert!(trusted(Some("http://127.0.0.1:7777/sim/t/?theme=dark"), home));
        assert!(!trusted(Some("https://example.com/"), home));
        assert!(!trusted(None, home));
        assert!(!trusted(Some("http://127.0.0.1:7777/sim/t/"), None));
    }

    #[test]
    fn an_agents_device_opens_beside_its_chat_and_never_over_it() {
        assert_eq!(device_spot(1, Place::Pane(Some(2))), Spot::Shown(Place::Pane(Some(2))));
        assert_eq!(device_spot(1, Place::Split(1, Edge::Right)), Spot::Shown(Place::Split(1, Edge::Right)));
        assert_eq!(device_spot(1, Place::Pane(Some(1))), Spot::Behind(1), "with no room beside the chat, the tab waits behind it");
    }

    #[test]
    fn a_page_loading_an_agents_device_leaves_the_keys_where_they_are() {
        assert!(!takes_keys(3, Some(3)));
        assert!(takes_keys(3, None), "the user opened it");
        assert!(takes_keys(4, Some(3)), "another Devices tab, not the agent's");
    }

    #[test]
    fn a_post_reads_as_what_it_asks() {
        assert_eq!(post(r#"{"kind":"sim.shot","path":"/tmp/a.png"}"#), Some(Post::Shot("/tmp/a.png".into())));
        assert_eq!(post(r#"{"kind":"sim.ask","text":""}"#), None);
        assert_eq!(post(r#"{"kind":"other"}"#), None);
    }
}
