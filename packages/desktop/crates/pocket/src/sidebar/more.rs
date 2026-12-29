//! What the Active list folds away: the line under a project counting its working and quiet rows, and the shelf of what is quiet.

use super::Sidebar;
use super::aside::{AsideFrame, BOX_PAD, ProjectFrame, SidebarEvent, TreeFrame, rows_height};
use super::fold::{self, Fold};
use crate::desktop::chrome::id;
use crate::terminal_view::context::thousands;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

const LINE_H: f32 = 28.;

/// One half of a project's line.
#[derive(Default, PartialEq)]
pub(crate) struct Part {
    pub(super) count: usize,
    pub(super) open: bool,
    pub(super) rows: Vec<TreeFrame>,
}

impl Part {
    fn height(&self) -> f32 {
        if self.open { rows_height(&self.rows) } else { 0. }
    }
}

#[derive(Default, PartialEq)]
pub(crate) struct More {
    pub(super) working: Part,
    pub(super) quiet: Part,
}

impl More {
    pub(super) fn is_empty(&self) -> bool {
        self.working.count + self.quiet.count == 0
    }

    pub(super) fn height(&self) -> f32 {
        if self.is_empty() { 0. } else { LINE_H + self.working.height() + self.quiet.height() }
    }
}

#[derive(PartialEq)]
pub(crate) enum Shelved {
    Projects(Vec<ProjectFrame>),
    Sessions(Vec<TreeFrame>),
}

/// What is quiet, under the rest of the list.
#[derive(PartialEq)]
pub(crate) struct ShelfFrame {
    pub(super) open: bool,
    pub(super) count: usize,
    /// Whether it holds projects rather than sessions.
    pub(super) by_project: bool,
    pub(super) rows: Option<Shelved>,
}

impl Sidebar {
    /// `p`'s line, and the rows each half of it opens.
    pub(super) fn more_rows(&self, p: &ProjectFrame, rf: &AsideFrame, cx: &mut Context<Self>) -> Vec<AnyElement> {
        let More { working, quiet } = &p.more;
        if p.more.is_empty() {
            return vec![];
        }
        let path = p.path.as_str();
        let half = |part: &Part, name: &str, label: &str, fold: Fold| {
            div()
                .id(id(format!("aside-more-{name}:{path}")))
                .h_full()
                .flex()
                .flex_none()
                .items_center()
                .cursor_pointer()
                .when(part.open, |d| d.text_color(TEXT))
                .hover(|s| s.text_color(TEXT))
                .child(i18n::tf(label, &[&thousands(part.count as u64)]))
                .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::ToggleFold(fold.clone()))))
        };
        let spinner = (working.count > 0).then(|| ui::indicator(id(format!("aside-more-spin:{path}")), Some(ui::State::Working))).flatten();
        let halves = [
            (working.count > 0).then(|| half(working, "working", "{} working", Fold::Working(path.to_string())).into_any_element()),
            (working.count > 0 && quiet.count > 0).then(|| div().mx(px(5.)).text_color(TEXT_4).child("\u{b7}").into_any_element()),
            (quiet.count > 0).then(|| half(quiet, "quiet", "{} quiet", Fold::Quiet(path.to_string())).into_any_element()),
        ];
        let line = div()
            .h(px(LINE_H))
            .pl(px(16.))
            .flex()
            .items_center()
            .whitespace_nowrap()
            .text_size(px(ui::SIDEBAR_META_TEXT))
            .text_color(TEXT_3)
            .child(ui::mark_slot(div().children(spinner)).mr(px(7.)))
            .children(halves.into_iter().flatten());
        let mut opened = |part: &Part, name: &str| {
            let rows: Vec<AnyElement> = part.rows.iter().map(|r| self.tree_row(r, None, "", rf, cx)).collect();
            let rows = div().flex().flex_col().gap(px(1.)).when(!rows.is_empty(), |d| d.pt(px(1.))).children(rows);
            fold::springing(id(format!("aside-more-fold-{name}:{path}")), part.open, rows_height(&part.rows), div().child(rows)).into_any_element()
        };
        vec![line.into_any_element(), opened(working, "working"), opened(quiet, "quiet")]
    }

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
            .child(ui::group_count(s.count))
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
