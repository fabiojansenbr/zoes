use super::logic::{Stats, columns, stats};
use super::parts::{card, grid, heading, small};
use super::{Automations, AutomationsEvent};
use crate::util::{ago_long, now_ms};
use agents::Decision;
use agents::automations::Run;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::sync::Arc;
use theme::*;
use ui::Variant;

/// The least a card narrows to before the grid drops a column.
pub(crate) const CARD_MIN: f32 = 330.;

impl Automations {
    /// The page once there are automations: the tiles, what waits on the user, then the cards, each opening its own page.
    pub(super) fn overview(&mut self, width: f32, cx: &mut Context<Self>) -> Vec<AnyElement> {
        let now = now_ms();
        let data = Arc::clone(&self.data);
        let ran = !data.runs.is_empty();
        let mut body = Vec::new();
        if ran {
            body.push(self.tiles(stats(&data.items, &data.runs, now)).into_any_element());
        }
        body.extend(data.waiting().enumerate().map(|(i, r)| self.need_card(i, r, cx).into_any_element()));
        let cols = columns(width, CARD_MIN);
        for active in [true, false] {
            let group: Vec<usize> = (0..data.items.len()).filter(|&i| data.items[i].enabled == active).collect();
            if group.is_empty() {
                continue;
            }
            body.push(heading(if active { "Active" } else { "Paused" }, group.len()).into_any_element());
            body.push(
                grid(cols)
                    .children(group.into_iter().map(|i| {
                        let id = data.items[i].id.clone();
                        self.card(i, &data.items[i], now, cx)
                            .cursor_pointer()
                            .hover(|d| d.bg(FILL_1))
                            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.show(Some(id.clone()), cx)))
                    }))
                    .into_any_element(),
            );
        }
        body
    }

    fn name_of(&self, id: &str) -> String {
        self.data.items.iter().find(|a| a.id == id).map(|a| a.name.clone()).unwrap_or_default()
    }

    fn tiles(&self, s: Stats) -> Div {
        let tile = |key: &str, value: Div| {
            card()
                .py(px(11.))
                .px(px(14.))
                .flex()
                .flex_col()
                .gap(px(3.))
                .child(div().text_size(px(12.)).text_color(TEXT_3).child(key.to_string()))
                .child(value.flex().items_baseline().gap(px(6.)).text_size(px(19.)).line_height(px(24.)).font_weight(FontWeight::SEMIBOLD))
        };
        let count = |n: usize, warn: Token| div().when(n > 0, |d| d.text_color(warn)).child(n.to_string());
        let of = div().text_size(px(12.)).font_weight(FontWeight::NORMAL).text_color(TEXT_3).child(format!("of {}", s.total));
        div()
            .grid()
            .grid_cols(4)
            .gap(px(10.))
            .mb(px(16.))
            .child(tile("Active", div().child(s.active.to_string()).child(of)))
            .child(tile("Runs · 7 days", div().child(s.week.to_string())))
            .child(tile("Failed · 7 days", count(s.failed, FAILED)))
            .child(tile("Needs you", count(s.waiting, WAITING_TEXT)))
    }

    /// A run waiting on the user, with the answers it takes here.
    pub(super) fn need_card(&self, i: usize, run: &Run, cx: &mut Context<Self>) -> Div {
        let name = self.name_of(&run.automation_id);
        let ask = self.run_ask(run, format!("{name} paused until you answer"));
        let agent = run.agent_id.clone();
        let open = (!agent.is_empty()).then(|| {
            small(("need-open", i), Variant::Secondary, None, "Open")
                .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.open_run_session(&agent, cx)))
        });
        let answers = self.pending_of(run).map(|p| {
            let (deny, allow) = (p.request_id.clone(), p.request_id.clone());
            [
                small(("need-deny", i), Variant::Secondary, None, "Deny").on_click(
                    cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(AutomationsEvent::Resolve { request: deny.clone(), decision: Decision::Deny })),
                ),
                small(("need-allow", i), Variant::Primary, None, "Allow once").bg(WAITING).text_color(ON_WAITING).on_click(
                    cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(AutomationsEvent::Resolve { request: allow.clone(), decision: Decision::Allow })),
                ),
            ]
        });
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
                            .child(div().font_weight(FontWeight::SEMIBOLD).child(name))
                            .child(div().text_color(TEXT_3).child(format!("· {}", ago_long(run.started_at, now_ms())))),
                    )
                    .child(ask),
            )
            .children(open)
            .children(answers.into_iter().flatten())
    }
}
