use super::PrSide;
use super::hero::{code_chip, menu_item};
use super::{card_busy, merge_head};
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
        .rounded(px(12.))
        .bg(bg)
        .text_color(fg)
        .text_size(px(12.5))
        .font_weight(FontWeight::SEMIBOLD)
        .cursor_pointer()
        .hover(|s| s.opacity(0.88))
        .active(|s| s.opacity(0.76))
        .child(label)
}

/// `ui::pop` on macOS, where Metal blurs what's behind. Elsewhere nothing blurs and any see-through tint lets the Overview's text fight the card's, so it stays opaque and only takes glass's sheen, lit from the top.
fn glass_card() -> Div {
    if cfg!(target_os = "macos") {
        return ui::pop(div());
    }
    let base = Hsla::from(POPOVER);
    let lit = Hsla { l: (base.l + 0.05).min(1.), ..base };
    ui::pop(div()).bg(linear_gradient(180., linear_color_stop(lit, 0.), linear_color_stop(base, 1.)))
}

impl PrSide {
    /// The card floating over the foot of the PR: merge an open PR, mark a draft ready, or decide a merged one's worktree.
    pub(crate) fn merge_bar(&self, tree: &str, pr: &Pr, cx: &mut Context<Self>) -> Option<Div> {
        let bar = glass_card()
            .absolute()
            .left(px(12.))
            .right(px(12.))
            .bottom(px(12.))
            .rounded(px(18.))
            .pt(px(14.))
            .px(px(14.))
            .pb(px(12.))
            .block_mouse_except_scroll();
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
                    .rounded(px(12.))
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
                let (glyph, title, tone, why) = merge_head(pr);
                let head = div()
                    .mb(px(10.))
                    .flex()
                    .items_center()
                    .gap(px(6.))
                    .text_size(px(12.5))
                    .child(icon(glyph, 14., tone))
                    .child(div().flex_none().font_weight(FontWeight::SEMIBOLD).text_color(tone).child(title))
                    .child(div().flex_1().min_w_0().truncate().text_right().text_color(TEXT_3).child(why));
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
                        .child(div().flex().items_center().gap(px(6.)).child(icon("trash", 13., TEXT_3)).child("Delete the worktree after merging"))
                        .child(ui::toggle("pr-delete-after-switch", self.track.delete_after))
                        .on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
                            this.track.toggle_delete_after();
                            cx.notify();
                        }))
                });
                Some(bar.child(head).child(self.split(ready, busy, cx)).children(after))
            }
            _ => None,
        }
    }

    /// Merge with the chosen method, and the methods above it.
    fn split(&self, ready: bool, busy: Option<&'static str>, cx: &mut Context<Self>) -> Div {
        let method = self.track.method;
        let tint = |a: f32| Hsla::from(ON_TEXT).opacity(a);
        let (fill, ink) = if ready || busy.is_some() { (TEXT, ON_TEXT) } else { (FILL_2, TEXT_3) };
        let lead = match busy {
            Some(_) => spinner("pr-merging", 14., ink).into_any_element(),
            None => icon("merge", 14., ink).into_any_element(),
        };
        let main = div()
            .id("pr-merge")
            .flex_1()
            .flex()
            .items_center()
            .justify_center()
            .gap(px(6.))
            .rounded_l(px(12.))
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
            div().id("pr-merge-methods").w(px(40.)).flex().items_center().justify_center().rounded_r(px(12.)).child(icon("chevron-up", 12., ink)).when(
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
            div().absolute().right_0().bottom(px(44.)).child(deferred(ui::menu_in("pr-methods-in", menu)).with_priority(1))
        });
        div()
            .relative()
            .child(
                div()
                    .h(px(36.))
                    .flex()
                    .items_stretch()
                    .rounded(px(12.))
                    .bg(fill)
                    .text_color(ink)
                    .child(main)
                    .child(div().w(px(1.)).my(px(8.)).flex_none().bg(Hsla::from(ink).opacity(0.26)))
                    .child(chevron),
            )
            .children(menu)
    }
}
