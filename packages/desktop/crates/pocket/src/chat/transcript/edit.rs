use super::{View, ViewEvent};
use crate::chat::composer::RADIUS;
use gpui_kit::component::input::{InputEvent, RopeExt as _, Textarea, TextareaState};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;
use ui::Variant;

/// A sent prompt opened in place to edit; sending it takes the chat back to before the prompt and sends the edit.
pub(super) struct Editing {
    /// The prompt row's id.
    row: String,
    seq: i64,
    input: Entity<TextareaState>,
    /// Sent, so it stays as it is until the chat has gone back and the edit shows as the new prompt.
    sent: bool,
    _sub: Subscription,
}

impl View {
    /// Opens the prompt in row `row`, at item seq `seq`, to edit in place; it closes the one open before.
    pub(super) fn edit_prompt(&mut self, row: &str, seq: i64, text: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.close_edit(cx);
        let input = cx.new(|cx| TextareaState::new(window, cx).auto_grow(1, 12).submit_on_enter(true));
        input.update(cx, |s, cx| {
            s.set_value(text.to_string(), window, cx);
            let end = s.text().offset_to_position(text.len());
            s.set_cursor_position(end, window, cx);
            s.focus(window, cx);
        });
        let sub = cx.subscribe(&input, |this, _, ev: &InputEvent, cx| {
            if let InputEvent::PressEnter { shift: false, .. } = ev {
                this.send_edit(cx);
            }
        });
        self.editing = Some(Editing { row: row.to_string(), seq, input, sent: false, _sub: sub });
        self.remeasure_row(row);
        cx.notify();
    }

    /// Sends the edit, unless it's empty.
    pub(super) fn send_edit(&mut self, cx: &mut Context<Self>) {
        let Some(e) = self.editing.as_mut().filter(|e| !e.sent) else { return };
        let text = e.input.read(cx).value().trim().to_string();
        if text.is_empty() {
            return;
        }
        e.sent = true;
        cx.emit(ViewEvent::EditAndSend(e.seq, text));
        cx.notify();
    }

    /// Closes the sent edit once the chat went back and sent it.
    pub(crate) fn edit_sent(&mut self, cx: &mut Context<Self>) {
        if self.editing.as_ref().is_some_and(|e| e.sent) {
            self.close_edit(cx);
        }
    }

    /// Opens the sent edit again when going back was cancelled or failed; false when none was waiting.
    pub(crate) fn edit_unsent(&mut self, cx: &mut Context<Self>) -> bool {
        let Some(e) = self.editing.as_mut().filter(|e| e.sent) else { return false };
        e.sent = false;
        cx.notify();
        true
    }

    /// Opens the prompt at item seq `seq` to edit, as its pencil does.
    pub(crate) fn edit_at(&mut self, seq: i64, window: &mut Window, cx: &mut Context<Self>) {
        let s = &self.session;
        let found = s.rows.iter().enumerate().find_map(|(ix, r)| match r {
            ::chat::Row::Prompt { turn } => {
                let p = s.transcript.turns.get(*turn)?.prompt.as_ref()?;
                (agents::checkpoints::item_seq(&p.id) == Some(seq)).then(|| (s.ids[ix].clone(), p.text.clone()))
            }
            _ => None,
        });
        if let Some((row, text)) = found {
            self.edit_prompt(&row, seq, &text, window, cx);
        }
    }

    pub(super) fn close_edit(&mut self, cx: &mut Context<Self>) {
        if let Some(e) = self.editing.take() {
            self.remeasure_row(&e.row);
            cx.notify();
        }
    }

    pub(super) fn editing_row(&self, row: &str) -> bool {
        self.editing.as_ref().is_some_and(|e| e.row == row)
    }

    fn remeasure_row(&mut self, row: &str) {
        if let Some(ix) = self.session.ids.iter().position(|i| i == row) {
            self.list.remeasure_items(ix..ix + 1);
        }
    }

    /// The open edit as a box in the bubble's place, with Cancel and Send under it.
    pub(super) fn edit_box(&self, width: f32, cx: &mut Context<Self>) -> Option<Div> {
        let e = self.editing.as_ref()?;
        let field = div()
            .w_full()
            .max_w(px(width))
            .px(px(14.))
            .py(px(10.))
            .rounded(px(RADIUS))
            .bg(FILL_2)
            .border_1()
            .border_color(SEPARATOR_STRONG)
            .text_size(px(14.5))
            .when(e.sent, |d| d.opacity(0.6))
            .on_key_down(cx.listener(|this, k: &KeyDownEvent, _, cx| {
                if k.keystroke.key == "escape" && !this.editing.as_ref().is_some_and(|e| e.sent) {
                    cx.stop_propagation();
                    this.close_edit(cx);
                }
            }))
            .child(Textarea::new(&e.input).appearance(false));
        let hint = |text: &'static str| div().min_w_0().truncate().text_size(px(12.)).text_color(TEXT_3).child(text);
        let column = div().w_full().min_w_0().flex().flex_col().items_end().gap(px(8.)).child(field);
        let under = div().max_w_full().h(px(28.)).flex().items_center().justify_end().gap(px(8.));
        if e.sent {
            return Some(column.child(under.child(hint("Going back to before this message…"))));
        }
        let cancel = ui::button("edit-cancel", Variant::Secondary, None, "Cancel")
            .h(px(28.))
            .flex_none()
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.close_edit(cx)));
        let send = ui::button("edit-send", Variant::Primary, None, "Send")
            .h(px(28.))
            .flex_none()
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.send_edit(cx)));
        Some(column.child(under.child(hint("Sending goes back to before this message")).child(cancel).child(send)))
    }
}
