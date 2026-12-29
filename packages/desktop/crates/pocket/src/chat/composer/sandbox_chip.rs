//! The chip of a session on a shared machine, in the machine's place, and its menu: what the machine is, and closing
//! the session.

use super::{ChatBoxEvent, ComposerState};
use crate::composer::{Menu, well};
use crate::desktop::Desktop;
use crate::sandbox::kind::{glyph, price, size_label, trait_of};
use crate::sandbox::power::Power;
use crate::sandbox::{Act, seats};
use agents::Summary;
use agents::sandbox::Machine;
use gpui_kit::*;
use i18n::{t, tf};
use theme::*;

pub(crate) struct SandboxChip {
    agent: String,
    pub(super) power: Power,
    /// What the menu says of the machine, each fact by its name.
    facts: Vec<(&'static str, String)>,
    /// None while pocketd hasn't said how full it is.
    machine: Option<Machine>,
    /// None on an agent that only works beside the session.
    close: Option<Act>,
}

impl Desktop {
    pub(super) fn chat_sandbox_chip(&self, agent: &Summary) -> Option<SandboxChip> {
        let s = self.sandbox_of(&agent.id)?;
        let host = s.host.as_deref()?;
        let state = &self.fleet.sandboxes.state;
        let name = s.machine.clone().unwrap_or_else(|| self.host_name(host));
        let free = state.account.as_ref().is_some_and(|a| a.free);
        let machine = state.machines.named(&name).cloned();
        let runs = machine.as_ref().and_then(|m| trait_of(m, state.account.as_ref())).map(|t| ("Type", t));
        let facts = runs.into_iter().chain([("Size", size_label(s.vcpus, s.mem_mib))]).chain((!free).then(|| ("Price while it runs", price(s.hourly))));
        Some(SandboxChip {
            agent: agent.id.clone(),
            facts: facts.collect(),
            machine,
            power: self.sandbox_power(s, name, true),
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
    pub(super) fn sandbox_chip(&self, chip: &SandboxChip, cx: &mut Context<Self>) -> Div {
        let open = self.menu_open(&chip.agent, Menu::Host);
        let agent = chip.agent.clone();
        let glyph = chip.power.glyph(chip.machine.as_ref().map_or("cloud", |m| glyph(m.kind())));
        let trigger = ui::popover_trigger(
            well::quiet(ui::menu_chip("chat-sandbox", open), open).child(glyph).child(chip.power.label()),
            open,
            cx.listener(move |this, _: &MouseDownEvent, window, cx| {
                this.take_input(&agent, window, cx);
                this.draft.toggle(Menu::Host);
                cx.notify();
            }),
        );
        let menu = open.then(|| self.sandbox_menu(chip, cx));
        div()
            .flex()
            .flex_none()
            .items_center()
            .child(div().relative().child(trigger).children(menu))
            .children(chip.power.button(cx.listener(|_, act: &Act, _, cx| cx.emit(ChatBoxEvent::Sandbox(act.clone())))))
    }

    fn sandbox_menu(&self, chip: &SandboxChip, cx: &mut Context<Self>) -> Div {
        let mut rows = vec![ui::menu_label(&tf("{} on Instabox", &[chip.power.name()])).into_any_element()];
        rows.extend(chip.facts.iter().map(|(name, value)| fact(name, value.clone()).into_any_element()));
        if let Some(m) = &chip.machine {
            let count =
                div().flex().items_center().gap(px(8.)).children(seats::seats(m, false)).child(tf("{} of {}", &[&m.working.to_string(), &m.seats.to_string()]));
            rows.push(fact("Agents working", count).into_any_element());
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
