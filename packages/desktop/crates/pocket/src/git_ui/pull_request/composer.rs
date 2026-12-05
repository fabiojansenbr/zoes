use super::{Branch, PrEvent, PrSide, commits};
use crate::chat::markdown;
use git::github::base_branch;
use gpui_kit::base::text::TextView;
use gpui_kit::component::Size as ControlSize;
use gpui_kit::component::input::{Input, Textarea};
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::sync::Arc;
use theme::*;
use ui::Variant;
use ui::nested_scroll::{Wheeled, inner_wheel, outer_wheel};

#[derive(Default)]
pub(super) struct Composer {
    pub(super) missing_title: bool,
    pub(super) preview_height: Option<Pixels>,
    pub(super) scroll: ScrollHandle,
    wheeled: Wheeled,
    preview_scroll: ScrollHandle,
    preview_wheeled: Wheeled,
}

fn field(focused: bool, invalid: bool) -> Div {
    let border = if invalid {
        FAILED
    } else if focused {
        TEXT_3
    } else {
        SEPARATOR_STRONG
    };
    div().px(px(10.)).py(px(7.)).rounded(px(8.)).bg(FILL_1).border_1().border_color(border)
}

fn focusable(control: Stateful<Div>) -> Stateful<Div> {
    control.tab_index(0).border_1().border_color(transparent_black()).focus_visible(|s| s.border_color(TEXT_3))
}

impl PrSide {
    /// The PR about to open for the worktree on screen: its title and description, who wrote them, and Draft.
    pub(super) fn pr_composer(&self, repo: &Branch, window: &Window, cx: &mut Context<Self>) -> Option<Div> {
        let base = base_branch(repo.base.as_deref().filter(|_| self.composing == self.frame.tree)?);
        let busy = self.busy.as_ref().is_some_and(|(tree, _)| self.composing.as_ref() == Some(tree));
        let header = div()
            .flex_none()
            .px(px(14.))
            .pt(px(8.))
            .pb(px(10.))
            .border_b_1()
            .border_color(SEPARATOR)
            .child(
                div()
                    .flex()
                    .items_center()
                    .justify_between()
                    .child(div().text_size(px(13.)).text_color(TEXT).font_weight(FontWeight::SEMIBOLD).child("Create pull request"))
                    .child(self.pr_actions(cx)),
            )
            .child(
                div()
                    .id("pr-composer-branches")
                    .flex()
                    .gap(px(6.))
                    .items_center()
                    .text_size(px(12.))
                    .font_family(MONO)
                    .child(div().min_w_0().truncate().text_color(TEXT).child(repo.name.clone()))
                    .child(div().flex_none().child(icon("arrow-right", 11., TEXT_4)))
                    .child(div().flex_none().max_w(relative(0.5)).truncate().text_color(TEXT_2).child(base.to_string()))
                    .tooltip({
                        let route = format!("{} → {base}", repo.name);
                        move |window, cx| Tooltip::new(route.clone()).build(window, cx)
                    }),
            );
        let missing_title = self.composer.missing_title;
        let title = div()
            .flex()
            .flex_col()
            .gap(px(6.))
            .child(ui::field_label("Title"))
            .child(
                field(self.title.read(cx).focus_handle(cx).is_focused(window), missing_title)
                    .py_0()
                    .child(Input::new(&self.title).aria_label("Title").appearance(false).p_0().h(px(30.)).text_size(px(13.))),
            )
            .children(missing_title.then(|| {
                div().id("pr-title-error").role(Role::Alert).text_size(px(12.)).text_color(FAILED_TEXT).child("Add a title to create the pull request.")
            }));
        let error = self.error.clone().map(|message| {
            div()
                .id("pr-composer-error")
                .role(Role::Alert)
                .flex()
                .items_start()
                .gap(px(6.))
                .text_size(px(12.))
                .text_color(FAILED_TEXT)
                .child(div().flex_none().child(icon("warning", 12., FAILED_TEXT)))
                .child(div().min_w_0().child(message))
        });
        let fields = div()
            .id("pr-composer-fields")
            .flex_1()
            .min_h_0()
            .overflow_y_scroll()
            .track_scroll(&self.composer.scroll)
            .on_scroll(outer_wheel(&self.composer.scroll, &self.composer.wheeled))
            .child(
                div()
                    .px(px(14.))
                    .py(px(12.))
                    .flex()
                    .flex_col()
                    .gap(px(10.))
                    .child(title)
                    .child(self.pr_description(window, cx))
                    .children(self.pr_writer(repo.ahead, busy, cx))
                    .children(error),
            );
        Some(div().flex_1().min_h_0().flex().flex_col().child(header).child(fields).child(self.pr_composer_actions(busy, cx)))
    }

    fn pr_description(&self, window: &Window, cx: &mut Context<Self>) -> Div {
        let preview = self.composer.preview_height.is_some();
        let mode = focusable(ui::button("pr-description-mode", Variant::Ghost, None, if preview { "Edit" } else { "Preview" }))
            .h(px(22.))
            .px(px(5.))
            .rounded(px(5.))
            .text_size(px(12.))
            .when(self.writing, |d| d.tab_stop(false).opacity(0.5).cursor_default())
            .when(!self.writing, |d| {
                d.on_click(cx.listener(move |this, _: &ClickEvent, window, cx| {
                    if preview {
                        this.composer.preview_height = None;
                        this.body.update(cx, |s, cx| s.focus(window, cx));
                    } else {
                        // Textarea reports its viewport without the component padding.
                        let height = this.body.read(cx).input_bounds().size.height + 2. * ControlSize::default().input_py();
                        this.composer.preview_height = Some(height);
                        this.composer.preview_scroll.set_offset(point(px(0.), px(0.)));
                    }
                    cx.notify();
                }))
            });
        let header = div()
            .flex()
            .items_center()
            .gap(px(6.))
            .child(ui::field_label("Description"))
            .child(div().text_size(px(11.5)).text_color(TEXT_3).child("Optional"))
            .child(div().flex_1())
            .child(mode);
        let content = if let Some(height) = self.composer.preview_height {
            field(false, false).child(self.pr_description_preview(height, cx))
        } else {
            field(self.body.read(cx).focus_handle(cx).is_focused(window), false)
                .child(Textarea::new(&self.body).aria_label("Description (optional)").appearance(false).p_0().text_size(px(13.)).line_height(px(18.)))
        };
        div().flex().flex_col().gap(px(4.)).child(header).child(content)
    }

    fn pr_description_preview(&self, height: Pixels, cx: &Context<Self>) -> Stateful<Div> {
        let source = self.body.read(cx).value().to_string();
        let preview = if source.trim().is_empty() {
            div().text_size(px(13.)).text_color(TEXT_3).child("Nothing to preview").into_any_element()
        } else {
            let open: markdown::Open = Arc::new(|url, press, _, cx| {
                if press == markdown::Press::Follow {
                    cx.open_url(url);
                }
            });
            markdown::block(TextView::markdown("pr-description-markdown", source), open).text_size(px(13.)).line_height(px(18.)).into_any_element()
        };
        let scroll = self.composer.preview_scroll.clone();
        focusable(div().id("pr-description-preview"))
            .role(Role::Group)
            .aria_label("Description preview")
            .h(height)
            .px(ControlSize::default().input_px())
            .py(ControlSize::default().input_py())
            .min_w_0()
            .overflow_y_scroll()
            .track_scroll(&scroll)
            .on_scroll(inner_wheel(&scroll, &self.composer.preview_wheeled, &self.composer.wheeled))
            .on_key_down(move |event, window, cx| {
                let offset = scroll.offset().y;
                let delta = match event.keystroke.key.as_str() {
                    "up" => px(18.),
                    "down" => -px(18.),
                    "pageup" => height,
                    "pagedown" => -height,
                    "home" => -offset,
                    "end" => -scroll.max_offset().y - offset,
                    _ => return,
                };
                scroll.set_offset(point(px(0.), (offset + delta).clamp(-scroll.max_offset().y, px(0.))));
                cx.stop_propagation();
                window.refresh();
            })
            .child(preview)
    }

    fn pr_writer(&self, ahead: usize, busy: bool, cx: &mut Context<Self>) -> Option<Div> {
        self.frame.ai.then(|| {
            let agent = self.frame.writer;
            let note = div().flex().items_center().gap(px(6.)).text_size(px(12.)).text_color(TEXT_3);
            if self.writing {
                note.child(spinner("pr-writing", 12., TEXT_3)).child(div().min_w_0().truncate().child(format!("{agent} is writing…")))
            } else {
                note.child(
                    div()
                        .flex_1()
                        .min_w_0()
                        .flex()
                        .items_start()
                        .gap(px(5.))
                        .child(div().flex_none().child(icon("sparkle", 12., TEXT_3)))
                        .child(div().min_w_0().child(format!("Written by {agent} from {}", commits(ahead)))),
                )
                .child(
                    focusable(ui::link("pr-rewrite", "Regenerate"))
                        .text_size(px(12.))
                        .when(busy, |d| d.tab_stop(false).opacity(0.5).cursor_default())
                        .when(!busy, |d| d.on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.write_pr(window, cx)))),
                )
            }
        })
    }

    fn pr_composer_actions(&self, busy: bool, cx: &mut Context<Self>) -> Div {
        let draft = self.frame.draft;
        let draft_choice = focusable(ui::control(div().id("pr-draft")))
            .role(Role::CheckBox)
            .aria_label("Draft")
            .aria_toggled(if draft { Toggled::True } else { Toggled::False })
            .h(px(32.))
            .flex_none()
            .flex()
            .items_center()
            .gap(px(6.))
            .rounded(px(4.))
            .text_size(px(12.))
            .text_color(TEXT_2)
            .child(ui::checkbox(draft))
            .child("Draft")
            .when(busy, |d| d.tab_stop(false).opacity(0.5))
            .when(!busy, |d| {
                d.cursor_pointer().hover(|s| s.text_color(TEXT)).on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(PrEvent::SetDraft(!draft))))
            });
        let cancel = focusable(ui::button("pr-cancel", Variant::Secondary, None, "Cancel"))
            .when(busy, |d| d.tab_stop(false).opacity(0.5).cursor_default())
            .when(!busy, |d| d.on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.close_composer(window, cx))));
        let label = if busy {
            "Creating…"
        } else if draft {
            "Create draft PR"
        } else {
            "Create PR"
        };
        let ready = !busy && !self.writing;
        let create = focusable(ui::button(
            "pr-create",
            Variant::Primary,
            None,
            div().flex().items_center().gap(px(6.)).children(busy.then(|| spinner("pr-creating", 12., ON_PRIMARY))).child(label),
        ))
        .when(!ready, |d| d.tab_stop(false).opacity(if busy { 0.7 } else { 0.4 }).cursor_default())
        .when(ready, |d| d.on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.create_pr(window, cx))));
        div()
            .flex_none()
            .px(px(14.))
            .py(px(10.))
            .border_t_1()
            .border_color(SEPARATOR)
            .flex()
            .flex_wrap()
            .items_center()
            .justify_between()
            .gap(px(6.))
            .child(draft_choice)
            .child(div().flex().items_center().gap(px(6.)).child(cancel).child(create))
    }
}
