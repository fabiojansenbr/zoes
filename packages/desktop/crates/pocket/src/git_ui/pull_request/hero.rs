use super::PrSide;
use super::body::body_view;
use super::{Branch, about, checks_summary, fix_summary, fixing_text, flipped, pr_repo, resolving_text, status_label, to_fix};
use crate::util::{ago, now_ms};
use git::github::{Check, Gate, Outcome, Pr, PrState, Review, base_branch};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::time::Duration;
use theme::*;

const MENU_W: f32 = 232.;

fn prop(id: impl Into<ElementId>, glyph: &str, label: &'static str) -> Stateful<Div> {
    div()
        .id(id)
        .w_full()
        .min_h(px(38.))
        .px(px(8.))
        .py(px(9.))
        .flex()
        .items_start()
        .rounded(px(10.))
        .text_size(px(12.5))
        .line_height(px(18.))
        .text_color(TEXT)
        .child(div().w(px(112.)).h(px(20.)).flex_none().flex().items_center().gap(px(8.)).text_color(TEXT_2).child(icon(glyph, 14., TEXT_3)).child(label))
}

fn pressable(d: Stateful<Div>) -> Stateful<Div> {
    d.cursor_pointer().hover(|s| s.bg(FILL_1)).active(|s| s.bg(FILL_3))
}

fn value() -> Div {
    div().flex_1().min_w_0().min_h(px(20.)).flex().items_center().gap(px(6.))
}

fn vd() -> Div {
    div().w(px(1.)).h(px(14.)).flex_none().bg(SEPARATOR_STRONG)
}

fn pill(label: impl Into<SharedString>) -> Div {
    div()
        .h(px(20.))
        .px(px(8.))
        .flex_none()
        .rounded(px(10.))
        .bg(FILL_2)
        .text_size(px(11.5))
        .line_height(px(18.))
        .text_color(TEXT_2)
        .whitespace_nowrap()
        .child(label.into())
}

/// A check's mark, in the colour of how it went.
fn check_glyph(id: impl Into<ElementId>, o: Outcome) -> AnyElement {
    match o {
        Outcome::Failed => icon("circle-x", 14., FAILED_TEXT).into_any_element(),
        Outcome::Pending => spinner(id, 14., TEXT_2).into_any_element(),
        Outcome::Passed => ui::seal(14.).into_any_element(),
        Outcome::Skipped => icon("run-skipped", 14., TEXT_3).into_any_element(),
    }
}

fn outcome_text(o: Outcome) -> &'static str {
    match o {
        Outcome::Failed => "Failed",
        Outcome::Pending => "In progress",
        Outcome::Passed => "Passed",
        Outcome::Skipped => "Skipped",
    }
}

/// Every check, what failed first; passed and skipped ones last.
pub(super) fn by_outcome(pr: &Pr) -> Vec<&Check> {
    let rank = |o: Outcome| [Outcome::Failed, Outcome::Pending, Outcome::Passed, Outcome::Skipped].iter().position(|x| *x == o);
    let mut runs: Vec<&Check> = pr.runs.iter().collect();
    runs.sort_by_key(|c| rank(c.outcome));
    runs
}

/// The Checks row's mark: what failed outweighs what runs, which outweighs what passed.
fn summary_outcome(pr: &Pr) -> Option<Outcome> {
    [Outcome::Failed, Outcome::Pending, Outcome::Passed].into_iter().find(|o| pr.runs.iter().any(|c| c.outcome == *o))
}

pub(super) fn panel_card() -> Div {
    div().mt(px(12.)).p(px(12.)).rounded(px(12.)).bg(CARD).border_1().border_color(SEPARATOR)
}

pub(super) fn wide_button(id: impl Into<ElementId>, label: impl Into<SharedString>) -> Stateful<Div> {
    div()
        .id(id)
        .w_full()
        .h(px(30.))
        .px(px(12.))
        .flex()
        .items_center()
        .justify_center()
        .gap(px(7.))
        .rounded(px(10.))
        .bg(TEXT)
        .text_color(ON_TEXT)
        .text_size(px(12.))
        .font_weight(FontWeight::SEMIBOLD)
        .whitespace_nowrap()
        .cursor_pointer()
        .hover(|s| s.opacity(0.88))
        .active(|s| s.opacity(0.76))
        .child(label.into())
}

impl PrSide {
    /// The PR: its title and who opened it, its properties, the description, what to fix, and the way into its conversation.
    pub(crate) fn pr_main(&self, tree: &str, pr: &Pr, repo: &Branch, cx: &mut Context<Self>) -> Div {
        let opened = match pr.state {
            PrState::Merged => "merged".to_string(),
            _ => format!("opened {} ago", ago(pr.opened as i64, now_ms())),
        };
        let byline = div()
            .min_w_0()
            .flex()
            .items_center()
            .gap(px(8.))
            .text_size(px(12.5))
            .line_height(px(16.))
            .text_color(TEXT_2)
            .whitespace_nowrap()
            .when(!pr.author.is_empty(), |d| {
                d.child(self.face(&pr.author, 22.))
                    .child(div().min_w_0().truncate().text_ellipsis_middle().font_weight(FontWeight::MEDIUM).text_color(TEXT).child(pr.author.clone()))
                    .child(vd())
            })
            .child(
                div()
                    .min_w_0()
                    .flex()
                    .child(div().min_w_0().truncate().text_ellipsis_middle().child(pr_repo(pr).to_string()))
                    .child(div().flex_none().child(format!("#{}", pr.number))),
            )
            // Takes only the room the author and repository leave, so it gives way, separator included, before they truncate.
            .child(div().min_w_0().flex_1().overflow_hidden().flex().items_center().gap(px(8.)).child(vd()).child(div().min_w_0().truncate().child(opened)));
        div()
            .flex()
            .flex_col()
            .child(
                div().mt(px(4.)).mb(px(10.)).text_size(px(16.)).line_height(px(21.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(pr.title.clone()),
            )
            .child(div().flex().items_center().gap(px(8.)).child(byline.flex_1()).child(self.pr_actions(cx)))
            .child(self.props(pr, repo, cx))
            .child(self.description(pr, cx))
            .children(self.pr_callout(tree, pr, cx))
    }

    fn props(&self, pr: &Pr, repo: &Branch, cx: &mut Context<Self>) -> Div {
        let (glyph, label, tone) = status_label(pr);
        let draft = pr.state == PrState::Open && pr.draft;
        let status = prop("pr-status", "activity", "Status")
            .child(
                value()
                    .child(icon(glyph, 14., tone))
                    .child(div().min_w_0().truncate().child(label))
                    .when(draft, |d| d.child(div().ml_auto().flex_none().child(icon("chevron-down", 13., TEXT_3)))),
            )
            .when(draft, |d| {
                ui::popover_trigger(
                    pressable(d),
                    self.status_menu,
                    cx.listener(|this, _: &MouseDownEvent, _, cx| {
                        this.shut_menus(cx);
                        this.status_menu = true;
                        cx.notify();
                    }),
                )
            });
        let status_menu = (draft && self.status_menu).then(|| {
            self.menu_under(
                "pr-status-menu",
                vec![
                    ui::menu_pick("pr-ready-menu", icon("pull-request", 13., TEXT), "Ready for review", false)
                        .on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
                            this.status_menu = false;
                            if this.busy.is_none() {
                                this.mark_ready(cx);
                            }
                        }))
                        .into_any_element(),
                ],
                cx,
            )
        });
        let open = self.track.checks_open;
        let chevron = flipped(icon("chevron-right", 13., TEXT_3), "pr-checks-chevron", self.track.flips("checks"), 180, move |i, t| {
            let turned = if open { t } else { 1. - t };
            i.with_transformation(Transformation::rotate(radians(std::f32::consts::FRAC_PI_2 * turned)))
        });
        let chevron = div().flex_none().ml_auto().child(chevron);
        let checks = pressable(prop("pr-checks", "circle-check", "Checks"))
            .child(
                value()
                    .children(summary_outcome(pr).map(|o| check_glyph("pr-checks-spin", o)))
                    .child(div().min_w_0().truncate().child(checks_summary(pr)))
                    .child(chevron),
            )
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
                this.track.toggle_checks();
                cx.notify();
            }));
        let head = repo.name.clone();
        let branch = pressable(prop("pr-branch", "pr-branch", "Branch"))
            .child(
                value()
                    .font_family(MONO)
                    .text_size(px(12.))
                    .font_weight(FontWeight::MEDIUM)
                    .child(div().min_w_0().truncate().child(head.clone()))
                    .child(icon("chevron-right", 11., TEXT_3))
                    .child(div().flex_none().child(base_branch(&pr.base).to_string()))
                    .child(
                        div()
                            .ml(px(4.))
                            .flex()
                            .flex_none()
                            .gap(px(5.))
                            .text_size(px(11.5))
                            .font_weight(FontWeight::NORMAL)
                            .child(div().text_color(SUCCESS_TEXT).child(format!("+{}", pr.additions)))
                            .child(div().text_color(FAILED_TEXT).child(format!("−{}", pr.deletions))),
                    ),
            )
            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                cx.write_to_clipboard(ClipboardItem::new_string(head.clone()));
                this.notify_pr(format!("Copied {head}"), None, cx);
            }));
        let people = reviewers(pr);
        let reviewers = (!people.is_empty()).then(|| {
            let shown = people.iter().take(2).enumerate().map(|(i, (who, _))| {
                div()
                    .min_w_0()
                    .flex()
                    .items_center()
                    .gap(px(5.))
                    .when(i == 0, |d| d.flex_none())
                    .child(self.face(who, 20.))
                    .child(div().mr(px(5.)).min_w_0().truncate().child(who.clone()))
            });
            let more = (people.len() > 2).then(|| div().flex_none().text_color(TEXT_2).child(format!("+{}", people.len() - 2)));
            ui::popover_trigger(
                pressable(prop("pr-reviewers", "people", "Reviewers")).child(value().gap(px(5.)).children(shown).children(more)),
                self.reviewers_menu,
                cx.listener(|this, _: &MouseDownEvent, _, cx| {
                    this.shut_menus(cx);
                    this.reviewers_menu = true;
                    cx.notify();
                }),
            )
        });
        let reviewers_menu = (self.reviewers_menu && !people.is_empty()).then(|| {
            let rows = people
                .iter()
                .enumerate()
                .map(|(i, (who, r))| {
                    let (said, tone) = match r {
                        Review::Approved => ("Approved", SUCCESS_TEXT),
                        Review::ChangesRequested => ("Changes requested", FAILED_TEXT),
                        Review::None => ("Commented", TEXT_2),
                        Review::Required => ("Pending", TEXT_2),
                    };
                    let url = pr.url.clone();
                    menu_item(("pr-reviewer", i))
                        .child(self.face(who, 20.))
                        .child(div().flex_1().min_w_0().truncate().child(who.clone()))
                        .child(div().flex_none().text_size(px(11.5)).text_color(tone).child(said))
                        .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| {
                            this.reviewers_menu = false;
                            this.open_pr(url.clone(), window, cx);
                        }))
                        .into_any_element()
                })
                .collect();
            self.menu_under("pr-reviewers-menu", rows, cx)
        });
        let labels =
            (!pr.labels.is_empty()).then(|| {
                prop("pr-labels", "tag", "Labels").child(value().child(
                    div().id("pr-labels-scroll").min_w_0().flex().gap(px(6.)).overflow_x_scroll().children(pr.labels.iter().map(|l| pill(l.name.clone()))),
                ))
            });
        div()
            .mt(px(12.))
            .mx(px(-8.))
            .flex()
            .flex_col()
            .child(div().relative().child(status).children(status_menu))
            .child(checks)
            .children(open.then(|| self.checks_list(pr, cx)))
            .child(branch)
            .children(reviewers.map(|r| div().relative().child(r).children(reviewers_menu)))
            .children(labels)
    }

    /// A menu hung under its row's value, wide enough for a name beside its verdict.
    fn menu_under(&self, id: &'static str, rows: Vec<AnyElement>, cx: &mut Context<Self>) -> Div {
        let menu = ui::pop(div().id(id))
            .p(px(4.))
            .flex()
            .flex_col()
            .on_mouse_down_out(cx.listener(|this, _: &MouseDownEvent, _, cx| this.shut_menus(cx)))
            .children(rows);
        div().absolute().top(px(36.)).right(px(8.)).w(px(MENU_W)).child(deferred(ui::menu_in(SharedString::from(id), menu)).with_priority(1))
    }

    /// Every run; it fades in as it opens.
    fn checks_list(&self, pr: &Pr, cx: &mut Context<Self>) -> AnyElement {
        let rows: Vec<AnyElement> = by_outcome(pr)
            .into_iter()
            .enumerate()
            .map(|(i, c)| {
                let url = c.url.clone();
                let group = SharedString::from(format!("pr-check-{i}"));
                div()
                    .id(("pr-check", i))
                    .group(group.clone())
                    .relative()
                    .w_full()
                    .min_h(px(46.))
                    .px(px(12.))
                    .py(px(6.))
                    .flex()
                    .items_center()
                    .gap(px(10.))
                    .cursor_pointer()
                    .hover(|s| s.bg(FILL_1))
                    .active(|s| s.bg(FILL_3))
                    .when(i > 0, |d| d.child(div().absolute().top_0().left(px(38.)).right_0().h(px(1.)).bg(SEPARATOR)))
                    .child(check_glyph(("pr-check-spin", i), c.outcome))
                    .child(
                        div()
                            .flex_1()
                            .min_w_0()
                            .flex()
                            .flex_col()
                            .child(
                                div()
                                    .truncate()
                                    .text_size(px(12.5))
                                    .line_height(px(17.))
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(TEXT)
                                    .child(c.name.clone()),
                            )
                            .child(div().text_size(px(11.5)).line_height(px(15.)).text_color(TEXT_2).child(outcome_text(c.outcome))),
                    )
                    .child(div().opacity(0.).group_hover(group, |s| s.opacity(1.)).child(icon("external", 13., TEXT_3)))
                    .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| this.open_pr(url.clone(), window, cx)))
                    .into_any_element()
            })
            .collect();
        let list = div()
            .mt(px(6.))
            .w_full()
            .mb(px(8.))
            .rounded(px(12.))
            .bg(CARD)
            .border_1()
            .border_color(SEPARATOR)
            .overflow_hidden()
            .when(rows.is_empty(), |d| d.child(div().p(px(12.)).text_size(px(12.5)).text_color(TEXT_2).child("No checks")))
            .children(rows);
        list.with_animation("pr-checks-in", Animation::new(Duration::from_millis(180)).with_easing(ui::ease::css_ease()), |d, t| d.opacity(t))
            .into_any_element()
    }

    /// The description under a hairline.
    fn description(&self, pr: &Pr, cx: &mut Context<Self>) -> Div {
        let key = about(pr);
        let text = if pr.body.trim().is_empty() {
            div().pt(px(12.)).text_size(px(12.5)).text_color(TEXT_3).child("No description.")
        } else {
            body_view(&key, &pr.body, &mut |g, p| self.pictures(g, p, cx))
        };
        div().mt(px(8.)).pt(px(14.)).border_t_1().border_color(SEPARATOR).child(text)
    }

    /// What the agent can fix, or is fixing, or the conflict to resolve.
    fn pr_callout(&self, tree: &str, pr: &Pr, cx: &mut Context<Self>) -> Option<Div> {
        if pr.state != PrState::Open {
            return None;
        }
        let agent = self.frame.agent;
        let fixing = self.track.fixing(tree, pr);
        if let Some(f) = fixing.as_ref() {
            let title = if f.items() > 0 { fixing_text(agent, f.items()) } else { resolving_text(agent) };
            return Some(
                panel_card().child(
                    div()
                        .flex()
                        .items_start()
                        .gap(px(10.))
                        .child(div().mt(px(2.)).child(spinner("pr-fixing", 14., WAITING_TEXT)))
                        .child(div().flex_1().min_w_0().child(card_title(title)).child(card_meta("The checks run again once it pushes"))),
                ),
            );
        }
        if self.frame.observe_only {
            return None;
        }
        if pr.gate() == Gate::Conflicts {
            let base = base_branch(&pr.base).to_string();
            let title = div().flex().flex_wrap().items_center().gap(px(4.)).child(card_title("This branch has conflicts with".into())).child(code_chip(base));
            return Some(
                panel_card()
                    .bg(FAILED_BG)
                    .border_color(transparent_black())
                    .child(
                        div()
                            .flex()
                            .items_start()
                            .gap(px(10.))
                            .child(icon("circle-x", 14., FAILED_TEXT).mt(px(2.)))
                            .child(div().flex_1().min_w_0().child(title)),
                    )
                    .child(
                        wide_button("pr-resolve", format!("Resolve with {agent}"))
                            .mt(px(10.))
                            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.send_conflict(cx))),
                    ),
            );
        }
        let (checks, threads) = to_fix(pr, None);
        if checks.is_empty() && threads.is_empty() {
            return None;
        }
        let names: Vec<String> = checks.iter().map(|c| c.name.clone()).collect();
        let ids: Vec<String> = threads.iter().map(|t| t.id.clone()).collect();
        let (title, sub) = fix_summary(checks.len(), threads.len());
        Some(
            panel_card().child(card_title(title)).child(card_meta(sub)).child(
                wide_button("pr-fix-all", format!("Send all to {agent}"))
                    .mt(px(10.))
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.send_fix(&names, &ids, cx))),
            ),
        )
    }
}

/// Who reviewed and how, then who is still asked, each once.
fn reviewers(pr: &Pr) -> Vec<(String, Review)> {
    let mut seen: Vec<(String, Review)> = pr.reviews.clone();
    seen.extend(pr.requested.iter().filter(|r| !pr.reviews.iter().any(|(w, _)| w == *r)).map(|r| (r.clone(), Review::Required)));
    seen
}

pub(super) fn menu_item(id: impl Into<ElementId>) -> Stateful<Div> {
    div()
        .id(id)
        .w_full()
        .h(px(34.))
        .pl(px(8.))
        .pr(px(10.))
        .flex()
        .items_center()
        .gap(px(8.))
        .rounded(px(8.))
        .text_size(px(12.5))
        .text_color(TEXT)
        .whitespace_nowrap()
        .cursor_pointer()
        .hover(|s| s.bg(FILL_2))
        .active(|s| s.bg(FILL_3))
}

fn card_title(text: String) -> Div {
    div().text_size(px(12.5)).line_height(px(17.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(text)
}

fn card_meta(text: impl Into<SharedString>) -> Div {
    div().mt(px(2.)).text_size(px(12.)).line_height(px(16.)).text_color(TEXT_2).child(text.into())
}

/// A branch named in running text, as markdown's inline code.
pub(super) fn code_chip(text: String) -> Div {
    div().px(px(5.)).py(px(1.)).rounded(px(5.)).bg(FILL_2).font_family(MONO).text_size(px(11.5)).child(text)
}

#[cfg(test)]
mod tests {
    use super::{by_outcome, reviewers, summary_outcome};
    use git::github::{Check, Outcome, Pr, Review};

    fn runs(outcomes: &[Outcome]) -> Pr {
        Pr { runs: outcomes.iter().enumerate().map(|(i, o)| Check { name: format!("c{i}"), outcome: *o, url: String::new() }).collect(), ..Default::default() }
    }

    #[test]
    fn checks_list_what_failed_then_what_runs_then_what_passed_then_what_was_skipped() {
        use Outcome::*;
        let pr = runs(&[Passed, Skipped, Pending, Failed, Passed]);
        let names: Vec<&str> = by_outcome(&pr).iter().map(|c| c.name.as_str()).collect();
        assert_eq!(names, ["c3", "c2", "c0", "c4", "c1"]);
    }

    #[test]
    fn the_checks_row_shows_the_worst_outcome_and_nothing_without_runs() {
        use Outcome::*;
        assert_eq!(summary_outcome(&runs(&[Passed, Pending, Failed])), Some(Failed));
        assert_eq!(summary_outcome(&runs(&[Passed, Pending])), Some(Pending));
        assert_eq!(summary_outcome(&runs(&[Passed, Skipped])), Some(Passed));
        assert_eq!(summary_outcome(&runs(&[])), None);
    }

    #[test]
    fn reviewers_are_who_reviewed_then_who_is_still_asked_each_once() {
        let pr = Pr { reviews: vec![("hoang".into(), Review::Approved)], requested: vec!["hoang".into(), "linh".into()], ..Default::default() };
        assert_eq!(reviewers(&pr), [("hoang".to_string(), Review::Approved), ("linh".to_string(), Review::Required)]);
    }
}
