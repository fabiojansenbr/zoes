use crate::desktop::Desktop;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::path::Path;
use std::sync::Arc;
use store::Store;
use telemetry::{Choice, Event, Keys, Telemetry};
use theme::*;
use ui::Variant;

const BODY: &str = "Both start on, and nothing is sent until you press Done. They help us fix problems and improve Zoes faster. Zoes never sends what you type, your code, or anything from your terminals.";

struct Row {
    title: &'static str,
    why: &'static str,
    sends: &'static [&'static str],
}

const ROWS: [Row; 2] = [
    Row {
        title: "Crash reports",
        why: "If Zoes crashes, it sends us a short note about what broke, so we can fix it.",
        sends: &[
            "Which part of Zoes broke",
            concat!("Your Zoes and ", channel::os_name!(), " version"),
            concat!("A random code for ", channel::this_machine!(lower), ", so we can tell repeat crashes apart. It isn't linked to you."),
        ],
    },
    Row {
        title: "Usage statistics",
        why: "Zoes counts which features you use, so we know what to improve first.",
        sends: &[
            "Things like \"opened Zoes\" or \"started a session\"",
            "Which agent a session runs, and how many are open",
            concat!("Your Zoes and ", channel::os_name!(), " version, and the same random code"),
        ],
    },
];

/// One per process: the panic hook holds the same `Telemetry`.
pub(crate) struct Reports(pub(crate) Arc<Telemetry>);

impl Global for Reports {}

static TELL_POCKETD: std::sync::Mutex<()> = std::sync::Mutex::new(());

pub(crate) fn choice(store: &Store) -> Choice {
    Choice { crashes: store.privacy.crashes, usage: store.privacy.usage }
}

/// Runs before the window opens, so a panic from then on is caught.
pub(crate) fn start(store: &mut Store, home: &Path) -> Arc<Telemetry> {
    if store.privacy.install.is_empty() {
        store.privacy.install = telemetry::new_install_id();
    }
    let reports = Arc::new(Telemetry::new(home, store.privacy.install.clone(), choice(store), Keys::built()));
    reports.install_panic_hook();
    let first = reports.clone();
    std::thread::spawn(move || {
        first.send_pending_crashes();
        first.track(Event::AppOpened);
    });
    reports
}

/// Only a provider id this build knows, so nothing typed can travel in it.
pub(crate) fn agent_of(spec: &serde_json::Value) -> String {
    let provider = spec["provider"].as_str().unwrap_or_default();
    if !provider.is_empty() && ::agents::providers::IDS.contains(&provider) { provider.to_string() } else { "other".to_string() }
}

pub(crate) enum ConsentEvent {
    Done(Choice),
}

pub(crate) struct Consent {
    choice: Choice,
    open: [bool; 2],
}

impl EventEmitter<ConsentEvent> for Consent {}

impl Consent {
    fn new() -> Self {
        Self { choice: Choice { crashes: true, usage: true }, open: [false; 2] }
    }

    fn on(&mut self, i: usize) -> &mut bool {
        if i == 0 { &mut self.choice.crashes } else { &mut self.choice.usage }
    }

    fn row(&mut self, i: usize, cx: &mut Context<Self>) -> Div {
        let row = &ROWS[i];
        let on = *self.on(i);
        let open = self.open[i];
        let more = div()
            .id(("consent-more", i))
            .mt(px(6.))
            .flex()
            .items_center()
            .gap(px(4.))
            .text_size(px(12.))
            .text_color(TEXT_3)
            .cursor_pointer()
            .hover(|d| d.text_color(TEXT))
            .child(icon(if open { "chevron-down" } else { "chevron-right" }, 10., TEXT_3))
            .child("What does this send?")
            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                this.open[i] = !this.open[i];
                cx.notify();
            }));
        let switch = div().id(("consent-switch", i)).cursor_pointer().child(ui::toggle(("consent-toggle", i), on)).on_click(cx.listener(
            move |this, _: &ClickEvent, _, cx| {
                let on = this.on(i);
                *on = !*on;
                cx.notify();
            },
        ));
        let sends = row.sends.iter().map(|s| {
            div()
                .flex()
                .items_start()
                .gap(px(8.))
                .text_size(px(12.5))
                .line_height(px(18.))
                .text_color(TEXT_2)
                .child(div().mt(px(3.)).child(ui::seal(13.)))
                .child(div().flex_1().min_w_0().child(*s))
        });
        div()
            .px(px(14.))
            .py(px(12.))
            .when(i > 0, |d| d.border_t_1().border_color(SEPARATOR))
            .child(
                div()
                    .flex()
                    .items_start()
                    .gap(px(14.))
                    .child(
                        div()
                            .flex_1()
                            .min_w_0()
                            .child(div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(row.title))
                            .child(div().mt(px(2.)).text_size(px(12.5)).line_height(px(18.)).text_color(TEXT_2).child(row.why))
                            .child(more),
                    )
                    .child(switch),
            )
            .when(open, |d| d.child(div().pt(px(10.)).flex().flex_col().gap(px(6.)).children(sends)))
    }
}

impl Render for Consent {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let done = ui::button("consent-done", Variant::Primary, None, "Done")
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| cx.emit(ConsentEvent::Done(this.choice))));
        let tile = div().size(px(40.)).flex().items_center().justify_center().rounded(px(10.)).bg(SURFACE).border_1().border_color(SEPARATOR).child(icon(
            "shield-keyhole",
            20.,
            TEXT,
        ));
        let card = ui::sheet(div().w(px(440.)).p(px(24.)).flex().flex_col().gap(px(16.)))
            .rounded(px(R_DIALOG))
            .occlude()
            .child(tile)
            .child(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(6.))
                    .child(div().text_size(px(17.)).line_height(px(22.)).font_weight(FontWeight::BOLD).text_color(TEXT).child("Help improve Zoes?"))
                    .child(div().text_size(px(13.)).line_height(px(19.)).text_color(TEXT_2).child(BODY)),
            )
            .child(div().rounded(px(12.)).bg(SURFACE).border_1().border_color(SEPARATOR).child(self.row(0, cx)).child(self.row(1, cx)))
            .child(div().text_size(px(12.)).text_color(TEXT_3).child("You can change this any time in Settings → Privacy."))
            .child(div().flex().justify_end().child(done));
        // Closing it any other way answers no to both.
        let backdrop = ui::scrim("consent-backdrop").on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(ConsentEvent::Done(Choice::default()))));
        div().absolute().inset_0().child(backdrop).child(div().absolute().inset_0().flex().items_center().justify_center().child(card))
    }
}

impl Desktop {
    pub(crate) fn ask_privacy(store: &Store, window: &mut Window, cx: &mut Context<Self>) -> Option<(Entity<Consent>, Subscription)> {
        if store.privacy.asked {
            return None;
        }
        let consent = cx.new(|_| Consent::new());
        let sub = cx.subscribe_in(&consent, window, |this, _, ev: &ConsentEvent, _, cx| match ev {
            ConsentEvent::Done(choice) => this.answer_privacy(*choice, cx),
        });
        Some((consent, sub))
    }

    pub(crate) fn consent_view(&self) -> Option<AnyElement> {
        self.first_run.consent.clone().map(|c| c.into_any_element())
    }

    pub(crate) fn dismiss_consent(&mut self, cx: &mut Context<Self>) -> bool {
        if self.first_run.consent.is_none() || self.first_run.welcome.is_some() {
            return false;
        }
        self.answer_privacy(Choice::default(), cx);
        true
    }

    fn answer_privacy(&mut self, choice: Choice, cx: &mut Context<Self>) {
        self.first_run.consent = None;
        (self.store.privacy.crashes, self.store.privacy.usage, self.store.privacy.asked) = (choice.crashes, choice.usage, true);
        self.apply_privacy(cx);
        self.save_soon(cx);
        cx.notify();
    }

    /// Only this Mac's pocketd is told, so a host's pocketd never sends crashes.
    pub(crate) fn apply_privacy(&mut self, cx: &mut Context<Self>) {
        let Some(reports) = cx.try_global::<Reports>().map(|r| r.0.clone()) else { return };
        reports.set(choice(&self.store));
        if self.capturing {
            return;
        }
        // Quietly: a pocketd older than this build refuses the key until it updates, and this runs again each launch.
        cx.background_executor()
            .spawn(async move {
                // Sends run one at a time and each reads the choice once it holds the lock, so a quick on then off can't
                // leave pocketd on.
                let _turn = TELL_POCKETD.lock();
                daemon::request(&serde_json::json!({"op": "config-set", "key": "telemetry.crashes", "text": reports.crashes().to_string()}))
            })
            .detach();
    }

    pub(crate) fn track(&self, event: Event, cx: &mut Context<Self>) {
        if !self.store.privacy.usage {
            return;
        }
        let Some(reports) = cx.try_global::<Reports>().map(|r| r.0.clone()) else { return };
        cx.background_executor().spawn(async move { reports.track(event) }).detach();
    }

    pub(crate) fn track_session(&self, agent: String, cx: &mut Context<Self>) {
        let event = Event::SessionStarted { agent, sessions_open: self.agents.list.len() + 1 };
        self.track(event, cx);
    }
}

#[cfg(test)]
mod tests {
    use super::{Choice, Consent, Store, agent_of, start};
    use serde_json::json;

    #[test]
    fn a_session_names_only_an_agent_this_build_knows() {
        assert_eq!(agent_of(&json!({"provider": "claude"})), "claude");
        assert_eq!(agent_of(&json!({"provider": "/Users/me/bin/my-agent --token x"})), "other");
        assert_eq!(agent_of(&json!({})), "other");
    }

    #[test]
    fn the_question_starts_with_both_on() {
        assert_eq!(Consent::new().choice, Choice { crashes: true, usage: true });
    }

    #[test]
    fn start_gives_this_mac_an_install_id_once() {
        let home = std::env::temp_dir().join(format!("zoes-privacy-{}", telemetry::new_install_id()));
        let mut store = Store::default();
        let first = start(&mut store, &home);
        let id = store.privacy.install.clone();
        assert_eq!(id.len(), 32);
        drop(first);
        start(&mut store, &home);
        assert_eq!(store.privacy.install, id);
    }
}
