use super::PrSide;
use super::hero::menu_item;
use super::{FixAction, card_busy, fix_action, merge_head};
use git::github::{Gate, Method, Pr, PrState, base_branch};
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

fn row_button(id: &'static str, label: &'static str, bg: Token, fg: Token) -> Stateful<Div> {
    div()
        .id(id)
        .flex_none()
        .h(px(34.))
        .px(px(14.))
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(9.))
        .bg(bg)
        .text_color(fg)
        .font_weight(FontWeight::MEDIUM)
        .cursor_pointer()
        .hover(|s| s.opacity(0.88))
        .active(|s| s.opacity(0.76))
        .child(label)
}

fn head(glyph: &str, title: &'static str, tone: Token, why: String) -> Div {
    div()
        .min_w_0()
        .flex()
        .items_center()
        .gap(px(7.))
        .text_size(px(12.5))
        .text_color(TEXT_2)
        .whitespace_nowrap()
        .child(icon(glyph, 14., tone))
        .child(div().flex_none().font_weight(FontWeight::SEMIBOLD).text_color(tone).child(title))
        .child(div().min_w_0().truncate().child(why))
}

impl PrSide {
    /// The buttons under the PR's properties: merge an open PR, mark a draft ready, or decide a merged one's worktree.
    pub(crate) fn merge_bar(&self, tree: &str, pr: &Pr, cx: &mut Context<Self>) -> Option<Div> {
        let bar = div().mt(px(12.)).flex().flex_col().gap(px(8.)).text_size(px(13.));
        let busy = card_busy(self.busy.as_ref(), self.composing.as_deref(), tree);
        match pr.state {
            PrState::Merged => {
                let head = head("merge", "Merged", MERGED_TEXT, format!("into {}", base_branch(&pr.base)));
                let row = (self.frame.deletable && !self.track.kept(tree)).then(|| {
                    let (keep, delete) = (tree.to_string(), tree.to_string());
                    div()
                        .flex()
                        .gap(px(8.))
                        .child(
                            row_button("pr-delete-tree", "Delete worktree", FAILED_BG, FAILED_TEXT)
                                .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.delete_merged(&delete, cx))),
                        )
                        .child(row_button("pr-keep", "Keep", FILL_2, TEXT).on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                            this.track.keep(&keep);
                            cx.notify();
                        })))
                });
                Some(bar.child(head).children(row))
            }
            PrState::Open if pr.draft => {
                let lead = match busy {
                    Some(_) => spinner("pr-readying", 14., ON_TEXT).into_any_element(),
                    None => icon("pull-request", 14., ON_TEXT).into_any_element(),
                };
                let button = div()
                    .id("pr-ready")
                    .h(px(34.))
                    .px(px(14.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .gap(px(7.))
                    .rounded(px(9.))
                    .bg(TEXT)
                    .text_color(ON_TEXT)
                    .font_weight(FontWeight::MEDIUM)
                    .child(lead)
                    .child(busy.unwrap_or("Ready for review"))
                    .when(busy.is_some(), |d| d.opacity(0.45))
                    .when(busy.is_none(), |d| {
                        d.cursor_pointer()
                            .hover(|s| s.opacity(0.88))
                            .active(|s| s.opacity(0.76))
                            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.mark_ready(cx)))
                    });
                Some(bar.child(div().flex().child(button)))
            }
            PrState::Open => {
                let ready = pr.gate() == Gate::Ready && busy.is_none();
                let action = fix_action(pr, self.track.fixing(tree, pr).as_ref(), self.frame.observe_only);
                let held = (!ready && busy.is_none()).then(|| {
                    let (_, title, _, why) = merge_head(pr);
                    if why.is_empty() { title.to_string() } else { format!("{title}: {why}") }
                });
                let row = div()
                    .flex()
                    .flex_wrap()
                    .items_center()
                    .gap(px(8.))
                    .child(self.split(ready, busy, held, action.count() == 0, cx))
                    .children(self.fix_button(action, cx));
                Some(bar.child(row))
            }
            _ => None,
        }
    }

    fn fix_button(&self, action: FixAction, cx: &mut Context<Self>) -> Option<Stateful<Div>> {
        let base = |id: &'static str, glyph: &'static str, label: String, primary: bool| {
            let (fill, ink) = if primary { (TEXT, ON_TEXT) } else { (FILL_2, TEXT) };
            div()
                .id(id)
                .flex_none()
                .h(px(34.))
                .px(px(14.))
                .flex()
                .items_center()
                .gap(px(7.))
                .rounded(px(9.))
                .bg(fill)
                .text_color(ink)
                .font_weight(FontWeight::MEDIUM)
                .whitespace_nowrap()
                .cursor_pointer()
                .hover(|s| s.opacity(0.88))
                .active(|s| s.opacity(0.76))
                .child(icon(glyph, 14., ink))
                .child(label)
        };
        match action {
            FixAction::None => None,
            FixAction::InHand => Some(
                base("pr-open-session", "comment", "Open session".into(), false).on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.open_session(cx))),
            ),
            FixAction::Send { ref why, .. } => {
                let n = action.count();
                let label = format!("Send {n} {} to agent", if n == 1 { "fix" } else { "fixes" });
                let why = why.clone();
                Some(
                    base("pr-fix-all", "agent", label, true)
                        .tooltip(move |window, cx| Tooltip::new(why.clone()).build(window, cx))
                        .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.send_action(&action, cx))),
                )
            }
        }
    }

    /// Merge with the chosen method, and the methods under it; `held` says why it can't yet. Filled once ready with nothing left to fix.
    fn split(&self, ready: bool, busy: Option<&'static str>, held: Option<String>, nothing_to_fix: bool, cx: &mut Context<Self>) -> Div {
        let method = self.track.method;
        let filled = (ready && nothing_to_fix) || busy.is_some();
        let tint = move |a: f32| if filled { Hsla::from(ON_TEXT).opacity(a) } else { Hsla::from(TEXT).opacity(a * 0.5) };
        let (fill, ink) = if filled { (TEXT, ON_TEXT) } else { (FILL_2, TEXT_2) };
        let glyph = |name: &str, group: &'static str| icon(name, 14., ink).when(!filled, |i| i.group_hover(group, |s| s.text_color(TEXT)));
        let cell = |id: &'static str| div().id(id).group(id).h_full().flex().items_center().justify_center().when(!filled, |d| d.hover(|s| s.text_color(TEXT)));
        let lead = match busy {
            Some(_) => spinner("pr-merging", 14., ink).into_any_element(),
            None => glyph("merge", "pr-merge").into_any_element(),
        };
        let main = cell("pr-merge")
            .flex_1()
            .px(px(14.))
            .gap(px(7.))
            .rounded_l(px(9.))
            .child(lead)
            .child(busy.unwrap_or(method.label()))
            .when_some(held, |d, held| d.tooltip(move |window, cx| Tooltip::new(held.clone()).build(window, cx)));
        let main = main.when(ready, |d| {
            d.cursor_pointer()
                .hover(move |s| s.bg(tint(0.12)))
                .active(move |s| s.bg(tint(0.22)))
                .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.merge_pr(cx)))
        });
        let chevron = cell("pr-merge-methods").w(px(36.)).rounded_r(px(9.)).child(glyph("chevron-up", "pr-merge-methods")).when(busy.is_none(), |d| {
            ui::popover_trigger(
                d.cursor_pointer().hover(move |s| s.bg(tint(0.12))).active(move |s| s.bg(tint(0.22))),
                self.merge_menu,
                cx.listener(|this, _: &MouseDownEvent, _, cx| {
                    this.shut_menus(cx);
                    this.merge_menu = true;
                    cx.notify();
                }),
            )
        });
        let menu = (busy.is_none() && self.merge_menu).then(|| {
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
            div().absolute().left_0().top(px(38.)).child(deferred(ui::menu_in("pr-methods-in", menu)).with_priority(1))
        });
        let divider = if filled { Hsla::from(ink).opacity(0.26) } else { SEPARATOR.into() };
        div()
            .relative()
            .flex_none()
            .child(
                div()
                    .h(px(34.))
                    .flex()
                    .items_center()
                    .rounded(px(9.))
                    .bg(fill)
                    .text_color(ink)
                    .font_weight(FontWeight::MEDIUM)
                    .child(main)
                    .child(div().w(px(1.)).h(px(18.)).flex_none().bg(divider))
                    .child(chevron),
            )
            .children(menu)
    }
}
