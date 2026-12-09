use super::PrSide;
use super::body::body_view;
use super::comments::Shown;
use super::timeline::{Entry, timeline};
use super::{CLIP, Length, opening, record_height};
use crate::chat::markdown;
use crate::util::{ago, now_ms};
use git::github::{Pr, Review};
use gpui_kit::base::text::TextView;
use gpui_kit::component::input::Textarea;
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::cell::RefCell;
use std::collections::HashMap;
use std::rc::Rc;
use std::sync::Arc;
use std::time::Duration;
use theme::*;

/// A conversation entry; its hover actions show while the pointer is on it.
fn said_row(id: impl Into<ElementId>, group: SharedString) -> Stateful<Div> {
    div().id(id).group(group).flex_none()
}

/// A face in the left gutter, with what its owner said beside it.
pub(super) fn gutter(face: Div, said: Vec<AnyElement>) -> Div {
    div().flex().items_start().gap(px(10.)).child(face).child(div().flex_1().min_w_0().flex().flex_col().gap(px(6.)).children(said))
}

/// The name, then what they did and when; clicking it folds what follows. `hidden` hints at what a folded one keeps out of sight.
pub(super) fn who(id: impl Into<ElementId>, author: &str, what: String, hidden: Option<Div>) -> Stateful<Div> {
    div()
        .id(id)
        .min_w_0()
        .h(px(20.))
        .mx(px(-4.))
        .px(px(4.))
        .flex()
        .items_center()
        .gap(px(6.))
        .rounded(px(6.))
        .cursor_pointer()
        .hover(|s| s.bg(FILL_1))
        .active(|s| s.bg(FILL_3))
        .text_size(px(12.5))
        .text_color(TEXT_3)
        .whitespace_nowrap()
        .when(hidden.is_some(), |d| d.flex_1())
        .child(div().flex_none().font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(author.to_string()))
        .child(div().min_w_0().truncate().child(what))
        .children(hidden)
}

/// None in dark: the panel is clear over the window's glass, which no solid colour matches.
pub(super) fn fade_into(over: Option<Token>) -> Option<Hsla> {
    let panel = Hsla::from(WINDOW).blend(SIDE.into());
    (!is_dark()).then(|| over.map_or(panel, |o| panel.blend(o.into())))
}

/// A height is known only once painted, so a change asks for another frame to draw from it.
fn measured(heights: &Rc<RefCell<HashMap<String, f32>>>, key: String, content: Div) -> Div {
    let heights = heights.clone();
    let probe = canvas(
        move |b, window, _| {
            if record_height(&heights, &key, f32::from(b.size.height)) {
                window.request_animation_frame();
            }
        },
        |_, _, _, _| {},
    );
    content.relative().child(probe.absolute().inset_0())
}

/// The first line of what was said, as a folded card's hint of it.
fn first_line(body: &str) -> &str {
    body.lines().map(|l| l.trim_start_matches(['#', '>', '-', '*', ' ']).trim()).find(|l| !l.is_empty()).unwrap_or_default()
}

pub(super) fn gist(body: &str) -> Div {
    div().flex_1().min_w_0().ml(px(2.)).truncate().text_color(TEXT_3).child(first_line(body).to_string())
}

fn did(r: Review) -> &'static str {
    match r {
        Review::Approved => "approved",
        Review::ChangesRequested => "requested changes",
        _ => "commented",
    }
}

pub(super) fn hover_button(id: impl Into<ElementId>, glyph: &'static str, label: &'static str) -> Stateful<Div> {
    div()
        .id(id)
        .size(px(26.))
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(8.))
        .cursor_pointer()
        .hover(|s| s.bg(FILL_2))
        .active(|s| s.bg(FILL_3))
        .child(icon(glyph, 14., TEXT_3))
        .tooltip(move |window, cx| Tooltip::new(label).build(window, cx))
}

pub(super) fn hover_actions(group: SharedString, buttons: Vec<Stateful<Div>>) -> Option<Div> {
    (!buttons.is_empty()).then(|| {
        div()
            .absolute()
            .right(px(-2.))
            .top_0()
            .bottom_0()
            .flex()
            .items_center()
            .rounded(px(8.))
            .bg(WINDOW_SOLID)
            .opacity(0.)
            .group_hover(group, |s| s.opacity(1.))
            .children(buttons)
    })
}

pub(super) fn thread_button(id: impl Into<ElementId>, label: impl Into<SharedString>) -> Stateful<Div> {
    div()
        .id(id)
        .h(px(28.))
        .px(px(8.))
        .flex()
        .flex_none()
        .items_center()
        .rounded(px(8.))
        .cursor_pointer()
        .text_size(px(12.5))
        .font_weight(FontWeight::MEDIUM)
        .text_color(TEXT_2)
        .hover(|s| s.bg(FILL_2).text_color(TEXT))
        .active(|s| s.bg(FILL_3))
        .child(label.into())
}

pub(super) fn button(id: impl Into<ElementId>, label: impl Into<SharedString>, primary: bool) -> Stateful<Div> {
    let b = div()
        .id(id)
        .h(px(30.))
        .px(px(12.))
        .flex()
        .flex_none()
        .items_center()
        .justify_center()
        .gap(px(7.))
        .rounded(px(10.))
        .cursor_pointer()
        .text_size(px(12.))
        .whitespace_nowrap()
        .child(label.into());
    if primary {
        b.bg(TEXT).text_color(ON_TEXT).font_weight(FontWeight::SEMIBOLD).hover(|s| s.opacity(0.88)).active(|s| s.opacity(0.76))
    } else {
        b.bg(FILL_2).text_color(TEXT).font_weight(FontWeight::MEDIUM).hover(|s| s.bg(FILL_3)).active(|s| s.bg(FILL_4))
    }
}

pub(super) fn field(min: f32) -> Div {
    div().min_h(px(min)).px(px(10.)).py(px(8.)).rounded(px(10.)).border_1().border_color(SEPARATOR_STRONG).bg(WELL).text_size(px(12.5)).line_height(px(17.))
}

pub(super) fn key_hint(what: &str) -> Div {
    div().mr_auto().text_size(px(11.)).text_color(TEXT_3).whitespace_nowrap().child(format!("{} to {what}", ui::os_keys("⌘↩")))
}

pub(super) fn fade_in<E: IntoElement + Styled + 'static>(id: &'static str, e: E) -> AnimationElement<E> {
    e.with_animation(id, Animation::new(Duration::from_millis(150)).with_easing(ui::ease::css_ease()), |d, t| d.opacity(t))
}

impl PrSide {
    /// The Conversation: what was said on the PR in time order, each review with its threads, then a box to say more.
    pub(crate) fn pr_conversation(&self, tree: &str, pr: &Pr, cx: &mut Context<Self>) -> Div {
        let all = self.track.all;
        let unresolved = pr.unresolved().count();
        let shown = self.shown(tree, pr);
        let entries: Vec<AnyElement> = timeline(pr, all).into_iter().rev().enumerate().map(|(k, e)| self.pr_entry(k, e, &shown, cx)).collect();
        let quiet = entries.is_empty().then(|| {
            let text = if !all && !pr.threads.is_empty() { "All conversations resolved" } else { "Nothing said yet" };
            div().pt(px(28.)).pb(px(4.)).text_center().text_size(px(12.5)).text_color(TEXT_2).child(text)
        });
        div()
            .flex_1()
            .min_h_0()
            .flex()
            .flex_col()
            .child(div().flex_none().px(px(15.)).pt(px(10.)).child(self.thread_filter(all, unresolved, pr.threads.len(), cx)))
            .child(
                div()
                    .id("pr-conversation")
                    .flex_1()
                    .min_h_0()
                    .overflow_y_scroll()
                    .track_scroll(&self.conversation_scroll)
                    .px(px(15.))
                    .py(px(12.))
                    .flex()
                    .flex_col()
                    .gap(px(16.))
                    .children(entries)
                    .children(quiet)
                    .child(self.pr_comment_box(tree, cx)),
            )
    }

    /// `body` cut to `clip` tall under a fade, with Show more; it grows to its full height as it opens.
    pub(super) fn clipped(&self, key: &str, clip: f32, body: Div, fade: Option<Hsla>, cx: &mut Context<Self>) -> Div {
        let track = &self.track;
        let (length, whole) = (track.length(key, clip), track.whole(key));
        let shown = div().child(measured(&track.heights, key.to_string(), body)).with_spring(
            SharedString::from(format!("pr-more:{key}")),
            SpringAnimation::new(SPRING).to(whole),
            move |d, t| match length {
                Length::Short => d,
                _ if t.0 >= 1. => d,
                // Unmeasured clips too, so a long body never shows whole for a frame.
                Length::Unmeasured => d.max_h(px(clip)).overflow_hidden(),
                Length::Long(_) if t.0 <= 0. => {
                    let fade = fade.map(|bg| {
                        div().absolute().bottom_0().left_0().right_0().h(px(48.)).bg(linear_gradient(
                            180.,
                            linear_color_stop(bg.opacity(0.), 0.),
                            linear_color_stop(bg, 1.),
                        ))
                    });
                    d.relative().max_h(px(clip)).overflow_hidden().children(fade)
                }
                Length::Long(full) => d.h(px(clip + (full - clip) * t.0)).overflow_hidden(),
            },
        );
        let key = key.to_string();
        let more = matches!(length, Length::Long(_)).then(|| {
            div().flex().child(
                div()
                    .id(SharedString::from(format!("pr-more-toggle:{key}")))
                    .h(px(30.))
                    .mt(px(2.))
                    .ml(px(-8.))
                    .px(px(8.))
                    .flex()
                    .items_center()
                    .gap(px(4.))
                    .rounded(px(8.))
                    .cursor_pointer()
                    .hover(|s| s.bg(FILL_2))
                    .active(|s| s.bg(FILL_3))
                    .text_size(px(12.5))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(TEXT)
                    .child(if whole { "Show less" } else { "Show more" })
                    .child(icon(if whole { "chevron-up" } else { "chevron-down" }, 13., TEXT))
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        this.track.toggle_whole(&key);
                        cx.notify();
                    })),
            )
        });
        div().flex().flex_col().child(shown).children(more)
    }

    pub(super) fn folding(&self, key: &str, content: Div) -> AnyElement {
        let track = &self.track;
        let measure = format!("{key}/fold");
        let full = track.height(&measure);
        div()
            .child(measured(&track.heights, measure, content))
            .with_spring(
                SharedString::from(format!("pr-fold:{key}")),
                SpringAnimation::new(SPRING).to(!track.folded(key)).from(!track.opening(key)),
                move |d, t| match full {
                    Some(full) if t.0 < 1. => d.h(px(full * t.0)).overflow_hidden(),
                    _ => d,
                },
            )
            .into_any_element()
    }

    /// Unresolved or All, with how many threads each shows.
    fn thread_filter(&self, all: bool, unresolved: usize, total: usize, cx: &mut Context<Self>) -> Div {
        let option = |value: bool, label: &'static str, n: usize| {
            let on = value == all;
            div()
                .id(("pr-filter", usize::from(value)))
                .flex_1()
                .h(px(26.))
                .flex()
                .items_center()
                .justify_center()
                .gap(px(6.))
                .rounded(px(7.))
                .cursor_pointer()
                .text_size(px(11.5))
                .font_weight(FontWeight::MEDIUM)
                .text_color(if on { TEXT } else { TEXT_2 })
                .when(on, |d| d.bg(SURFACE).shadow(vec![ui::shadow(rgba(0x00000024), 1., 2.), ui::ring(SEPARATOR_STRONG, 0.5)]))
                .when(!on, |d| d.hover(|s| s.text_color(TEXT)))
                .child(label)
                .child(div().text_size(px(11.)).text_color(if on { TEXT_2 } else { TEXT_3 }).child(n.to_string()))
                .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                    this.track.all = value;
                    cx.notify();
                }))
        };
        div()
            .flex()
            .p(px(2.))
            .rounded(px(9.))
            .bg(FILL_1)
            .border_1()
            .border_color(SEPARATOR)
            .child(option(false, "Unresolved", unresolved))
            .child(option(true, "All", total))
    }

    fn pr_entry(&self, k: usize, e: Entry, shown: &Shown, cx: &mut Context<Self>) -> AnyElement {
        let (pr, now) = (shown.pr, now_ms());
        match e {
            Entry::Thread(i) => {
                let t = &pr.threads[i];
                let (author, at) = t.comments.first().map_or(("", 0), |c| (c.author.as_str(), c.at));
                let (folded, drawn) = (self.track.folded(&t.id), self.track.drawn(&t.id));
                let id = t.id.clone();
                let head = who(("pr-thread-who", k), author, format!("commented · {}", ago(at as i64, now)), folded.then(|| gist(&opening(t)))).on_click(
                    cx.listener(move |this, _: &ClickEvent, _, cx| {
                        this.track.toggle_folded(&id);
                        cx.notify();
                    }),
                );
                let body = drawn.then(|| {
                    let thread = div().child(self.conv_thread(i, shown, t, Some(author), cx));
                    self.folding(&t.id, thread)
                });
                let said = [div().flex().child(head).into_any_element()].into_iter().chain(body).collect();
                div().flex_none().child(gutter(self.face(author, 20.), said)).into_any_element()
            }
            Entry::Review { at, threads } => {
                let r = &pr.submitted[at];
                let (folded, drawn) = (self.track.folded(&r.id), self.track.drawn(&r.id));
                let hidden = folded.then(|| match threads.len() {
                    0 => gist(&r.body),
                    n => div().flex_1().flex().items_center().gap(px(3.)).text_color(TEXT_3).child(icon("comment", 11., TEXT_3)).child(n.to_string()),
                });
                let id = r.id.clone();
                let what = format!("{} · {}", did(r.verdict), ago(r.at as i64, now));
                let who = who(("pr-review-who", k), &r.author, what, hidden).on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                    this.track.toggle_folded(&id);
                    cx.notify();
                }));
                let group = SharedString::from(format!("pr-review-{k}"));
                let has_body = !r.body.trim().is_empty();
                let quote = (has_body && !folded).then(|| {
                    let said = r.body.clone();
                    hover_button(("pr-review-quote", k), "reply", "Quote reply")
                        .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| this.quote_reply(&said, window, cx)))
                });
                let head = div().relative().flex().items_center().child(who).children(hover_actions(group.clone(), quote.into_iter().collect()));
                let body = drawn.then(|| {
                    let said = has_body.then(|| self.said_body(&r.id, &r.body, cx));
                    let threads: Vec<AnyElement> = threads.into_iter().map(|i| self.conv_thread(i, shown, &pr.threads[i], Some(&r.author), cx)).collect();
                    self.folding(&r.id, div().flex().flex_col().gap(px(12.)).children(said).children(threads))
                });
                let said = [head.into_any_element()].into_iter().chain(body).collect();
                said_row(("pr-review", k), group).child(gutter(self.face(&r.author, 20.), said)).into_any_element()
            }
            Entry::Note(i) => {
                let n = &pr.notes[i];
                let sending = n.id.is_empty();
                let key = if sending { format!("pr-sending-{k}") } else { n.id.clone() };
                let (folded, drawn) = (self.track.folded(&key), self.track.drawn(&key));
                let id = n.id.clone();
                let what = if sending { "Sending…".into() } else { format!("commented · {}", ago(n.at as i64, now)) };
                let who = who(("pr-note-who", k), &n.author, what, folded.then(|| gist(&n.body))).when(!sending, |d| {
                    d.on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        this.track.toggle_folded(&id);
                        cx.notify();
                    }))
                });
                let group = SharedString::from(format!("pr-note-{k}"));
                let mut actions = Vec::new();
                if !sending && !folded {
                    let said = n.body.clone();
                    actions.push(
                        hover_button(("pr-quote", k), "reply", "Quote reply")
                            .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| this.quote_reply(&said, window, cx))),
                    );
                }
                if !n.url.is_empty() {
                    let url = n.url.clone();
                    actions.push(
                        hover_button(("pr-note-link", k), "link", "Copy link")
                            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.copy_link(url.clone(), cx))),
                    );
                }
                let head = div().relative().flex().items_center().child(who).children(hover_actions(group.clone(), actions));
                let body = drawn.then(|| {
                    let said = self.said_body(&key, &n.body, cx);
                    self.folding(&key, said)
                });
                let said = [head.into_any_element()].into_iter().chain(body).collect();
                said_row(("pr-note", k), group).when(sending, |d| d.opacity(0.55)).child(gutter(self.face(&n.author, 20.), said)).into_any_element()
            }
        }
    }

    /// What someone wrote, at the Conversation's smaller scale, clipped when long.
    pub(super) fn said_body(&self, key: &str, md: &str, cx: &mut Context<Self>) -> Div {
        let body = body_view(key, md, &mut |g, p| self.pictures(g, p, cx)).text_size(px(13.)).line_height(px(19.5));
        self.clipped(key, CLIP, body, fade_into(None), cx)
    }

    /// A one-line box until clicked, then the field with Cancel and Comment.
    fn pr_comment_box(&self, tree: &str, cx: &mut Context<Self>) -> AnyElement {
        if self.commenting.as_deref() != Some(tree) {
            let me = self.frame.me.clone();
            return div()
                .id("pr-comment-open")
                .flex_none()
                .h(px(40.))
                .px(px(10.))
                .flex()
                .items_center()
                .gap(px(10.))
                .rounded(px(12.))
                .border_1()
                .border_color(SEPARATOR)
                .cursor_pointer()
                .hover(|s| s.bg(FILL_2).border_color(SEPARATOR_STRONG))
                .text_size(px(12.5))
                .text_color(TEXT_3)
                .child(self.face(&me, 20.))
                .child("Leave a comment…")
                .on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.open_comment(window, cx)))
                .into_any_element();
        }
        let preview = self.comment_preview;
        let tabs = div().flex().gap(px(2.)).p(px(2.)).rounded(px(9.)).bg(FILL_2).border_1().border_color(SEPARATOR).children(
            [(false, "Write"), (true, "Preview")].into_iter().map(|(choice, label)| {
                div()
                    .id(if choice { "pr-comment-preview" } else { "pr-comment-write" })
                    .h(px(26.))
                    .px(px(10.))
                    .flex()
                    .items_center()
                    .rounded(px(7.))
                    .cursor_pointer()
                    .text_size(px(12.5))
                    .text_color(if preview == choice { TEXT } else { TEXT_3 })
                    .when(preview == choice, |d| d.bg(CARD).shadow(vec![ui::ring(SEPARATOR, 1.)]))
                    .when(preview != choice, |d| d.hover(|s| s.bg(FILL_3)))
                    .child(label)
                    .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| {
                        this.comment_preview = choice;
                        if !choice {
                            this.comment.update(cx, |s, cx| s.focus(window, cx));
                        }
                        cx.notify();
                    }))
            }),
        );
        let header = div().mb(px(8.)).flex().items_center().child(tabs);
        let content = if preview {
            let text = self.comment.read(cx).value().to_string();
            div()
                .min_h(px(75.))
                .p(px(6.))
                .text_size(px(12.5))
                .line_height(px(17.))
                .when(text.trim().is_empty(), |d| d.text_color(TEXT_3).child("Nothing to preview"))
                .when(!text.trim().is_empty(), |d| {
                    let open: markdown::Open = Arc::new(|url, press, _, cx| {
                        if press == markdown::Press::Follow {
                            cx.open_url(url);
                        }
                    });
                    d.child(markdown::block(TextView::markdown("pr-comment-preview-body", text), open))
                })
        } else {
            div().min_h(px(75.)).child(Textarea::new(&self.comment).appearance(false))
        };
        let ready = !self.comment.read(cx).value().trim().is_empty();
        let send = button("pr-comment-send", "Comment", true)
            .when(!ready, |d| d.opacity(0.45).cursor_default())
            .when(ready, |d| d.on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.send_comment(window, cx))));
        let error = self.comment_error.clone().map(|e| {
            div()
                .mt(px(8.))
                .flex()
                .items_start()
                .gap(px(6.))
                .text_size(px(12.))
                .text_color(FAILED_TEXT)
                .child(icon("warning", 12., FAILED_TEXT))
                .child(div().flex_1().min_w_0().child(e))
        });
        let actions = div()
            .mt(px(8.))
            .flex()
            .items_center()
            .justify_end()
            .gap(px(6.))
            .child(key_hint("comment"))
            .child(button("pr-comment-cancel", "Cancel", false).on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.cancel_comment(window, cx))))
            .child(send);
        fade_in(
            "pr-comment-in",
            div()
                .flex_none()
                .p(px(6.))
                .rounded(px(12.))
                .bg(WINDOW_SOLID)
                .border_1()
                .border_color(SEPARATOR_STRONG)
                .child(header)
                .child(content)
                .children(error)
                .child(actions),
        )
        .into_any_element()
    }
}

#[cfg(test)]
mod tests {
    use super::first_line;

    #[test]
    fn a_folded_card_hints_at_its_first_line_without_markdown_marks() {
        assert_eq!(first_line("\n## Summary\nMore"), "Summary");
        assert_eq!(first_line("> quoted\n"), "quoted");
        assert_eq!(first_line("  "), "");
    }
}
