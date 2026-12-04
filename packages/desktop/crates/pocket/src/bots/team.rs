//! One team's section: its heading and menu, the PM card, the Bots at work and the six roles.

use super::logic::{Action, Pm, Worker};
use super::{Bots, BotsEvent, Menu, emitting};
use crate::automations::parts::{card, grid, heading, small};
use crate::status::Status;
use crate::util::{ago_long, now_ms};
use agents::teams::ROLES;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;
use ui::Variant;

impl Bots {
    pub(super) fn section(&self, i: usize, cols: u16, cx: &mut Context<Self>) -> Div {
        let (s, place) = (&self.frame.sections[i], &self.frame.places[i]);
        let head = div()
            .flex()
            .items_center()
            .gap(px(8.))
            .mb(px(10.))
            .child(ui::repo_tile(&place.mark, 20., false))
            .child(div().flex_1().min_w_0().truncate().text_size(px(14.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(place.name.clone()))
            .child(self.team_menu(i, &s.team, cx));
        let working = (!s.working.is_empty()).then(|| {
            div()
                .mt(px(18.))
                .child(heading("Working now", s.working.len()))
                .child(card().py(px(4.)).flex().flex_col().children(s.working.iter().enumerate().map(|(j, w)| worker_row(i, j, w, cx))))
        });
        let need = s.pm.needs_you().then(|| self.needs_you(i, &s.pm, cx));
        div().mb(px(36.)).flex().flex_col().child(head).children(need).child(self.pm_card(i, &s.pm, cx)).children(working).child(
            div().mt(px(18.)).child(heading("Team", ROLES.len())).child(grid(cols).mb(px(0.)).children(ROLES.iter().map(|r| role_card(r.name, r.description)))),
        )
    }

    /// The PM's ask while it waits on the user, as Automations' Needs-you card: what it asks, when, and Open.
    fn needs_you(&self, i: usize, pm: &Pm, cx: &mut Context<Self>) -> Div {
        div()
            .mb(px(12.))
            .py(px(12.))
            .px(px(14.))
            .flex()
            .items_center()
            .gap(px(12.))
            .rounded(px(12.))
            .bg(WAITING_BG)
            .child(icon("warning", 16., WAITING_TEXT))
            .child(
                div()
                    .flex_1()
                    .min_w_0()
                    .text_size(px(13.))
                    .line_height(px(19.))
                    .child(
                        div()
                            .flex()
                            .gap(px(6.))
                            .child(div().font_weight(FontWeight::SEMIBOLD).child("PM"))
                            .child(div().text_color(TEXT_3).child(format!("\u{b7} {}", ago_long(pm.since, now_ms())))),
                    )
                    .child(div().line_clamp(2).child(pm.asking())),
            )
            .child(small(("bots-need-open", i), Variant::Secondary, None, "Open").on_click(open_pm(pm, cx)))
    }

    /// The PM: how it is, its last line, and Open; a click anywhere on it opens its chat too.
    fn pm_card(&self, i: usize, pm: &Pm, cx: &mut Context<Self>) -> Stateful<Div> {
        let status = match (pm.opens(), pm.status) {
            (false, _) => "Starting",
            (true, Some(s)) => s.label(),
            (true, None) => "Stopped",
        };
        let top = div()
            .flex()
            .items_center()
            .gap(px(11.))
            // Automations' card tile: white with a hairline ring, the PM's icon in place of a project's mark.
            .child(ui::repo_tile(&ui::Mark::Letters(String::new()), 36., false).child(icon("bot", 18., TEXT_2)))
            .child(
                div()
                    .flex_1()
                    .min_w_0()
                    .child(div().text_size(px(14.5)).font_weight(FontWeight::SEMIBOLD).child("PM"))
                    .child(div().mt(px(2.)).text_size(px(12.)).text_color(status_color(pm.status)).child(status)),
            );
        let last = div().px(px(10.)).py(px(8.)).rounded(px(9.)).bg(FILL_2).text_size(px(12.5)).text_color(TEXT_2).line_clamp(2).child(pm.inset());
        // Automations' card foot: its actions in a row. A PM still starting has no chat to open yet.
        let foot = pm.opens().then(|| {
            let agent = pm.agent.clone();
            let open = small(("bots-pm-open", i), Variant::Secondary, None, "Open").on_click(cx.listener(move |_, _: &ClickEvent, _, cx| {
                cx.stop_propagation();
                cx.emit(BotsEvent::OpenSession(agent.clone()));
            }));
            div().mt_auto().flex().items_center().gap(px(6.)).child(open)
        });
        card()
            .id(("bots-pm", i))
            .pt(px(14.))
            .px(px(14.))
            .pb(px(12.))
            .rounded(px(13.))
            .flex()
            .flex_col()
            .gap(px(10.))
            .child(top)
            .child(last)
            .children(foot)
            .when(pm.opens(), |d| d.cursor_pointer().hover(|d| d.bg(FILL_1)).on_click(open_pm(pm, cx)))
    }

    /// The ⋯ beside a team's heading: Reset conversation, and Delete team after a confirm.
    fn team_menu(&self, i: usize, team: &str, cx: &mut Context<Self>) -> Stateful<Div> {
        let menu = Menu::Team(team.to_string());
        let open = self.menu.as_ref() == Some(&menu);
        let toggle = cx.listener(move |_, _: &MouseDownEvent, _, cx| cx.emit(BotsEvent::ToggleMenu(menu.clone())));
        let button = ui::popover_trigger(ui::icon_button(("bots-team-more", i), "more"), open, toggle);
        let wrap = div().id(("bots-team-more-wrap", i)).relative().flex_none().child(button);
        wrap.when(open, |d| {
            let reset = ui::menu_row(("bots-team-reset", i), "reload", "Reset conversation", None).on_click(emitting(Action::Reset.event(team), cx));
            let delete = ui::danger_row(("bots-team-delete", i), "trash", "Delete team").on_click(emitting(Action::Delete.event(team), cx));
            let menu = ui::menu_in("bots-team-in", self.popup("bots-team-menu", 210., cx).child(reset).child(ui::menu_divider()).child(delete));
            d.child(ui::dropdown_right(32., menu))
        })
    }
}

/// A click that opens the PM's chat.
fn open_pm(pm: &Pm, cx: &mut Context<Bots>) -> impl Fn(&ClickEvent, &mut Window, &mut App) + 'static {
    let agent = pm.agent.clone();
    cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(BotsEvent::OpenSession(agent.clone())))
}

fn status_color(status: Option<Status>) -> Token {
    match status {
        Some(Status::NeedsYou) => WAITING_TEXT,
        Some(Status::Failed) => FAILED_TEXT,
        _ => TEXT_3,
    }
}

/// A Bot at work, as a Delegated panel row: its agent, its role and task, its status; a click opens its chat.
fn worker_row(i: usize, j: usize, w: &Worker, cx: &mut Context<Bots>) -> Stateful<Div> {
    let agent = w.agent.clone();
    // The role never shrinks; only the task's title truncates.
    let (role, title) = if w.title.is_empty() { (None, w.role.clone()) } else { (Some(format!("{} \u{b7}", w.role)), w.title.clone()) };
    div()
        .id(SharedString::from(format!("bots-working-{i}-{j}")))
        .px(px(14.))
        .py(px(8.))
        .flex()
        .items_start()
        .gap(px(10.))
        .cursor_pointer()
        .hover(|d| d.bg(FILL_1))
        .child(div().w(px(16.)).flex_none().pt(px(2.)).child(provider_icon(&w.provider, 14., TEXT)))
        .child(
            div()
                .flex_1()
                .min_w_0()
                .flex()
                .flex_col()
                .child(
                    div()
                        .h(px(18.))
                        .flex()
                        .items_center()
                        .gap(px(4.))
                        .text_size(px(13.))
                        .font_weight(FontWeight::MEDIUM)
                        .text_color(TEXT)
                        .children(role.map(|role| div().flex_none().child(role)))
                        .child(div().min_w_0().truncate().child(title)),
                )
                .child(div().h(px(16.)).text_size(px(12.)).text_color(status_color(Some(w.status))).child(w.status.label())),
        )
        .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(BotsEvent::OpenSession(agent.clone()))))
}

/// One of the six roles: its name and what it does.
fn role_card(name: &'static str, description: &'static str) -> Div {
    card()
        .pt(px(12.))
        .px(px(14.))
        .pb(px(12.))
        .flex()
        .flex_col()
        .gap(px(4.))
        .child(div().text_size(px(13.5)).font_weight(FontWeight::SEMIBOLD).child(name))
        .child(div().text_size(px(12.5)).line_height(px(18.)).text_color(TEXT_2).child(description))
}
