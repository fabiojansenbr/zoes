//! The preview of an HTML page the agent left, `html_render`'s or a file it wrote: the page live over the window, as a
//! browser tab no workspace holds draws it, or its source. "Open in tab" hands the same page to the workspace.

use crate::desktop::Desktop;
use crate::desktop::chrome::{Overlay, Screen};
use gpui_kit::component::input::{Editor, EditorState};
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::path::Path;
use theme::*;
use ui::Segment;
use workspace::Place;

/// Past this, the source isn't read: a page this big is no page an agent wrote to be read.
const MAX_SOURCE: u64 = 4 * 1024 * 1024;

/// The page preview: what it shows, the tab drawing its page, and the editor its source reads in.
#[derive(Default)]
pub(crate) struct PagePreview {
    pub(crate) shown: Option<Shown>,
    /// The browser tab drawing the page, which no workspace holds; none where pages don't open in the app.
    pub(crate) tab: Option<u64>,
    /// The view the page draws in, kept for the next preview.
    pub(crate) pane: Option<crate::browser::view::Slot>,
    /// Built on the first preview and kept, read-only.
    source: Option<Entity<EditorState>>,
}

pub(crate) struct Shown {
    pub(crate) page: chat::Preview,
    /// Whether the source shows rather than the page.
    pub(crate) source: bool,
    /// Why the source couldn't be read, once it was tried.
    unread: Option<String>,
}

impl PagePreview {
    /// Whether the source shows, so the page can't be placed.
    pub(crate) fn source(&self) -> bool {
        self.shown.as_ref().is_some_and(|s| s.source)
    }
}

/// The preview's tab whose page may be placed: only while the preview shows it, and nothing but the preview covers it.
pub(crate) fn placed(tab: Option<u64>, previewing: bool, source: bool, covered: bool) -> Option<u64> {
    tab.filter(|_| previewing && !source && !covered)
}

/// The file's text, or why it can't be shown. Reads the file, so call it off the UI thread.
fn read_source(path: &Path) -> Result<String, String> {
    let len = std::fs::metadata(path).map_err(|e| e.to_string())?.len();
    if len > MAX_SOURCE {
        return Err(format!("Too large to show · {} MB", len / (1024 * 1024)));
    }
    let bytes = std::fs::read(path).map_err(|e| e.to_string())?;
    String::from_utf8(bytes).map_err(|_| "Not text".to_string())
}

impl Desktop {
    /// Opens the preview of `page`, at the page itself where pages open in the app, else at its source.
    pub(crate) fn preview_page(&mut self, page: chat::Preview, window: &mut Window, cx: &mut Context<Self>) {
        if self.browsers.preview.shown.is_some() {
            self.close_overlay(window, cx);
        }
        // A stale tab from the last preview, should its drop not have run yet.
        if let Some(id) = self.browsers.preview.tab.take() {
            self.browsers.tabs.remove(&id);
        }
        let path = page.path.clone();
        self.browsers.preview.shown = Some(Shown { page, source: !web::IN_APP, unread: None });
        self.open(Overlay::Preview, window, cx);
        if self.overlay != Some(Overlay::Preview) {
            self.browsers.preview.shown = None;
            return;
        }
        if web::IN_APP {
            self.preview_pane(window, cx);
            let id = self.browsers.open();
            self.browsers.preview.tab = Some(id);
            self.browse(id, web::file_url(&path), window, cx);
        }
        let editor = self
            .browsers
            .preview
            .source
            .get_or_insert_with(|| cx.new(|cx| EditorState::new(window, cx).line_number(true).searchable(true).soft_wrap(true)))
            .clone();
        editor.update(cx, |s, cx| {
            s.set_highlighter("html", cx);
            s.set_value("", window, cx);
        });
        cx.spawn_in(window, async move |this, cx| {
            let file = path.clone();
            let read = cx.background_spawn(async move { read_source(Path::new(&file)) }).await;
            this.update_in(cx, |d, window, cx| {
                let Some(shown) = d.browsers.preview.shown.as_mut().filter(|s| s.page.path == path) else { return };
                match read {
                    Ok(text) => editor.update(cx, |s, cx| s.set_value(text, window, cx)),
                    Err(why) => shown.unread = Some(why),
                }
                cx.notify();
            })
            .ok();
        })
        .detach();
        cx.notify();
    }

    /// Hands the preview's page to the workspace as a browser tab, or, where pages don't open in the app, its file to the
    /// system browser.
    fn preview_in_tab(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(shown) = self.browsers.preview.shown.take() else { return };
        let tab = self.browsers.preview.tab.take();
        self.close_overlay(window, cx);
        let (Some(id), Some(tree)) = (tab.filter(|id| self.browsers.tabs.contains_key(id)), self.place(cx)) else {
            return cx.open_url(&web::file_url(&shown.page.path));
        };
        self.workspace(&tree, cx, |w| w.open_web(id, Place::Pane(None)));
        self.screen = Screen::Sessions;
        self.new_form.update(cx, |f, cx| f.set_shown(false, cx));
        window.focus(&self.browsers.focus, cx);
        self.save_soon(cx);
        cx.notify();
    }

    /// The preview over the window: its title and switch over the page or its source.
    pub(crate) fn page_preview_view(&mut self, cx: &mut Context<Self>) -> Div {
        let Some(shown) = self.browsers.preview.shown.as_ref() else { return div() };
        let (title, path, source) = (shown.page.title.clone(), shown.page.path.clone(), shown.source);
        let unread = shown.unread.clone();
        let name = path.rsplit(['/', '\\']).next().unwrap_or(&path).to_string();
        let named = name != title;
        let switch = web::IN_APP.then(|| {
            ui::segmented(
                vec![
                    Segment { icon: None, value: false, label: "Preview".into(), badge: None },
                    Segment { icon: None, value: true, label: "Source".into(), badge: None },
                ],
                source,
                true,
                false,
                |this: &mut Self, source, cx| {
                    if let Some(shown) = this.browsers.preview.shown.as_mut() {
                        shown.source = source;
                    }
                    cx.notify();
                },
                cx,
            )
        });
        let in_tab = ui::icon_button("page-preview-tab", "external")
            .tooltip(|window, cx| Tooltip::new(if web::IN_APP { "Open in a tab" } else { "Open in browser" }).build(window, cx))
            .on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.preview_in_tab(window, cx)));
        let close = ui::icon_button("page-preview-close", "x").on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.close_overlay(window, cx)));
        let head = div()
            .h(px(48.))
            .px(px(14.))
            .flex()
            .flex_none()
            .items_center()
            .gap(px(10.))
            .border_b(px(0.5))
            .border_color(SEPARATOR)
            .child(icon("globe", 15., TEXT_3))
            .child(
                div()
                    .flex_1()
                    .min_w_0()
                    .flex()
                    .items_baseline()
                    .gap(px(8.))
                    .child(div().min_w_0().text_size(px(14.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).truncate().child(title))
                    .when(named, |d| d.child(div().min_w_0().font_family(code_font()).text_size(px(11.5)).text_color(TEXT_3).truncate().child(name))),
            )
            .children(switch)
            .child(div().flex().items_center().gap(px(2.)).child(in_tab).child(close));
        let page = (!source).then(|| self.browsers.preview.tab.and_then(|id| self.preview_pane_view(id, cx))).flatten();
        let body = match (page, &self.browsers.preview.source, unread) {
            (Some(page), _, _) => div().size_full().flex().flex_col().bg(gpui_kit::white()).child(page),
            (None, _, Some(why)) => div().size_full().flex().items_center().justify_center().text_color(TEXT_3).child(why),
            (None, Some(editor), None) => div()
                .size_full()
                .child(Editor::new(editor).appearance(false).readonly(true).size_full().font_family(code_font()).text_size(px(13.)).line_height(px(22.))),
            (None, None, None) => div().size_full(),
        };
        let card = ui::sheet(div().w(relative(0.9)).max_w(px(1280.)).h(relative(0.88)).flex().flex_col().overflow_hidden())
            .rounded(px(R_DIALOG))
            .occlude()
            .child(head)
            .child(div().flex_1().min_h_0().relative().child(body));
        div().absolute().inset_0().flex().items_center().justify_center().child(card)
    }
}

#[cfg(test)]
mod tests {
    use super::{placed, read_source};

    #[test]
    fn the_page_is_placed_only_while_the_preview_shows_it_uncovered() {
        assert_eq!(placed(Some(3), true, false, false), Some(3));
        assert_eq!(placed(Some(3), false, false, false), None, "the preview closed");
        assert_eq!(placed(Some(3), true, true, false), None, "its source shows");
        assert_eq!(placed(Some(3), true, false, true), None, "a menu covers it");
        assert_eq!(placed(None, true, false, false), None);
    }

    #[test]
    fn the_source_reads_as_text_unless_too_large_or_not_text() {
        let dir = std::env::temp_dir().join(format!("pocket-page-preview-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let page = dir.join("a.html");
        std::fs::write(&page, "<h1>Hi</h1>").unwrap();
        assert_eq!(read_source(&page), Ok("<h1>Hi</h1>".into()));
        let binary = dir.join("b.html");
        std::fs::write(&binary, [0xff, 0xfe, 0x00]).unwrap();
        assert_eq!(read_source(&binary), Err("Not text".into()));
        assert!(read_source(&dir.join("gone.html")).is_err());
        std::fs::remove_dir_all(&dir).unwrap();
    }
}
