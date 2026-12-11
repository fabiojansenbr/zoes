use crate::add_to_chat::default_target;
use crate::chat::Route;
use crate::desktop::Desktop;
use crate::desktop::chrome::Screen;
use gpui_kit::*;
use std::path::PathBuf;
use workspace::{Place, Tab};

const XCODE: &str = "macappstore://apps.apple.com/app/xcode/id497799835";

/// What the Simulator's page asks of the app.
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

fn page_url(url: &str, dark: bool) -> String {
    format!("{url}?theme={}", if dark { "dark" } else { "light" })
}

/// Whether a post from a page now at `at` speaks for the Simulator: any page may post, so only pocketd's own counts.
fn trusted(at: Option<&str>, home: Option<&str>) -> bool {
    matches!((at, home), (Some(at), Some(home)) if at.starts_with(home))
}

impl Desktop {
    /// The Simulator's tab: shown where it is, else opened at `place`.
    pub(crate) fn open_simulator(&mut self, place: Place, window: &mut Window, cx: &mut Context<Self>) {
        if !self.agents.sim_offered() {
            self.fail("This Mac's Zoes can't show the Simulator yet. Update Zoes and try again.", cx);
            return cx.notify();
        }
        let Some(tree) = self.place(cx) else { return };
        let sims: Vec<u64> = self.browsers.tabs.iter().filter(|(_, b)| b.sim).map(|(id, _)| *id).collect();
        // Asked again each time: pocketd's token changes when it restarts, which leaves an open tab on a dead page.
        self.outbox.local.sim_open();
        if let Some((pane, i)) = self.workspace(&tree, cx, |w| w.tree.find(|t| matches!(t, Tab::Web(id) if sims.contains(id)))) {
            self.select_tab(pane, i, window, cx);
            return;
        }
        let id = self.browsers.open();
        if let Some(b) = self.browsers.tabs.get_mut(&id) {
            (b.sim, b.loading) = (true, true);
        }
        self.workspace(&tree, cx, |w| w.open_web(id, place));
        self.screen = Screen::Sessions;
        self.new_form.update(cx, |f, cx| f.set_shown(false, cx));
        self.save_soon(cx);
        cx.notify();
    }

    /// pocketd's answer to `sim.open`: the Simulator's tabs not on that page yet load it.
    pub(crate) fn sim_opened(&mut self, url: Result<String, String>, window: &mut Window, cx: &mut Context<Self>) {
        match url {
            Ok(url) => {
                self.browsers.sim_url = Some(url.clone());
                let waiting: Vec<u64> = self
                    .browsers
                    .tabs
                    .iter()
                    .filter(|(_, b)| b.sim && !trusted(b.page.as_ref().and_then(|p| p.url()).as_deref(), Some(&url)))
                    .map(|(id, _)| *id)
                    .collect();
                for id in waiting {
                    self.browse(id, page_url(&url, theme::is_dark()), window, cx);
                }
            }
            Err(reason) => self.fail(format!("Couldn't open the Simulator: {reason}"), cx),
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
    use super::{Post, page_url, post, trusted};

    #[test]
    fn the_page_follows_the_apps_appearance() {
        assert_eq!(page_url("http://127.0.0.1:7777/sim/t/", true), "http://127.0.0.1:7777/sim/t/?theme=dark");
        assert_eq!(page_url("http://127.0.0.1:7777/sim/t/", false), "http://127.0.0.1:7777/sim/t/?theme=light");
    }

    #[test]
    fn only_pocketds_own_page_speaks_for_the_simulator() {
        let home = Some("http://127.0.0.1:7777/sim/t/");
        assert!(trusted(Some("http://127.0.0.1:7777/sim/t/?theme=dark"), home));
        assert!(!trusted(Some("https://example.com/"), home));
        assert!(!trusted(None, home));
        assert!(!trusted(Some("http://127.0.0.1:7777/sim/t/"), None));
    }

    #[test]
    fn a_post_reads_as_what_it_asks() {
        assert_eq!(post(r#"{"kind":"sim.shot","path":"/tmp/a.png"}"#), Some(Post::Shot("/tmp/a.png".into())));
        assert_eq!(post(r#"{"kind":"sim.ask","text":""}"#), None);
        assert_eq!(post(r#"{"kind":"other"}"#), None);
    }
}
