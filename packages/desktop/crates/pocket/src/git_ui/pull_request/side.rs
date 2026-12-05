use super::timeline::said;
use super::{Branch, NoPr, PrSide, PrView, SLIDE, commits, flipped};
use crate::desktop::chrome::empty;
use git::github::{Pr, base_branch};
use gpui_kit::base::ElementExt as _;
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::time::{Duration, Instant};
use theme::*;

/// Room under the Overview so its last row scrolls clear of the floating merge card.
const BAR_CLEARANCE: f32 = 148.;

pub(super) fn icon_button(id: impl Into<ElementId>, glyph: impl IntoElement) -> Stateful<Div> {
    div()
        .id(id)
        .size(px(28.))
        .flex()
        .flex_none()
        .items_center()
        .justify_center()
        .rounded(px(8.))
        .cursor_pointer()
        .hover(|s| s.bg(FILL_2))
        .active(|s| s.bg(FILL_3))
        .child(glyph)
}

pub(super) fn view_top() -> Div {
    div().h(px(40.)).flex_none().pl(px(16.)).pr(px(8.)).flex().items_center().gap(px(2.)).text_size(px(12.5)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT)
}

fn empty_state(glyph: &str, title: impl Into<SharedString>) -> Div {
    div()
        .pt(px(44.))
        .pb(px(24.))
        .px(px(4.))
        .flex()
        .flex_col()
        .items_center()
        .text_center()
        .child(div().size(px(40.)).mb(px(14.)).flex().items_center().justify_center().rounded_full().bg(FILL_2).child(icon(glyph, 16., TEXT_2)))
        .child(div().text_size(px(12.5)).line_height(px(17.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(title.into()))
}

impl PrSide {
    /// The worktree's pull request: the composer while one is written, else the PR with its Conversation beside it, else how to open one.
    fn pr_side(&self, cx: &mut Context<Self>) -> Div {
        let panel = div().flex_1().min_h_0().flex().flex_col();
        let Some(repo) = self.frame.branch.clone() else {
            return panel.child(empty("Not a git repository."));
        };
        if let Some(composer) = self.pr_composer(&repo, cx) {
            return panel
                .child(self.pr_actions(cx).h(px(40.)).px(px(8.)).justify_end())
                .child(div().id("pr-side").flex_1().min_h_0().overflow_y_scroll().child(composer));
        }
        let Some((tree, pr)) = self.shown_pr() else {
            return panel
                .child(view_top().child(div().flex_1().child("Pull request")).child(self.pr_actions(cx)))
                .child(div().id("pr-side").flex_1().min_h_0().overflow_y_scroll().px(px(16.)).flex().flex_col().justify_center().child(self.no_pr(&repo, cx)));
        };
        let (view, flips) = (self.track.view, self.track.flips("view"));
        let sliding = self.track.sliding(Instant::now());
        let to_conversation = view == PrView::Conversation;
        // How far toward the Conversation the views have slid, as `t` runs from the last view to this one.
        let toward_conversation = move |t: f32| if to_conversation { t } else { 1. - t };
        let pane = || div().absolute().top_0().bottom_0().w_full().flex().flex_col();
        let main = (!to_conversation || sliding).then(|| {
            let bar = self.merge_bar(tree, pr, cx);
            let content = pane()
                .child(
                    div()
                        .id("pr-main")
                        .flex_1()
                        .min_h_0()
                        .overflow_y_scroll()
                        .track_scroll(&self.main_scroll)
                        .px(px(16.))
                        .pt(px(12.))
                        .pb(px(if bar.is_some() { BAR_CLEARANCE } else { 24. }))
                        .child(self.pr_main(tree, pr, &repo, cx)),
                )
                .children(bar);
            flipped(content, "pr-slide-main", flips, SLIDE.as_millis() as u64, move |d, t| d.left(relative(-toward_conversation(t))))
        });
        let conversation = (to_conversation || sliding).then(|| {
            flipped(pane().child(self.pr_conversation(tree, pr, cx)), "pr-slide-conversation", flips, SLIDE.as_millis() as u64, move |d, t| {
                d.left(relative(1. - toward_conversation(t)))
            })
        });
        panel.child(self.pr_tabs(pr, cx)).child(div().relative().flex_1().min_h_0().overflow_hidden().children(main).children(conversation))
    }

    fn pr_tabs(&self, pr: &Pr, cx: &mut Context<Self>) -> Div {
        let tabs = [(PrView::Main, "Overview"), (PrView::Conversation, "Conversation")].into_iter().map(|(view, label)| {
            let active = self.track.view == view;
            div()
                .id(if view == PrView::Main { "pr-tab-overview" } else { "pr-tab-conversation" })
                .relative()
                .h_full()
                .flex()
                .flex_none()
                .items_center()
                .gap(px(6.))
                .cursor_pointer()
                .text_size(px(13.))
                .font_weight(FontWeight::MEDIUM)
                .text_color(if active { TEXT } else { TEXT_3 })
                .hover(|s| s.text_color(TEXT))
                .child(label)
                .when(view == PrView::Conversation, |d| {
                    d.child(
                        div()
                            .px(px(6.))
                            .h(px(18.))
                            .flex()
                            .items_center()
                            .rounded_full()
                            .bg(FILL_2)
                            .text_size(px(11.5))
                            .text_color(TEXT_2)
                            .child(said(pr).to_string()),
                    )
                    .when(pr.unresolved().next().is_some(), |d| d.child(ui::dot(5., WAITING_TEXT)))
                })
                .when(active, |d| d.child(div().absolute().left_0().right_0().bottom(px(-1.)).h(px(2.)).rounded_full().bg(TEXT)))
                .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.show_view(view, cx)))
        });
        div().h(px(40.)).flex_none().px(px(16.)).flex().items_center().gap(px(20.)).border_b_1().border_color(SEPARATOR).children(tabs)
    }

    pub(super) fn pr_actions(&self, cx: &mut Context<Self>) -> Div {
        let glyph = icon("reload", 14., TEXT_2);
        let glyph = if self.frame.asking {
            glyph
                .with_animation("pr-refreshing", Animation::new(Duration::from_millis(800)).repeat(), |i, t| {
                    i.with_transformation(Transformation::rotate(radians(std::f32::consts::TAU * t)))
                })
                .into_any_element()
        } else {
            glyph.into_any_element()
        };
        let refresh = icon_button("pr-refresh", glyph)
            .tooltip(|window, cx| Tooltip::new("Refresh").build(window, cx))
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.refresh_pr(cx)));
        let open = self.shown_pr().map(|(_, pr)| {
            let url = pr.url.clone();
            icon_button("pr-open", icon("external", 14., TEXT_2))
                .tooltip(|window, cx| Tooltip::new("Open on GitHub").build(window, cx))
                .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| this.open_pr(url.clone(), window, cx)))
        });
        div().flex().flex_none().items_center().gap(px(2.)).child(refresh).children(open)
    }

    /// Why the worktree has no PR to show, with Create pull request when it can have one.
    fn no_pr(&self, repo: &Branch, cx: &mut Context<Self>) -> AnyElement {
        match self.frame.offer {
            Some(NoPr::Hint(hint)) => empty_state("terminal", hint).into_any_element(),
            None if self.frame.asking => div().into_any_element(),
            Some(NoPr::Create) | None => {
                let base = repo.base.as_deref().map(base_branch);
                let create = ui::button("pr-side-create", ui::Variant::Primary, Some("pull-request"), "Create pull request")
                    .h(px(30.))
                    .when(base.is_some(), |b| b.on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.open_pr_composer(window, cx))))
                    .when(base.is_none(), |b| b.opacity(0.5).cursor_default().tooltip(|window, cx| Tooltip::new("No base branch available").build(window, cx)));
                empty_state("pull-request", "No pull request yet")
                    .pt_0()
                    .child(
                        div()
                            .mt(px(4.))
                            .max_w_full()
                            .truncate()
                            .font_family(MONO)
                            .text_size(px(12.))
                            .text_color(TEXT_3)
                            .child(base.map_or_else(|| repo.name.clone(), |base| format!("{} → {base}", repo.name))),
                    )
                    .child(div().mt(px(4.)).text_size(px(12.5)).line_height(px(17.)).text_color(TEXT_3).child(format!("{} ahead", commits(repo.ahead))))
                    .child(div().mt(px(14.)).child(create))
                    .into_any_element()
            }
        }
    }
}

impl Render for PrSide {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let side = self.pr_side(cx);
        side.children(self.lightbox_view(window, cx)).text_selection_group(cx.entity_id())
    }
}
