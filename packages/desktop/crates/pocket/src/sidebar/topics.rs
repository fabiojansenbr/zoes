//! In the bottom-bar sidebar each session is an addressable topic, even when several share a worktree.
use super::aside::{AsideFrame, SidebarEvent};
use super::{Sidebar, rail};
use crate::desktop::Desktop;
use crate::desktop::chrome::{Screen, id};
use crate::spaces::space_of;
use crate::status::{Card, Status};
use crate::util::{ago, now_ms};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

pub(super) const HEIGHT: f32 = 66.;
pub(super) const HEADER: f32 = 40.;

#[derive(PartialEq)]
pub(super) struct Topic {
    agent: String,
    title: String,
    provider: String,
    when: String,
    status: Status,
    current: bool,
    machine: String,
    glyph: &'static str,
    pub(super) offline: bool,
}

impl Topic {
    pub(super) fn urgent(&self) -> bool {
        needs_action(self.status)
    }

    pub(super) fn visible_in_focus(&self) -> bool {
        self.current || self.urgent()
    }

    pub(super) fn agent(&self) -> &str {
        &self.agent
    }
}

fn needs_action(status: Status) -> bool {
    matches!(status, Status::NeedsYou | Status::Failed)
}

impl Desktop {
    pub(super) fn topics(&self, project: &str, cards: &[Card]) -> Vec<Topic> {
        if !self.by_recency() || cards.is_empty() {
            return Vec::new();
        }
        let now = now_ms();
        let space = space_of(project);
        let machine = self.space_name(&space);
        let glyph = self.space_glyph(&space);
        let offline = self.space_offline(&space);
        let current = self.session().filter(|_| self.screen == Screen::Sessions);
        let mut ordered: Vec<_> = cards.iter().collect();
        ordered.sort_by_key(|c| (Some(c.id.as_str()) != current, std::cmp::Reverse(c.at)));
        ordered
            .into_iter()
            .map(|card| Topic {
                agent: card.id.clone(),
                title: card.title.clone(),
                provider: card.provider.clone(),
                when: if self.store.sidebar.details.time { ago(card.at, now) } else { String::new() },
                status: card.status,
                current: current == Some(card.id.as_str()),
                machine: machine.clone(),
                glyph,
                offline,
            })
            .collect()
    }
}

impl Sidebar {
    /// Keep the answer view outside the row's click handler. Picking an option must not also open the session.
    pub(super) fn topic(&self, topic: &Topic, rf: &AsideFrame, cx: &mut Context<Self>) -> Div {
        let agent = &topic.agent;
        let urgent = topic.urgent() && !topic.offline;
        let expanded = urgent && rf.answering.as_deref() == Some(agent);
        let (key, target) = (agent.clone(), agent.clone());
        let signal = match topic.status {
            Status::NeedsYou => Some(icon("state-needs", 16., WAITING_TEXT)),
            Status::Failed => Some(icon("state-failed", 16., FAILED)),
            _ => None,
        };
        let title = div()
            .flex()
            .items_center()
            .gap(px(6.))
            .child(
                div()
                    .flex_1()
                    .min_w_0()
                    .truncate()
                    .text_size(px(ui::SIDEBAR_ROW_TEXT))
                    .font_weight(if topic.current { FontWeight::MEDIUM } else { FontWeight::NORMAL })
                    .text_color(if topic.current { TEXT } else { TEXT_BODY })
                    .child(topic.title.clone()),
            )
            .child(
                div()
                    .flex_none()
                    .text_size(px(ui::SIDEBAR_META_TEXT))
                    .text_color(TEXT_3)
                    .group_hover("topic-menu", |s| s.invisible())
                    .child(topic.when.clone()),
            );
        let open = urgent.then(|| {
            rail::tipped(rail::slot(id(format!("topic-open:{agent}")), false, 22.).child(icon("external", 13., TEXT_2)), "Open session").on_click(cx.listener(
                move |_, _: &ClickEvent, _, cx| {
                    cx.stop_propagation();
                    cx.emit(SidebarEvent::OpenTopic(target.clone()));
                },
            ))
        });
        let meta = div()
            .flex()
            .items_center()
            .gap(px(6.))
            .text_size(px(ui::SIDEBAR_META_TEXT))
            .text_color(TEXT_3)
            .child(icon(topic.glyph, 14., TEXT_3))
            .child(div().flex_1().min_w_0().truncate().child(topic.machine.clone()))
            .children(open)
            .child(provider_icon(&topic.provider, 15., TEXT_3));
        let row = ui::control(div().id(id(format!("topic:{agent}"))))
            .flex()
            .flex_none()
            .h(px(HEIGHT))
            .items_center()
            .gap(px(8.))
            .px(px(8.))
            .rounded(px(9.))
            .cursor_pointer()
            .when(topic.current && !expanded, |d| d.bg(FILL_4))
            .hover(|s| s.bg(FILL_3))
            .child(div().w(px(16.)).flex_none().children(signal))
            .child(div().flex_1().min_w_0().flex().flex_col().gap(px(4.)).child(title).child(meta))
            .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| {
                cx.emit(if urgent { SidebarEvent::AnswerTopic(key.clone()) } else { SidebarEvent::OpenTopic(key.clone()) });
            }));
        div()
            .flex()
            .flex_col()
            .flex_none()
            .min_w_0()
            .rounded(px(10.))
            .when(topic.offline, |d| d.opacity(0.5))
            .when(expanded, |d| d.bg(if topic.status == Status::Failed { FAILED_BG } else { WAITING_BG }))
            .child(row)
            .when(expanded, |d| d.child(self.inbox.clone()))
    }
}

const TINTS: [u32; 8] = [0x843eeaff, 0xb436d5ff, 0x197ae5ff, 0xd13b89ff, 0x15966bff, 0xe28012ff, 0x73a918ff, 0x5b5cdcff];

/// The accent belongs to the project, never its position in the activity order.
pub(super) fn accent(project: &str, saved: u32) -> u32 {
    if saved != 0 {
        return saved;
    }
    let hash = project.bytes().fold(0x811c9dc5u32, |h, b| (h ^ u32::from(b)).wrapping_mul(0x01000193));
    TINTS[hash as usize % TINTS.len()]
}

fn chip_colors(accent: u32, dark: bool) -> (u32, u32) {
    let base = WINDOW_SOLID.resolve(dark);
    let tint = accent & 0xffffff00;
    let bg = contrast::over(tint | 0x28, base);
    let ink = TEXT.resolve(dark);
    let fg = [0xa0, 0x78, 0x50, 0x28].into_iter().map(|a| contrast::over(tint | a, ink)).find(|&c| contrast::ratio(c, bg) >= 4.5).unwrap_or(ink);
    (bg, fg)
}

pub(super) fn chip(mark: &ui::Mark, color: u32) -> Div {
    let tile = ui::repo_tile(mark, 24., false);
    if !matches!(mark, ui::Mark::Letters(_)) {
        return tile;
    }
    let (bg, fg) = chip_colors(color, is_dark());
    tile.bg(rgba(bg)).shadow(Vec::new()).text_color(rgba(fg)).text_size(px(ui::SIDEBAR_META_TEXT)).font_weight(FontWeight::BOLD)
}

#[cfg(test)]
mod tests {
    use super::{PALETTE, Status, TINTS, Topic, accent, chip_colors, contrast, needs_action};

    #[test]
    fn a_completed_turn_does_not_interrupt_focus() {
        assert!(needs_action(Status::NeedsYou));
        assert!(needs_action(Status::Failed));
        for s in [Status::Idle, Status::Working, Status::Done] {
            assert!(!needs_action(s));
        }
    }

    #[test]
    fn every_pending_session_survives_focus_alongside_the_current_one() {
        let topic = |current, status| Topic {
            agent: "agent".into(),
            title: "task".into(),
            provider: "codex".into(),
            when: String::new(),
            status,
            current,
            machine: "Local".into(),
            glyph: "laptop",
            offline: false,
        };
        let mut rows = vec![
            topic(false, Status::NeedsYou),
            topic(true, Status::Idle),
            topic(false, Status::NeedsYou),
            topic(false, Status::Working),
            topic(false, Status::Failed),
        ];
        rows.retain(Topic::visible_in_focus);
        assert_eq!(rows.iter().map(|t| t.status).collect::<Vec<_>>(), [Status::NeedsYou, Status::Idle, Status::NeedsYou, Status::Failed]);
    }

    #[test]
    fn the_project_tint_is_stable_across_reordering_and_respects_a_saved_colour() {
        let first = accent("app-android", 0);
        assert_eq!(accent("app-android", 0x562233ff), 0x562233ff);
        let reordered = ["app-ios", "app-android"].map(|n| accent(n, 0));
        assert_eq!(reordered[1], first);
        assert_ne!(reordered[0], first);
    }

    #[test]
    fn project_letters_contrast_against_their_chips_in_both_appearances() {
        for dark in [false, true] {
            for color in PALETTE.into_iter().chain(TINTS).chain([0xffffffff, 0x000000ff, 0xffff00ff]) {
                let (bg, fg) = chip_colors(color, dark);
                assert!(contrast::ratio(fg, bg) >= 4.5, "{color:x}");
            }
        }
    }
}
