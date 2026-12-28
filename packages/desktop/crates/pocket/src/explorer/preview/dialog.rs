//! Chat links borrow the file viewer without opening a workspace tab or taking over the Explorer's preview.
use super::{DIALOG, PreviewState};
use crate::desktop::Desktop;
use crate::desktop::chrome::Overlay;
use crate::git_ui::diff::detail::{Head, Mode};
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::*;
use theme::*;

impl<V> PreviewState<V> {
    /// A peek doesn't consume a pending jump to a search hit in a workspace pane.
    pub(super) fn open_dialog(&mut self, path: String, source: bool) {
        self.panes.entry(DIALOG).or_default().open(path, source);
    }
}

/// HTML links that did not resolve to a live page keep their existing source tab fallback.
fn use_dialog(path: &str, in_panel: bool) -> bool {
    !in_panel && !chat::is_html(path)
}

impl Desktop {
    pub(crate) fn preview_chat_file(&mut self, path: String, window: &mut Window, cx: &mut Context<Self>) {
        if !use_dialog(&path, self.store.files.chat_links_in_panel) {
            return self.open_file(path, false, cx);
        }
        let source = self.store.files.markdown_source;
        self.preview.update(cx, |p, _| p.state.open_dialog(path, source));
        self.load_file(DIALOG, cx);
        self.open(Overlay::FilePreview(window.focused(cx)), window, cx);
        window.focus(&self.root, cx);
    }

    fn dialog_in_panel(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(file) = self.preview.read(cx).pane(DIALOG) else { return };
        let Some(path) = file.file.clone() else { return };
        let source = file.markdown().then_some(file.md_source);
        self.close_overlay(window, cx);
        self.open_file(path.clone(), true, cx);
        let pane = self.focused_pane(cx);
        if let Some(source) = source
            && self.preview.read(cx).file(pane) == Some(path.as_str())
        {
            self.preview.update(cx, |p, cx| p.set_md_source(pane, source, cx));
        }
    }

    pub(crate) fn file_dialog_view(&mut self, window: &Window, cx: &mut Context<Self>) -> Div {
        let Some(file) = self.preview.read(cx).pane(DIALOG) else { return div() };
        let Some(path) = file.file.as_deref() else { return div() };
        let path = crate::util::tilde(path).replace('\\', "/");
        let switch =
            file.markdown().then_some(file.md_source).map(|source| super::mode_switch(self.preview.downgrade(), DIALOG, source, cx).into_any_element());
        let open = if window.viewport_size().width < px(620.) {
            ui::icon_button("file-in-panel", "sidebar-right").tooltip(|window, cx| Tooltip::new("Open in panel").build(window, cx))
        } else {
            ui::button("file-in-panel", ui::Variant::Ghost, Some("sidebar-right"), "Open in panel")
        };
        let open = open.on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.dialog_in_panel(window, cx)));
        let head = Head { path: &path, mode: Mode::Columns, back_to: "Files", totals: None }
            .render(switch, open.into_any_element(), Box::new(|this: &mut Self, window, cx| this.close_overlay(window, cx)), cx)
            .h(px(48.))
            .pr(px(14.));
        let sheet = ui::sheet(div().id("chat-file-dialog"))
            .occlude()
            .overflow_hidden()
            .w_full()
            .h(relative(0.85))
            .max_h(px(896.))
            .max_w(px(1120.))
            .flex()
            .flex_col()
            .bg(WINDOW_SOLID)
            .child(head)
            .child(self.file_view(DIALOG, cx));
        div().absolute().inset_0().px(relative(0.035)).flex().justify_center().items_center().child(sheet)
    }
}

#[cfg(test)]
mod tests {
    use super::{DIALOG, PreviewState, use_dialog};
    use crate::desktop::MAIN;
    use crate::explorer::preview::{Body, Preview};

    #[test]
    fn chat_links_use_the_dialog_regardless_of_format_but_keep_html_and_the_panel_preference() {
        for path in ["/tmp/plan.MD", "README", "a.ts", "image.png", "movie.mp4", "//host/repo/file.json", "data.bin"] {
            assert!(use_dialog(path, false));
            assert!(!use_dialog(path, true));
        }
        for path in ["page.html", "PAGE.HTM", "//host/report.HTML"] {
            assert!(!use_dialog(path, false));
        }
    }

    #[test]
    fn a_remote_pdf_in_the_dialog_keeps_its_host_path_but_displays_the_local_copy() {
        let mut state = PreviewState::<()>::default();
        let path = "//box/repo/report.pdf".to_string();
        assert!(use_dialog(&path, false));
        state.open_dialog(path.clone(), false);
        state.apply(DIALOG, (path.clone(), Some(Preview::Pdf("/copies/report.pdf".into())), None, vec![]));
        assert_eq!(state.file(DIALOG), Some(path.as_str()));
        assert_eq!(state.body(DIALOG), Body::Pdf("/copies/report.pdf".into()));
    }

    #[test]
    fn a_dialog_shares_the_draft_but_leaves_the_panel_and_its_pending_jump_alone() {
        let mut state = PreviewState::<()>::default();
        let path = "/repo/notes.md".to_string();
        let load = || (path.clone(), Some(Preview::Text("on disk".into())), None, vec![]);
        state.open(MAIN, path.clone(), true);
        state.apply(MAIN, load());
        state.take_sync(MAIN);
        state.edit(MAIN, "draft".into());
        state.go_to(path.clone(), 3, 2);
        state.open_dialog(path.clone(), false);
        state.apply(DIALOG, load());
        state.retain_panes(&[MAIN]);
        assert_eq!(state.body(DIALOG), Body::Markdown);
        assert_eq!(state.body(MAIN), Body::Code);
        assert_eq!(state.take_sync(DIALOG).unwrap().text.as_str(), "draft");
        assert_eq!(state.unsaved(DIALOG), None);
        assert_eq!(state.unsaved(MAIN).as_deref(), Some(path.as_str()));
        assert_eq!(state.take_goto(DIALOG), None);
        state.open_dialog("/elsewhere/a.rs".into(), false);
        assert!(!state.apply(DIALOG, load()));
        assert_eq!(state.take_goto(MAIN), Some((3, 2)));
        assert_eq!(state.file(MAIN), Some(path.as_str()));
        assert!(state.dirty(&path));
    }
}
