use super::PrSide;
use git::github::{Review, ThreadState};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::path::Path;
use theme::*;
use ui::Variant;

pub(crate) fn small(id: impl Into<ElementId>, v: Variant, label: impl Into<SharedString>) -> Stateful<Div> {
    sized(ui::button(id, v, None, label.into()))
}

fn sized(b: Stateful<Div>) -> Stateful<Div> {
    b.h(px(24.)).px(px(9.)).gap(px(5.)).rounded(px(7.)).text_size(px(12.))
}

pub(super) fn pill(label: impl Into<SharedString>, bg: Token, fg: Token) -> Div {
    div()
        .h(px(18.))
        .px(px(6.))
        .flex()
        .flex_none()
        .items_center()
        .rounded(px(5.))
        .bg(bg)
        .text_size(px(11.))
        .font_weight(FontWeight::SEMIBOLD)
        .text_color(fg)
        .child(label.into())
}

/// Marks an item handed to the agent; the card's header carries who and the spinner.
fn fixing_mark() -> Div {
    div()
        .flex()
        .flex_none()
        .items_center()
        .gap(px(5.))
        .text_size(px(11.5))
        .font_weight(FontWeight::MEDIUM)
        .text_color(WAITING_TEXT)
        .child(ui::dot(6., WAITING))
        .child("Fixing")
}

/// How far a thread has got, beside where it is; nothing while it's open.
pub(super) fn thread_chip(state: ThreadState) -> Option<Div> {
    match state {
        ThreadState::Sent => Some(fixing_mark()),
        ThreadState::Replied => Some(pill("Replied", ACCENT_BG, TEXT)),
        ThreadState::Resolved => Some(pill("Resolved", SUCCESS_BG, SUCCESS_TEXT)),
        ThreadState::Open => None,
    }
}

/// `login`'s GitHub picture once it's saved, over their initial on a colour of its own.
pub(super) fn face(login: &str, size: f32, picture: Option<&Path>) -> Div {
    let hue = login.bytes().fold(0u32, |h, b| h.wrapping_mul(31).wrapping_add(b.into())) % 360;
    div()
        .size(px(size))
        .flex()
        .flex_none()
        .items_center()
        .justify_center()
        .rounded_full()
        .bg(hsla(hue as f32 / 360., 0.45, 0.42, 1.))
        .text_size(px(size / 2.))
        .font_weight(FontWeight::SEMIBOLD)
        .text_color(gpui_kit::white())
        .child(initial(login))
        .when_some(picture, |d, p| d.relative().child(img(p.to_path_buf()).absolute().top_0().left_0().size(px(size)).rounded_full()))
}

fn initial(login: &str) -> String {
    login.chars().find(|c| c.is_alphanumeric()).map(|c| c.to_uppercase().collect()).unwrap_or_default()
}

pub(crate) fn review_icon(r: Review) -> AnyElement {
    match r {
        Review::Approved => ui::seal(14.).into_any_element(),
        Review::ChangesRequested => icon("warning", 13., FAILED).into_any_element(),
        Review::Required => icon("clock", 13., TEXT_3).into_any_element(),
        Review::None => glyph_slot(ui::dot(6., TEXT_4)).into_any_element(),
    }
}

pub(crate) fn row() -> Div {
    div().min_h(px(26.)).flex().items_center().gap(px(8.)).text_size(px(12.5)).text_color(TEXT_2)
}

pub(crate) fn glyph_slot(glyph: impl IntoElement) -> Div {
    div().size(px(13.)).flex_none().flex().items_center().justify_center().child(glyph)
}

impl PrSide {
    pub(super) fn face(&self, login: &str, size: f32) -> Div {
        face(login, size, self.avatars.path(login))
    }
}

#[cfg(test)]
mod tests {
    use super::initial;

    #[test]
    fn a_face_shows_the_first_letter_of_the_login() {
        assert_eq!(initial("-mingo"), "M");
        assert_eq!(initial(""), "");
    }
}
