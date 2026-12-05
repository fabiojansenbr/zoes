use gpui_kit::*;
use theme::*;

pub enum StatusMark {
    None,
    Dot(Token),
    Ring(Token),
}

pub fn status_pill(label: impl Into<SharedString>, mark: StatusMark) -> Div {
    let dot = match mark {
        StatusMark::None => None,
        StatusMark::Dot(color) => Some(super::dot(6., color)),
        StatusMark::Ring(color) => Some(super::dot(6., color).bg(rgba(0x00000000)).border(px(1.5)).border_color(color)),
    };
    div()
        .h(px(20.))
        .pl(px(if dot.is_some() { 7. } else { 8. }))
        .pr(px(8.))
        .flex()
        .flex_none()
        .items_center()
        .gap(px(6.))
        .rounded(px(10.))
        .bg(FILL_2)
        .shadow(vec![super::ring(SEPARATOR, 1.).inset()])
        .text_size(px(11.5))
        .font_weight(FontWeight::MEDIUM)
        .text_color(TEXT_2)
        .whitespace_nowrap()
        .children(dot)
        .child(label.into())
}
