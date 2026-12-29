//! The page of a session on a shared machine that isn't listed: what it was asked, over how its start goes or why it is gone.

use super::{Act, tray};
use crate::chat::composer::MAX_WIDTH;
use crate::composer::well;
use crate::desktop::Desktop;
use crate::desktop::chrome::Screen;
use agents::sandbox::{Sandbox, State};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

fn bubble(prompt: &str) -> Div {
    div().flex().justify_end().child(
        div()
            .max_w(relative(0.8))
            .px(px(14.))
            .py(px(9.))
            .rounded(px(16.))
            .bg(FILL_2)
            .text_size(px(14.))
            .line_height(px(21.))
            .text_color(TEXT_BODY)
            .child(prompt.to_string()),
    )
}

/// What the composer says while nothing can be sent.
fn waits_for(state: State, machine: &str) -> String {
    match state {
        State::Deleted => i18n::t("This machine is gone. Continue in a new session").into(),
        State::Started => i18n::tf("You can reply once {} is awake", &[machine]),
        _ => i18n::t("You can reply once the session starts").into(),
    }
}

impl Desktop {
    /// Whether the page of a session still being made stands where its panes will.
    pub(crate) fn making_page(&self, cx: &App) -> bool {
        self.shown_create(cx).is_some() || self.shown_sandbox(cx).is_some()
    }

    /// The session on screen that has a page of its own, as it isn't listed.
    pub(crate) fn shown_sandbox(&self, cx: &App) -> Option<&Sandbox> {
        let tree = self.session_tree(cx)?;
        self.sandbox_at(&tree)
    }

    fn names_of(&self, s: &Sandbox) -> tray::Names {
        let machine = s.machine.clone().unwrap_or_else(|| "Instabox".into());
        let place = self.fleet.sandboxes.state.machines.named(&machine).and_then(|m| m.queue);
        tray::Names { machine, place, project: self.repo_name(&s.project), agent: self.agent_name(&s.provider) }
    }

    pub(crate) fn sandbox_tray(&self, s: &Sandbox, listed: bool) -> Option<tray::Tray> {
        let link = s.host.as_deref().and_then(|h| self.fleet.hosts.links.get(h));
        tray::tray(s, link, &self.names_of(s), listed, self.fleet.sandboxes.state.wait(s))
    }

    pub(crate) fn sandbox_page(&mut self, window: &mut Window, cx: &mut Context<Self>) -> Div {
        let Some(s) = self.shown_sandbox(cx).cloned() else { return div() };
        if self.sandbox_placed(&s, cx)
            && let Some(agent) = s.agent.clone()
        {
            cx.defer_in(window, move |this, window, cx| {
                if this.screen == Screen::Sessions {
                    this.focus_agent(&agent, window, cx);
                }
            });
        }
        let this = cx.entity().downgrade();
        let on = move |act: &Act, window: &mut Window, cx: &mut App| {
            this.update(cx, |d, cx| d.on_sandbox_act(act, window, cx)).ok();
        };
        let power = self.sandbox_power(&s, self.names_of(&s).machine, false);
        let wake = power.button(on.clone());
        let tray = self.sandbox_tray(&s, false).map(|t| {
            let fold = cx.listener(|this, _: &ClickEvent, _, cx| {
                this.fleet.sandboxes.steps_open ^= true;
                cx.notify();
            });
            tray::view(&t, self.fleet.sandboxes.steps_open, fold, on).rounded_t(px(crate::chat::composer::RADIUS))
        });
        let project = div()
            .px(px(6.))
            .flex()
            .items_center()
            .gap(px(6.))
            .child(icon("folder", 13., TEXT_3))
            .child(div().font_weight(FontWeight::MEDIUM).text_color(TEXT).child(self.repo_name(&s.project)));
        let machine = div().px(px(6.)).flex().items_center().gap(px(6.)).child(power.glyph("cloud")).child(power.label());
        let branch = s.branch.as_ref().map(|b| {
            let name = div().min_w_0().truncate().font_family(code_font()).text_size(px(11.5)).child(b.clone());
            div().min_w_0().px(px(6.)).flex().items_center().gap(px(6.)).child(icon("branch", 13., TEXT_3)).child(name)
        });
        let left = [Some(project.into_any_element()), branch.is_some().then(well::chevron), branch.map(IntoElement::into_any_element)];
        let right = [Some(machine.into_any_element()), wake.map(IntoElement::into_any_element)];
        let input = div()
            .min_h(px(84.))
            .px(px(14.))
            .py(px(12.))
            .rounded(px(crate::chat::composer::RADIUS))
            .bg(SURFACE)
            .text_size(px(14.))
            .text_color(TEXT_4)
            .child(waits_for(s.state, power.name()));
        let context = well::context_row(left.into_iter().flatten(), right.into_iter().flatten());
        let composer = well::well(context, input);
        let column = || div().w_full().max_w(px(MAX_WIDTH)).mx_auto();
        let body = div()
            .size_full()
            .flex()
            .flex_col()
            .pt(px(66.))
            .px(px(32.))
            .pb(px(16.))
            .child(
                div()
                    .id("sandbox-prompt")
                    .flex_1()
                    .min_h_0()
                    .overflow_y_scroll()
                    .child(column().when_some(s.prompt.as_deref(), |d, prompt| d.child(bubble(prompt)))),
            )
            .child(column().flex().flex_col().children(tray).child(composer));
        crate::desktop::caption::set_strip(crate::desktop::caption::HAS_CAPTION);
        let (pad, toggle) = self.bar_start(12., cx);
        let bar = crate::desktop::chrome::drag_area(ui::page_bar()).absolute().top_0().left_0().right_0().pl(px(pad)).children(toggle);
        crate::panels::shell([body.into_any_element(), bar.into_any_element()], [])
    }
}
