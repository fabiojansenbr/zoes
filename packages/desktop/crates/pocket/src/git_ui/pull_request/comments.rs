use super::PrSide;
use super::body::selectable_text;
use super::card::{small, thread_chip};
use super::conversation::{act_button, button, fade_in, field, gist, gutter, hover_actions, hover_button, key_hint, sent_mark, thread_button, who};
use super::{hunk_tail, opening, place, spot};
use crate::chat::markdown::{BODY_LINE, BODY_SIZE};
use crate::util::{ago, now_ms};
use git::github::{Comment, Pr, Thread, ThreadState};
use gpui_kit::component::input::Textarea;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::ops::Range;
use theme::*;
use ui::{StatusMark, Variant, status_pill};

const LATEST_SHOWN: usize = 2;

/// The PR a thread belongs to, and what every one of its threads offers.
pub(super) struct Shown<'a> {
    pub(super) tree: &'a str,
    pub(super) pr: &'a Pr,
    pub(super) can_send: bool,
}

/// The last lines of the code a thread is on.
fn code(t: &Thread) -> Option<Div> {
    let lines = hunk_tail(t.comments.first().map_or("", |c| c.hunk.as_str()), 4);
    (!lines.is_empty()).then(|| {
        div().font_family(MONO).text_size(px(12.)).line_height(px(19.)).text_color(TEXT).children(lines.into_iter().map(|l| {
            let bg = match l.chars().next() {
                Some('+') => Some(DIFF_ADD_BG),
                Some('-') => Some(DIFF_DEL_BG),
                _ => None,
            };
            div().px(px(9.)).truncate().when_some(bg, |d, bg| d.bg(bg)).child(l.get(1..).unwrap_or("").to_string())
        }))
    })
}

/// The replies a long thread folds away: all between its opening and its last `LATEST_SHOWN`, once that is at least two. `None` when it shows whole.
fn folded_replies(comments: usize, whole: bool) -> Option<Range<usize>> {
    let hidden = comments.saturating_sub(1 + LATEST_SHOWN);
    (!whole && hidden >= 2).then(|| 1..1 + hidden)
}

/// Who wrote `comments`, each once, first come first.
fn authors(comments: &[Comment]) -> Vec<&str> {
    let mut seen: Vec<&str> = Vec::new();
    for c in comments {
        if !seen.contains(&c.author.as_str()) {
            seen.push(&c.author);
        }
    }
    seen
}

fn at_line(t: &Thread) -> String {
    t.line.map_or_else(|| "File".into(), |l| format!("Line {l}"))
}

fn comment_text(t: &Thread, c: &Comment) -> impl IntoElement {
    selectable_text(SharedString::from(format!("pr-c:{}:{}", t.id, c.id)), c.body.trim().to_string())
}

impl PrSide {
    /// Threads of `pr` can go to the agent when sessions aren't only watched.
    pub(super) fn shown<'a>(&self, tree: &'a str, pr: &'a Pr) -> Shown<'a> {
        let can_send = !self.frame.observe_only;
        Shown { tree, pr, can_send }
    }

    /// Thread `id` of the PR on screen, as a card under its line in the PR diff.
    pub(crate) fn pinned_thread(&self, k: usize, id: &str, cx: &mut Context<Self>) -> Option<AnyElement> {
        let (tree, pr) = self.shown_pr()?;
        let t = pr.threads.iter().find(|t| t.id == id)?;
        Some(self.pr_thread(k, &self.shown(tree, pr), t, cx))
    }

    /// A thread on its own card under its line in the diff. A long one folds its middle replies.
    fn pr_thread(&self, i: usize, shown: &Shown, t: &Thread, cx: &mut Context<Self>) -> AnyElement {
        let (can_send, now) = (shown.can_send, now_ms());
        let state = t.state(self.track.thread_sent(shown.tree, shown.pr, &t.id));
        let frame = |d: Stateful<Div>| d.px(px(10.)).rounded(px(10.)).bg(SURFACE).shadow(ui::row_shadow());
        let at = at_line(t);
        let toggle = |id: String| {
            cx.listener(move |this: &mut PrSide, _: &ClickEvent, _, cx| {
                this.track.toggle_expanded(&id);
                cx.notify();
            })
        };
        let whole = self.track.expanded.contains(&t.id);
        if state == ThreadState::Resolved && !whole {
            return frame(div().id(("pr-thread-min", i)))
                .h(px(36.))
                .flex()
                .items_center()
                .gap(px(8.))
                .cursor_pointer()
                .text_size(px(12.))
                .text_color(TEXT_3)
                .child(ui::seal(13.))
                .child(div().flex_none().font_family(MONO).text_size(px(11.5)).child(at.clone()))
                .child(div().flex_1().min_w_0().truncate().child(opening(t)))
                .child(icon("chevron-right", 11., TEXT_4))
                .on_click(toggle(t.id.clone()))
                .into_any_element();
        }
        let top = div()
            .min_h(px(20.))
            .flex()
            .items_center()
            .gap(px(6.))
            .text_size(px(11.5))
            .text_color(TEXT_3)
            .child(div().min_w_0().truncate().font_family(MONO).child(at))
            .children(thread_chip(state))
            .when(t.outdated, |d| d.child(status_pill("Outdated", StatusMark::None)))
            .child(div().flex_1());
        let comment = |c: &Comment| {
            let name = div()
                .flex()
                .items_center()
                .gap(px(6.))
                .text_size(px(12.))
                .child(div().font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(c.author.clone()))
                .child(div().text_color(TEXT_4).child(ago(c.at as i64, now)));
            div()
                .flex()
                .items_start()
                .gap(px(8.))
                .child(self.face(&c.author, 20.))
                .child(
                    div()
                        .flex_1()
                        .min_w_0()
                        .flex()
                        .flex_col()
                        .gap(px(2.))
                        .child(name)
                        .child(div().text_size(px(BODY_SIZE)).line_height(px(BODY_LINE)).text_color(TEXT_BODY).child(comment_text(t, c))),
                )
                .into_any_element()
        };
        let said: Vec<AnyElement> = match folded_replies(t.comments.len(), whole) {
            None => t.comments.iter().map(comment).collect(),
            Some(hidden) => {
                let faces = authors(&t.comments[hidden.clone()])
                    .into_iter()
                    .take(3)
                    .enumerate()
                    .map(|(k, a)| self.face(a, 16.).shadow(vec![ui::ring(SURFACE, 1.5)]).when(k > 0, |d| d.ml(px(-3.))));
                let more = div()
                    .id(("pr-more", i))
                    .ml(px(28.))
                    .h(px(24.))
                    .pl(px(4.))
                    .pr(px(9.))
                    .flex()
                    .items_center()
                    .gap(px(7.))
                    .rounded(px(12.))
                    .bg(FILL_2)
                    .hover(|s| s.bg(FILL_3))
                    .cursor_pointer()
                    .text_size(px(12.))
                    .font_weight(FontWeight::MEDIUM)
                    .text_color(TEXT_2)
                    .child(div().flex().children(faces))
                    .child(format!("{} more replies", hidden.len()))
                    .on_click(toggle(t.id.clone()));
                t.comments
                    .first()
                    .map(comment)
                    .into_iter()
                    .chain([div().flex().child(more).into_any_element()])
                    .chain(t.comments[hidden.end..].iter().map(comment))
                    .collect()
            }
        };
        let id = t.id.clone();
        let foot = if self.replying.as_deref() == Some(t.id.as_str()) {
            let field = div()
                .px(px(10.))
                .py(px(7.))
                .rounded(px(9.))
                .bg(SURFACE)
                .shadow(vec![ui::ring(SEPARATOR_STRONG, 0.5)])
                .text_size(px(12.5))
                .child(Textarea::new(&self.reply).appearance(false));
            let ready = !self.reply.read(cx).value().trim().is_empty();
            let send = small("pr-reply-send", Variant::Primary, "Reply")
                .when(!ready, |d| d.opacity(0.5).cursor_default())
                .when(ready, |d| d.on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.send_reply(window, cx))));
            let actions = div()
                .flex()
                .items_center()
                .gap(px(4.))
                .child(div().flex_1().text_size(px(11.5)).text_color(TEXT_4).child(format!("Posts to GitHub as you · {}", ui::os_keys("⌘↩"))))
                .child(
                    small("pr-reply-cancel", Variant::Secondary, "Cancel")
                        .on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.cancel_reply(window, cx))),
                )
                .child(send);
            div().flex().flex_col().gap(px(6.)).child(field).child(actions)
        } else {
            let reply = {
                let id = id.clone();
                small(("pr-reply", i), Variant::Secondary, "Reply")
                    .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| this.start_reply(id.clone(), window, cx)))
            };
            let resolve = |v: Variant, resolved: bool| {
                let id = id.clone();
                small(("pr-resolve", i), v, if resolved { "Resolve" } else { "Unresolve" })
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.resolve_thread(id.clone(), resolved, true, cx)))
            };
            let actions: Vec<Stateful<Div>> = match state {
                ThreadState::Open => {
                    let send = can_send.then(|| {
                        let id = id.clone();
                        small(("pr-thread-send", i), Variant::Primary, "Send to agent")
                            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.send_fix(&[], std::slice::from_ref(&id), cx)))
                    });
                    send.into_iter().chain([reply, resolve(Variant::Secondary, true)]).collect()
                }
                ThreadState::Sent => vec![reply],
                ThreadState::Replied => vec![resolve(Variant::Primary, true), reply],
                ThreadState::Resolved => {
                    vec![resolve(Variant::Secondary, false), small(("pr-collapse", i), Variant::Ghost, "Collapse").on_click(toggle(id.clone()))]
                }
            };
            div().flex().flex_wrap().gap(px(4.)).children(actions)
        };
        frame(div().id(("pr-thread", i))).py(px(10.)).flex().flex_col().gap(px(8.)).child(top).children(said).child(foot).into_any_element()
    }

    /// A thread in the Conversation: its file and line, the code, what was said, and what to do with it. A resolved one folds to a line.
    /// `headed` has their name over the thread already, so their opening comment goes without one.
    pub(super) fn conv_thread(&self, i: usize, shown: &Shown, t: &Thread, headed: Option<&str>, cx: &mut Context<Self>) -> AnyElement {
        let can_send = shown.can_send;
        let state = t.state(self.track.thread_sent(shown.tree, shown.pr, &t.id));
        let whole = self.track.expanded.contains(&t.id);
        let entity = cx.weak_entity();
        let toggle = |id: String| {
            let entity = entity.clone();
            move |_: &ClickEvent, _: &mut Window, cx: &mut App| {
                _ = entity.update(cx, |this, cx| {
                    this.track.toggle_expanded(&id);
                    cx.notify();
                });
            }
        };
        let outdated = t.outdated.then(|| status_pill("Outdated", StatusMark::None));
        if state == ThreadState::Resolved && !whole {
            return div()
                .id(("pr-thread-min", i))
                .child(
                    div()
                        .id(("pr-thread-fold", i))
                        .h(px(26.))
                        .ml(px(-6.))
                        .px(px(6.))
                        .rounded(px(8.))
                        .flex()
                        .items_center()
                        .gap(px(8.))
                        .cursor_pointer()
                        .hover(|s| s.bg(FILL_2))
                        .active(|s| s.bg(FILL_3))
                        .text_size(px(11.5))
                        .text_color(TEXT_3)
                        .child(icon("file", 14., TEXT_3))
                        .child(div().flex_none().font_family(MONO).text_size(px(11.5)).text_color(TEXT_2).child(spot(t)))
                        .children(thread_chip(state))
                        .children(outdated)
                        .child(div().flex_1().min_w_0().truncate().child(opening(t)))
                        .child(icon("chevron-down", 13., TEXT_3)),
                )
                .on_click(toggle(t.id.clone()))
                .into_any_element();
        }
        let view = t.id.clone();
        let path = div()
            .id(("pr-thread-path", i))
            .flex_1()
            .min_w_0()
            .text_ellipsis_start()
            .whitespace_nowrap()
            .overflow_hidden()
            .cursor_pointer()
            .hover(|s| s.text_color(TEXT))
            .child(place(t))
            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.view_thread(&view, cx)));
        let head = div()
            .px(px(9.))
            .py(px(4.))
            .flex()
            .items_center()
            .gap(px(6.))
            .bg(FILL_1)
            .text_size(px(11.5))
            .line_height(px(16.))
            .text_color(TEXT_3)
            .child(path)
            .children(outdated)
            .children(thread_chip(state))
            .when(state == ThreadState::Resolved, |d| {
                d.child(div().id(("pr-collapse", i)).flex_none().cursor_pointer().child(icon("chevron-up", 13., TEXT_3)).on_click(toggle(t.id.clone())))
            });
        let card = div().rounded(px(8.)).border_1().border_color(SEPARATOR).overflow_hidden().child(head).children(code(t));
        let hidden = folded_replies(t.comments.len(), whole);
        let mut rows = Vec::new();
        for (k, comment) in t.comments.iter().enumerate() {
            if let Some(hidden) = hidden.as_ref().filter(|hidden| hidden.contains(&k)) {
                if k == hidden.start {
                    let faces = authors(&t.comments[hidden.clone()])
                        .into_iter()
                        .take(3)
                        .enumerate()
                        .map(|(k, a)| self.face(a, 18.).shadow(vec![ui::ring(WINDOW_SOLID, 2.)]).when(k > 0, |d| d.ml(px(-4.))));
                    rows.push(
                        div()
                            .id(("pr-more", i))
                            .h(px(28.))
                            .ml(px(-6.))
                            .px(px(6.))
                            .flex()
                            .items_center()
                            .gap(px(8.))
                            .rounded(px(8.))
                            .cursor_pointer()
                            .hover(|s| s.bg(FILL_2))
                            .active(|s| s.bg(FILL_3))
                            .text_size(px(12.5))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(INDIGO)
                            .child(div().flex().children(faces))
                            .child(format!("{} more replies", hidden.len()))
                            .on_click(toggle(t.id.clone()))
                            .into_any_element(),
                    );
                }
                continue;
            }
            rows.push(self.conv_comment(t, comment, k == 0 && headed == Some(comment.author.as_str()), cx));
        }
        let id = t.id.clone();
        let foot = if self.replying.as_deref() == Some(t.id.as_str()) {
            let ready = !self.reply.read(cx).value().trim().is_empty();
            let send = button("pr-reply-send", "Reply", true)
                .when(!ready, |d| d.opacity(0.45).cursor_default())
                .when(ready, |d| d.on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.send_reply(window, cx))));
            let actions = div()
                .mt(px(8.))
                .flex()
                .items_center()
                .justify_end()
                .gap(px(6.))
                .child(key_hint("reply"))
                .child(button("pr-reply-cancel", "Cancel", false).on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.cancel_reply(window, cx))))
                .child(send);
            fade_in("pr-reply-in", div().child(field(58.).child(Textarea::new(&self.reply).appearance(false))).child(actions)).into_any_element()
        } else {
            let reply = {
                let id = id.clone();
                thread_button(("pr-reply", i), "Reply").on_click(cx.listener(move |this, _: &ClickEvent, window, cx| this.start_reply(id.clone(), window, cx)))
            };
            let resolved = state == ThreadState::Resolved;
            let resolve = {
                let id = id.clone();
                thread_button(("pr-resolve", i), if resolved { "Unresolve" } else { "Resolve" })
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.resolve_thread(id.clone(), !resolved, true, cx)))
            };
            let apply = (can_send && state != ThreadState::Resolved && git::suggested(t).is_some()).then(|| {
                let id = id.clone();
                act_button(("pr-apply", i), "commit", "Apply suggestion")
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.apply_suggestion(id.clone(), cx)))
            });
            let send = (can_send && state == ThreadState::Open).then(|| {
                act_button(("pr-thread-send", i), "agent", "Send to agent")
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.send_fix(&[], std::slice::from_ref(&id), cx)))
            });
            let sent = (state == ThreadState::Sent).then(|| {
                let session =
                    act_button(("pr-thread-session", i), "comment", "Open session").on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.open_session(cx)));
                div().flex().child(sent_mark()).child(session)
            });
            div().ml(px(-8.)).flex().flex_wrap().gap(px(2.)).child(reply).child(resolve).children(apply).children(send).children(sent).into_any_element()
        };
        div().id(("pr-thread", i)).flex().flex_col().gap(px(6.)).child(card).children(rows).child(foot).into_any_element()
    }

    fn conv_comment(&self, thread: &Thread, comment: &Comment, headed: bool, cx: &mut Context<Self>) -> AnyElement {
        let key = format!("pr-thread-comment:{}:{}", thread.id, comment.id);
        let (folded, drawn) = (!headed && self.track.folded(&key), headed || self.track.drawn(&key));
        let group = SharedString::from(key.clone());
        let mut actions = Vec::new();
        if !folded {
            let (id, body) = (thread.id.clone(), comment.body.clone());
            actions.push(
                hover_button(SharedString::from(format!("{key}:quote")), "reply", "Quote reply")
                    .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| this.quote_thread(id.clone(), &body, window, cx))),
            );
            if !comment.url.is_empty() {
                let url = comment.url.clone();
                actions.push(
                    hover_button(SharedString::from(format!("{key}:link")), "link", "Copy link")
                        .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.copy_link(url.clone(), cx))),
                );
            }
        }
        let actions = hover_actions(group.clone(), actions);
        let row = div().id(SharedString::from(key.clone())).group(group);
        if headed {
            let body = self.said_body(&key, &comment.body, cx);
            return row.relative().child(body).children(actions.map(|a| a.bottom_auto())).into_any_element();
        }
        let fold_key = key.clone();
        let what = format!("replied · {}", ago(comment.at as i64, now_ms()));
        let author = who(SharedString::from(format!("{key}:author")), &comment.author, what, folded.then(|| gist(&comment.body))).on_click(cx.listener(
            move |this, _: &ClickEvent, _, cx| {
                this.track.toggle_folded(&fold_key);
                cx.notify();
            },
        ));
        let head = div().relative().flex().items_center().child(author).children(actions);
        let body = drawn.then(|| {
            let said = self.said_body(&key, &comment.body, cx);
            self.folding(&key, said)
        });
        let said = [head.into_any_element()].into_iter().chain(body).collect();
        row.child(gutter(self.face(&comment.author, 20.), said)).into_any_element()
    }
}

#[cfg(test)]
mod tests {
    use super::{authors, folded_replies};
    use git::github::Comment;

    #[test]
    fn a_long_thread_folds_all_but_its_opening_and_last_two_replies() {
        assert_eq!(folded_replies(9, false), Some(1..7));
        assert_eq!(folded_replies(5, false), Some(1..3));
    }

    #[test]
    fn a_thread_stays_whole_when_folding_would_hide_a_single_reply_or_it_was_unfolded() {
        assert_eq!(folded_replies(4, false), None);
        assert_eq!(folded_replies(1, false), None);
        assert_eq!(folded_replies(0, false), None);
        assert_eq!(folded_replies(9, true), None);
    }

    #[test]
    fn a_folded_threads_faces_are_its_hidden_authors_each_once_in_order() {
        let said = |author: &str| Comment { author: author.into(), ..Comment::default() };
        assert_eq!(authors(&[said("mingo"), said("hoang"), said("mingo"), said("linh")]), vec!["mingo", "hoang", "linh"]);
        assert!(authors(&[]).is_empty());
    }
}
