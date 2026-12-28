//! The chip of a session on a shared machine, in the machine's place, and its menu: what the machine is, and who else is
//! on it.

use super::{ChatBoxEvent, ComposerState};
use crate::composer::Menu;
use crate::desktop::Desktop;
use crate::desktop::chrome::state;
use crate::sandbox::kind::{glyph, price, size_label, trait_of};
use crate::sandbox::{Act, asked, seats};
use crate::status::{self, Status};
use agents::Summary;
use agents::hosts::Link;
use agents::sandbox::{Machine, Sandbox, State as Stage};
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use i18n::{t, tf};
use theme::*;

/// The tallest the list of other sessions gets; the half row says there are more.
const BESIDE_H: f32 = 6.5 * ui::MENU_ROW_H;
/// What the rest of the menu and the margins round it take.
const AROUND_BESIDE: f32 = 200.;

pub(crate) struct SandboxChip {
    agent: String,
    name: String,
    /// What the menu says of the machine, each fact by its name.
    facts: Vec<(&'static str, String)>,
    /// None while pocketd hasn't said how full it is.
    machine: Option<Machine>,
    paused: bool,
    /// The other sessions on the machine.
    beside: Vec<Beside>,
    /// None on an agent that only works beside the session.
    close: Option<Act>,
}

struct Beside {
    title: String,
    branch: Option<String>,
    state: Option<ui::State>,
    show: Act,
}

impl Beside {
    fn new(s: &Sandbox, agent: Option<&Summary>) -> Self {
        let starting = if s.state == Stage::Failed { ui::State::Failed } else { ui::State::Working };
        Self {
            title: agent.map_or_else(|| asked(s), status::title),
            branch: s.branch.clone(),
            state: agent.map_or(Some(starting), |a| Status::of(a).map(|s| state(s, 0, 0))),
            show: agent.map_or_else(|| Act::Page(s.request.clone()), |a| Act::Show(a.id.clone())),
        }
    }

    /// Its branch, when another of `all` has the same title.
    fn told_apart_by(&self, all: &[Beside]) -> Option<&str> {
        self.branch.as_deref().filter(|_| all.iter().filter(|o| o.title == self.title).count() > 1)
    }
}

impl Desktop {
    pub(super) fn chat_sandbox_chip(&self, agent: &Summary) -> Option<SandboxChip> {
        let s = self.sandbox_of(&agent.id)?;
        let host = s.host.as_deref()?;
        let state = &self.fleet.sandboxes.state;
        let name = s.machine.clone().unwrap_or_else(|| self.host_name(host));
        let free = state.account.as_ref().is_some_and(|a| a.free);
        let beside = state.beside(s).map(|o| Beside::new(o, o.agent.as_deref().and_then(|a| self.agents.get(a)))).collect();
        let machine = state.machines.named(&name).cloned();
        let runs = machine.as_ref().and_then(|m| trait_of(m, state.account.as_ref())).map(|t| ("Type", t));
        let facts = runs.into_iter().chain([("Size", size_label(s.vcpus, s.mem_mib))]).chain((!free).then(|| ("Price while it runs", price(s.hourly))));
        Some(SandboxChip {
            agent: agent.id.clone(),
            facts: facts.collect(),
            machine,
            name,
            paused: self.fleet.hosts.links.get(host) == Some(&Link::Asleep),
            beside,
            close: (s.agent.as_deref() == Some(agent.id.as_str())).then(|| Act::Close(s.request.clone())),
        })
    }
}

fn fact(name: &'static str, value: impl IntoElement) -> Div {
    div()
        .h(px(26.))
        .px(px(10.))
        .flex()
        .flex_none()
        .items_center()
        .justify_between()
        .text_size(px(12.5))
        .child(div().text_color(TEXT_3).child(t(name)))
        .child(div().text_color(TEXT).child(value))
}

impl ComposerState {
    pub(super) fn sandbox_chip(&self, chip: &SandboxChip, window: &Window, cx: &mut Context<Self>) -> Div {
        let open = self.menu_open(&chip.agent, Menu::Host);
        let agent = chip.agent.clone();
        let glyph = icon(if chip.paused { "moon" } else { chip.machine.as_ref().map_or("cloud", |m| glyph(m.kind())) }, 14., TEXT_3);
        let trigger = ui::popover_trigger(
            ui::menu_chip("chat-sandbox", open).pr(px(10.)).when(!open, |d| d.bg(transparent_black())).child(glyph).child(chip.name.clone()),
            open,
            cx.listener(move |this, _: &MouseDownEvent, window, cx| {
                this.take_input(&agent, window, cx);
                this.draft.toggle(Menu::Host);
                cx.notify();
            }),
        );
        let menu = open.then(|| self.sandbox_menu(chip, window, cx));
        div().relative().flex_none().child(trigger).children(menu)
    }

    fn sandbox_menu(&self, chip: &SandboxChip, window: &Window, cx: &mut Context<Self>) -> Div {
        let mut rows = vec![ui::menu_label(&tf("{} on Instabox", &[&chip.name])).into_any_element()];
        rows.extend(chip.facts.iter().map(|(name, value)| fact(name, value.clone()).into_any_element()));
        if let Some(m) = &chip.machine {
            let count =
                div().flex().items_center().gap(px(8.)).children(seats::seats(m, false)).child(tf("{} of {}", &[&m.working.to_string(), &m.seats.to_string()]));
            rows.push(fact("Agents working", count).into_any_element());
        }
        if !chip.beside.is_empty() {
            let sessions = chip.beside.iter().enumerate().map(|(i, b)| {
                let (show, title) = (b.show.clone(), b.title.clone());
                let branch = b.told_apart_by(&chip.beside).map(str::to_string);
                ui::menu_pick(("sandbox-beside", i), icon("conversation", 14., TEXT_3), &b.title, false)
                    .children(branch.map(|b| div().max_w(px(110.)).flex_none().truncate().text_size(px(11.5)).text_color(TEXT_3).child(b)))
                    .children(ui::status_mark(("sandbox-beside-mark", i), b.state, cx.reduce_motion()).map(|m| div().flex_none().child(m)))
                    .tooltip(move |window, cx| Tooltip::new(title.clone()).build(window, cx))
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        this.close_menu(cx);
                        cx.emit(ChatBoxEvent::Sandbox(show.clone()));
                    }))
            });
            let height = px(BESIDE_H).min(window.viewport_size().height - px(AROUND_BESIDE));
            let list = div().id("sandbox-beside-list").flex().flex_col().flex_none().max_h(height).overflow_y_scroll().children(sessions);
            rows.extend([ui::menu_divider().into_any_element(), ui::menu_label(&tf("Also on {}", &[&chip.name])).into_any_element(), list.into_any_element()]);
        }
        if let Some(close) = chip.close.clone() {
            let row = ui::danger_row("sandbox-close", "trash", t("Close session\u{2026}")).on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                this.close_menu(cx);
                cx.emit(ChatBoxEvent::Sandbox(close.clone()));
            }));
            rows.extend([ui::menu_divider().into_any_element(), row.into_any_element()]);
        }
        self.move_popover(rows, cx)
    }
}

#[cfg(test)]
mod tests {
    use super::{Act, Beside, Stage};
    use agents::Summary;
    use agents::sandbox::Sandbox;

    fn on(request: &str, branch: &str, state: Stage) -> Sandbox {
        Sandbox { request: request.into(), branch: Some(branch.into()), prompt: Some("Fix login\nand the rest".into()), state, ..Sandbox::default() }
    }

    #[test]
    fn a_session_with_no_agent_yet_is_listed_and_opens_its_own_page() {
        let (starting, failed) = (Beside::new(&on("r1", "fix", Stage::Starting), None), Beside::new(&on("r1", "fix", Stage::Failed), None));
        assert!(matches!(starting.state, Some(ui::State::Working)) && matches!(failed.state, Some(ui::State::Failed)));
        assert_eq!((starting.title.as_str(), starting.show), ("Fix login", Act::Page("r1".into())));
        let agent = Summary { id: "h/a1".into(), title: "Login".into(), ..Summary::default() };
        let started = Beside::new(&on("r1", "fix", Stage::Started), Some(&agent));
        assert_eq!((started.title.as_str(), started.show), ("Login", Act::Show("h/a1".into())));
    }

    #[test]
    fn only_sessions_with_the_same_title_show_their_branches() {
        let titled = |title: &str, branch: &str| {
            let agent = Summary { title: title.into(), ..Summary::default() };
            Beside::new(&on("r", branch, Stage::Started), Some(&agent))
        };
        let all = [titled("Fix login", "a"), titled("Dark mode", "b"), titled("Fix login", "c")];
        assert_eq!(all.each_ref().map(|b| b.told_apart_by(&all)), [Some("a"), None, Some("c")]);
    }
}
