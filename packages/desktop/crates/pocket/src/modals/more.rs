use crate::desktop::Desktop;
use crate::desktop::chrome::Screen;
use crate::region::notify_after_draw;
use gpui_kit::*;
use std::path::Path;
use ui::{self, menu_row};
use workspace::Doc;

#[derive(Default)]
pub(crate) struct MoreMenu {
    at: Point<Pixels>,
    path: Option<String>,
}

pub(crate) enum MoreEvent {
    Done,
}

impl EventEmitter<MoreEvent> for MoreMenu {}

impl MoreMenu {
    pub(crate) fn open_at(&mut self, at: Point<Pixels>, cx: &mut Context<Self>) {
        if self.at != at {
            self.at = at;
            cx.notify();
        }
    }

    pub(crate) fn show(&mut self, path: Option<String>, cx: &mut Context<Self>) {
        if self.path != path {
            self.path = path;
            notify_after_draw(cx);
        }
    }
}

impl MoreMenu {
    /// Where the menu draws, so the pages it overlaps can park.
    pub(crate) fn frame(&self) -> Bounds<Pixels> {
        let (width, padding, rows, row) = (px(230.), px(6.), 2., px(32.));
        Bounds::new(point(self.at.x - px(216.), self.at.y + px(18.)), size(width, padding * 2. + row * rows))
    }
}

impl Render for MoreMenu {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let frame = self.frame();
        let menu = ui::pop(div().absolute().left(frame.origin.x).top(frame.origin.y).w(frame.size.width).p(px(6.)).flex().flex_col()).occlude();
        let Some(path) = self.path.clone() else { return menu };
        let reveal = path.clone();
        menu.child(menu_row("more-open", "external", "Open in editor", None).on_click(cx.listener(move |_, _: &ClickEvent, _, cx| {
            cx.open_with_system(Path::new(&path));
            cx.emit(MoreEvent::Done);
        })))
        .child(menu_row("more-reveal", "folder", channel::reveal_in_file_manager!(), None).on_click(cx.listener(
            move |_, _: &ClickEvent, _, cx| {
                cx.reveal_path(Path::new(&reveal));
                cx.emit(MoreEvent::Done);
            },
        )))
    }
}

impl Desktop {
    pub(super) fn more_view(&mut self, cx: &mut Context<Self>) -> Div {
        let path = match self.active_doc(cx) {
            Some(Doc::File(p)) => Some(p),
            Some(Doc::Diff(p) | Doc::CommitFile { path: p, .. } | Doc::PrFile { path: p, .. } | Doc::CompareFile { path: p, .. }) => {
                self.cwd(cx).map(|cwd| format!("{cwd}/{p}"))
            }
            Some(Doc::Commit(_)) | None => None,
        };
        let more = self.panels.read(cx).more.clone();
        more.update(cx, |m, cx| m.show(path.filter(|_| self.screen == Screen::Sessions), cx));
        div().absolute().inset_0().child(more)
    }

    pub(crate) fn on_more_event(&mut self, _: &Entity<MoreMenu>, ev: &MoreEvent, window: &mut Window, cx: &mut Context<Self>) {
        match ev {
            MoreEvent::Done => self.close_overlay(window, cx),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::MoreMenu;
    use gpui_kit::{Bounds, point, px, size};

    #[test]
    fn the_menu_overlaps_the_pane_it_opens_in_but_not_the_one_beside_it() {
        let menu = MoreMenu { at: point(px(900.), px(40.)), ..MoreMenu::default() };
        let page = |x: f32| Bounds::new(point(px(x), px(80.)), size(px(400.), px(600.)));
        assert!(menu.frame().intersects(&page(700.)));
        assert!(!menu.frame().intersects(&page(0.)));
    }
}
