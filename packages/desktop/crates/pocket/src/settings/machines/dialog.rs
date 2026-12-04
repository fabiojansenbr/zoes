//! The Machines page's confirms: updating a machine's pocketd, and removing a machine.

use gpui_kit::*;
use theme::*;

/// How far down the window a confirm hangs, as the share of its height: under the sheets' drop, lower still.
pub(crate) const DIALOG_DROP: f32 = 0.18;

/// A 360px dialog hung `top` px down over the page right of `left`: its title and what it asks, then Cancel and the
/// action under a hairline.
pub(crate) fn dialog(title: String, body: Option<AnyElement>, buttons: [Stateful<Div>; 2], top: f32, left: f32) -> Div {
    let card = ui::sheet(div())
        .w(px(360.))
        .line_height(relative(1.45))
        .rounded(px(R_DIALOG))
        .occlude()
        .overflow_hidden()
        .flex()
        .flex_col()
        .child(
            div()
                .px(px(16.))
                .pt(px(16.))
                .pb(px(12.))
                .child(div().mb(px(4.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(title))
                .children(body),
        )
        .child(div().px(px(16.)).py(px(12.)).flex().justify_end().gap(px(8.)).border_t_1().border_color(HAIRLINE).children(buttons.map(ui::large)));
    div().absolute().top(px(top)).left(px(left)).right_0().flex().justify_center().child(card)
}

/// "Also uninstall pocketd from devbox", ticked or not.
pub(crate) fn check(id: &'static str, on: bool, label: String) -> Stateful<Div> {
    div()
        .id(id)
        .mt(px(10.))
        .flex()
        .items_start()
        .gap(px(8.))
        .cursor_pointer()
        .text_size(px(13.))
        .text_color(TEXT_BODY)
        .child(ui::checkbox(on).mt(px(2.)))
        .child(div().min_w_0().child(label))
}
