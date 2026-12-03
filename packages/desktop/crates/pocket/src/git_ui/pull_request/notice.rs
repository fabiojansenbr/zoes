use super::{PrEvent, PrSide};
use gpui_kit::*;
use theme::*;

impl PrSide {
    /// What the panel just did, with Undo when it can be taken back.
    pub(crate) fn toast(&self, cx: &mut Context<Self>) -> Option<Div> {
        let notice = self.notice.as_ref()?;
        let undo = notice.undo.is_some().then(|| {
            div()
                .id("pr-undo")
                .h(px(28.))
                .px(px(10.))
                .flex()
                .items_center()
                .rounded(px(8.))
                .cursor_pointer()
                .hover(|s| s.bg(FILL_2))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(INDIGO)
                .child("Undo")
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(PrEvent::Undo)))
        });
        Some(
            ui::pop(div())
                .min_h(px(40.))
                .pl(px(14.))
                .pr(px(if undo.is_some() { 4. } else { 14. }))
                .flex()
                .items_center()
                .gap(px(4.))
                .rounded(px(12.))
                .text_size(px(12.5))
                .text_color(TEXT)
                .whitespace_nowrap()
                .child(notice.text.clone())
                .children(undo),
        )
    }
}
