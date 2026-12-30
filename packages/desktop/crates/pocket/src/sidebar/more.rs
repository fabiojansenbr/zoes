use super::Sidebar;
use super::aside::{AsideFrame, BOX_PAD, ProjectFrame, SidebarEvent, TreeFrame};
use super::fold::{self, Fold};
use gpui_kit::*;
use theme::*;

#[derive(PartialEq)]
pub(crate) enum Shelved {
    Projects(Vec<ProjectFrame>),
    Sessions(Vec<TreeFrame>),
}

/// What is quiet, under the rest of the list.
#[derive(PartialEq)]
pub(crate) struct ShelfFrame {
    pub(super) open: bool,
    /// Whether it holds projects rather than sessions.
    pub(super) by_project: bool,
    pub(super) rows: Option<Shelved>,
}

impl Sidebar {
    pub(super) fn shelf(&self, s: &ShelfFrame, rf: &AsideFrame, cx: &mut Context<Self>) -> AnyElement {
        let label = if s.by_project { "Quiet projects" } else { "Quiet" };
        let head = div()
            .id("aside-shelf")
            .h(px(ui::SIDEBAR_ROW_H))
            .px(px(6.))
            .flex()
            .flex_none()
            .items_center()
            .gap(px(6.))
            .cursor_pointer()
            .child(ui::section_label(i18n::t(label)))
            .child(icon(if s.open { "chevron-down" } else { "chevron-right" }, 11., TEXT_4))
            .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::ToggleFold(Fold::Shelf))));
        let rows: Vec<(AnyElement, f32)> = match &s.rows {
            None => vec![],
            Some(Shelved::Projects(blocks)) => blocks.iter().enumerate().map(|(at, b)| self.project_block(b, at, false, rf, cx)).collect(),
            Some(Shelved::Sessions(rows)) => rows.iter().map(|r| (self.tree_row(r, None, "", rf, cx), r.height())).collect(),
        };
        let height = fold::stacked(rows.iter().map(|r| r.1), 1.);
        let rows = div().px(px(BOX_PAD)).flex().flex_col().gap(px(1.)).children(rows.into_iter().map(|r| r.0));
        div().flex().flex_col().flex_none().child(head).child(fold::springing("aside-shelf-fold", s.open, height, div().child(rows))).into_any_element()
    }
}
