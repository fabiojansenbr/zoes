use crate::actions::Quit;
use crate::desktop::Desktop;
use crate::desktop::chrome::Confirm;
use crate::status::Status;
use gpui_kit::*;
use i18n::t;
use std::sync::atomic::{AtomicBool, Ordering};
use theme::*;
use ui::Variant;

/// Set while the quit alert is up: ⌘Q still reaches the window under the sheet, and a second alert would queue behind the first.
static ALERT_UP: AtomicBool = AtomicBool::new(false);
const QUIT: usize = 0;
const CANCEL: usize = 1;
const TITLE: &str = "Quit Zoes?";
const DETAIL: &str = "Your agents will keep working in the background.";

/// Use the window's prompt layer so cancelling returns to the same sheet, file or chat.
struct QuitPrompt(FocusHandle);

impl EventEmitter<PromptResponse> for QuitPrompt {}

impl Focusable for QuitPrompt {
    fn focus_handle(&self, _: &App) -> FocusHandle {
        self.0.clone()
    }
}

impl Render for QuitPrompt {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let button = |id: &'static str, variant, label: &'static str, choice| {
            ui::button(id, variant, None, t(label))
                .min_w(px(82.))
                .justify_center()
                .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(PromptResponse(choice))))
        };
        let message = div()
            .flex()
            .flex_col()
            .min_w_0()
            .gap(px(4.))
            .child(div().font_weight(FontWeight::SEMIBOLD).text_size(px(16.)).text_color(TEXT).child(t(TITLE)))
            .child(div().text_size(px(13.)).line_height(px(19.)).text_color(TEXT_2).child(t(DETAIL)));
        let cancel = button("quit-cancel", Variant::Secondary, "Cancel", CANCEL);
        let quit = button("quit-confirm", Variant::Primary, "Quit", QUIT);
        let sheet = ui::sheet(div().id("quit-dialog"))
            .w(px(386.))
            .max_w_full()
            .rounded(px(R_DIALOG))
            .occlude()
            .flex()
            .flex_col()
            .p(px(20.))
            .gap(px(20.))
            .child(div().flex().items_start().gap(px(14.)).child(crate::mascot::app_icon(46.)).child(message))
            .child(div().flex().justify_end().gap(px(8.)).child(cancel).child(quit));
        div()
            .size_full()
            .relative()
            .font_family(ui_font())
            .line_height(relative(1.25))
            .flex()
            .items_center()
            .justify_center()
            .track_focus(&self.0)
            .on_action(|_: &Quit, _, cx| cx.stop_propagation())
            .on_key_down(cx.listener(|_, ev: &KeyDownEvent, _, cx| {
                if ev.keystroke.key == "escape" {
                    cx.emit(PromptResponse(CANCEL));
                    cx.stop_propagation();
                }
            }))
            .child(ui::scrim("quit-backdrop").on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(PromptResponse(CANCEL)))))
            .child(sheet)
    }
}

#[derive(Debug, PartialEq)]
enum Ask {
    DiscardEdits(usize),
    Alert,
    Nothing,
    Quit,
}

fn ask(unsaved: usize, alert_up: bool, confirm: bool) -> Ask {
    if unsaved > 0 {
        Ask::DiscardEdits(unsaved)
    } else if alert_up {
        Ask::Nothing
    } else if confirm {
        Ask::Alert
    } else {
        Ask::Quit
    }
}

impl Desktop {
    pub fn quit(&mut self, _: &Quit, window: &mut Window, cx: &mut Context<Self>) {
        let working = self.agents.list.iter().filter(|a| Status::of(a) == Some(Status::Working)).count();
        match ask(self.preview.read(cx).drafts.len(), ALERT_UP.load(Ordering::Relaxed), self.store.general.confirm_quit.asks(working)) {
            Ask::DiscardEdits(unsaved) => {
                self.ask(Confirm::Quit(unsaved), cx);
                cx.notify();
            }
            Ask::Alert => {
                ALERT_UP.store(true, Ordering::Relaxed);
                // Only this prompt uses the Zoes quit sheet. Leave other platform prompts alone.
                cx.set_prompt_builder(|_, _, _, _, handle, window, cx| {
                    let prompt = cx.new(|cx| QuitPrompt(cx.focus_handle()));
                    handle.with_view(prompt, window, cx)
                });
                let answer = window.prompt(PromptLevel::Info, t(TITLE), Some(t(DETAIL)), &[PromptButton::ok(t("Quit")), PromptButton::cancel(t("Cancel"))], cx);
                cx.reset_prompt_builder();
                cx.spawn(async move |_, cx| {
                    let quit = answer.await == Ok(QUIT);
                    ALERT_UP.store(false, Ordering::Relaxed);
                    if quit {
                        cx.update(|cx| cx.quit());
                    }
                })
                .detach();
            }
            Ask::Nothing => {}
            Ask::Quit => cx.quit(),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{Ask, ask};

    #[test]
    fn quitting_asks_about_unsaved_edits_before_the_alert_and_never_stacks_alerts() {
        assert_eq!(ask(2, false, true), Ask::DiscardEdits(2));
        assert_eq!(ask(0, false, true), Ask::Alert);
        assert_eq!(ask(0, true, true), Ask::Nothing);
    }

    #[test]
    fn with_nothing_to_confirm_quitting_quits_unless_edits_are_unsaved() {
        assert_eq!(ask(0, false, false), Ask::Quit);
        assert_eq!(ask(1, false, false), Ask::DiscardEdits(1));
    }
}
