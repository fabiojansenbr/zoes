use super::PrSide;
use super::card_busy;
use super::hero::{code_chip, menu_item};
use git::github::{Gate, Method, Pr, PrState, base_branch};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

fn row_button(id: &'static str, label: &'static str, bg: Token, fg: Token) -> Stateful<Div> {
    div()
        .id(id)
        .flex_1()
        .h(px(36.))
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(11.))
        .bg(bg)
        .text_color(fg)
        .text_size(px(12.5))
        .font_weight(FontWeight::SEMIBOLD)
        .cursor_pointer()
        .hover(|s| s.opacity(0.88))
        .active(|s| s.opacity(0.76))
        .child(label)
}

impl PrSide {
    /// The bar pinned under the PR: merge an open PR, mark a draft ready, or decide a merged one's worktree.
    pub(crate) fn merge_bar(&self, tree: &str, pr: &Pr, cx: &mut Context<Self>) -> Option<Div> {
        let bar = div().flex_none().pt(px(12.)).px(px(16.)).pb(px(14.)).bg(CARD).border_t_1().border_color(SEPARATOR);
        let busy = card_busy(self.busy.as_ref(), self.composing.as_deref(), tree);
        match pr.state {
            PrState::Merged if self.frame.deletable && !self.track.kept(tree) => {
                let (keep, delete) = (tree.to_string(), tree.to_string());
                let text = div()
                    .mb(px(8.))
                    .flex()
                    .items_center()
                    .gap(px(4.))
                    .text_size(px(12.))
                    .line_height(px(18.))
                    .text_color(TEXT_2)
                    .whitespace_nowrap()
                    .child("Merged into")
                    .child(code_chip(base_branch(&pr.base).to_string()))
                    .child(". Delete its worktree?");
                let row = div()
                    .flex()
                    .gap(px(8.))
                    .child(
                        row_button("pr-delete-tree", "Delete worktree", FAILED_BG, FAILED_TEXT)
                            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.delete_merged(&delete, cx))),
                    )
                    .child(row_button("pr-keep", "Keep", FILL_2, TEXT).font_weight(FontWeight::MEDIUM).on_click(cx.listener(
                        move |this, _: &ClickEvent, _, cx| {
                            this.track.keep(&keep);
                            cx.notify();
                        },
                    )));
                Some(bar.child(text).child(row))
            }
            PrState::Open if pr.draft => {
                let lead = match busy {
                    Some(_) => spinner("pr-readying", 14., ON_TEXT).into_any_element(),
                    None => icon("pull-request", 14., ON_TEXT).into_any_element(),
                };
                let button = div()
                    .id("pr-ready")
                    .w_full()
                    .h(px(36.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .gap(px(7.))
                    .rounded(px(10.))
                    .bg(TEXT)
                    .text_color(ON_TEXT)
                    .text_size(px(12.5))
                    .font_weight(FontWeight::SEMIBOLD)
                    .child(lead)
                    .child(busy.unwrap_or("Ready for review"))
                    .when(busy.is_some(), |d| d.opacity(0.45))
                    .when(busy.is_none(), |d| {
                        d.cursor_pointer()
                            .hover(|s| s.opacity(0.88))
                            .active(|s| s.opacity(0.76))
                            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.mark_ready(cx)))
                    });
                Some(bar.child(button))
            }
            PrState::Open => {
                let ready = pr.gate() == Gate::Ready && busy.is_none();
                let after = self.frame.deletable.then(|| {
                    div()
                        .id("pr-delete-after")
                        .h(px(22.))
                        .mt(px(10.))
                        .flex()
                        .items_center()
                        .justify_between()
                        .cursor_pointer()
                        .text_size(px(12.))
                        .text_color(TEXT_2)
                        .child("Delete the worktree after merging")
                        .child(ui::toggle("pr-delete-after-switch", self.track.delete_after))
                        .on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
                            this.track.toggle_delete_after();
                            cx.notify();
                        }))
                });
                Some(bar.child(self.split(ready, busy, cx)).children(after))
            }
            _ => None,
        }
    }

    /// Merge with the chosen method, and the methods above it.
    fn split(&self, ready: bool, busy: Option<&'static str>, cx: &mut Context<Self>) -> Div {
        let method = self.track.method;
        let tint = |a: f32| Hsla::from(ON_TEXT).opacity(a);
        let lead = match busy {
            Some(_) => spinner("pr-merging", 14., ON_TEXT).into_any_element(),
            None => icon("merge", 14., ON_TEXT).into_any_element(),
        };
        let main = div()
            .id("pr-merge")
            .flex_1()
            .flex()
            .items_center()
            .justify_center()
            .gap(px(6.))
            .rounded_l(px(9.))
            .text_size(px(13.))
            .font_weight(FontWeight::SEMIBOLD)
            .child(lead)
            .child(busy.unwrap_or(method.label()))
            .when(ready, |d| {
                d.cursor_pointer()
                    .hover(move |s| s.bg(tint(0.12)))
                    .active(move |s| s.bg(tint(0.22)))
                    .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.merge_pr(cx)))
            });
        let chevron =
            div().id("pr-merge-methods").w(px(30.)).flex().items_center().justify_center().rounded_r(px(9.)).child(icon("chevron-up", 12., ON_TEXT)).when(
                ready,
                |d| {
                    ui::popover_trigger(
                        d.cursor_pointer().hover(move |s| s.bg(tint(0.12))).active(move |s| s.bg(tint(0.22))),
                        self.merge_menu,
                        cx.listener(|this, _: &MouseDownEvent, _, cx| {
                            this.shut_menus(cx);
                            this.merge_menu = true;
                            cx.notify();
                        }),
                    )
                },
            );
        let menu = (ready && self.merge_menu).then(|| {
            let rows = [Method::Merge, Method::Squash, Method::Rebase].into_iter().enumerate().map(|(i, m)| {
                menu_item(("pr-method", i))
                    .child(div().w(px(16.)).flex_none().children((m == method).then(|| icon("check", 13., TEXT))))
                    .child(m.label())
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        this.track.method = m;
                        this.merge_menu = false;
                        cx.notify();
                    }))
            });
            let menu = ui::pop(div().id("pr-methods"))
                .min_w(px(232.))
                .p(px(4.))
                .flex()
                .flex_col()
                .occlude()
                .on_mouse_down_out(cx.listener(|this, _: &MouseDownEvent, _, cx| this.shut_menus(cx)))
                .children(rows);
            div().absolute().right_0().bottom(px(38.)).child(deferred(ui::menu_in("pr-methods-in", menu)).with_priority(1))
        });
        div()
            .relative()
            .child(
                div()
                    .h(px(30.))
                    .flex()
                    .items_stretch()
                    .rounded(px(9.))
                    .bg(TEXT)
                    .text_color(ON_TEXT)
                    .when(!ready && busy.is_none(), |d| d.opacity(0.45))
                    .child(main)
                    .child(div().w(px(1.)).flex_none().bg(tint(0.26)))
                    .child(chevron),
            )
            .children(menu)
    }
}
