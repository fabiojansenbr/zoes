use super::aside::{ProjectFrame, SidebarEvent};
use super::{Kind, Sidebar, fold};
use crate::util::{LOCAL_ICON, WORKTREE_ICON};
use gpui_kit::*;
use std::time::Duration;
use theme::*;

#[derive(Default)]
pub(super) struct ProjectPreview {
    pub(super) path: Option<String>,
    target: Option<String>,
    inside: bool,
    timer: Option<Task<()>>,
}

impl ProjectPreview {
    pub(super) fn point(&mut self, path: &str, over: bool) -> bool {
        if over {
            self.target = Some(path.to_string());
        } else if self.target.as_deref() == Some(path) {
            self.target = None;
        } else {
            return false;
        }
        true
    }

    fn pending(&self) -> bool {
        !self.inside && self.target != self.path
    }
}

impl Sidebar {
    pub(super) fn update_preview(&mut self, cx: &mut Context<Self>) {
        self.preview.timer = None;
        if !self.preview.pending() {
            return;
        }
        // Let the pointer pass over another row on its way to the menu.
        self.preview.timer = Some(cx.spawn(async move |this, cx| {
            cx.background_executor().timer(Duration::from_millis(180)).await;
            this.update(cx, |s, cx| {
                s.preview.path = s.preview.target.clone().filter(|_| !cx.has_active_drag() && !s.menu_open(cx));
                cx.notify();
            })
            .ok();
        }));
    }

    pub(super) fn project_preview(&self, p: &ProjectFrame, cx: &mut Context<Self>) -> Div {
        const GAP: f32 = 16.;
        const WIDTH: f32 = 244.;
        const PAD: f32 = 6.;
        const ROW: f32 = ui::MENU_ROW_H;
        let pick = |event: SidebarEvent| {
            cx.listener(move |this, _: &ClickEvent, _, cx| {
                this.preview = ProjectPreview::default();
                cx.notify();
                cx.emit(event.clone());
            })
        };
        let new = ui::menu_row("aside-preview-new", "plus", "New", None).text_color(TEXT_2).on_click(pick(SidebarEvent::NewPlace(p.path.clone())));
        let sessions: Vec<_> = p
            .rows
            .iter()
            .enumerate()
            .map(|(ix, f)| {
                let worktree = f.kind == Kind::Worktree;
                let glyph = if worktree { WORKTREE_ICON } else { LOCAL_ICON };
                let mark = Self::tree_mark(f).unwrap_or_else(|| icon(glyph, 14., TEXT_3).into_any_element());
                let tree = (f.kind != Kind::Own).then(|| f.key.clone());
                ui::menu_pick(("aside-preview-session", ix), mark, &f.label, f.selected).on_click(pick(SidebarEvent::SelectTree {
                    project: f.project.clone(),
                    tree,
                    progress: worktree,
                }))
            })
            .collect();
        let list_height = ROW * sessions.len().min(10) as f32;
        let list = div().id(("aside-preview-rows", p.ix)).flex().flex_col().overflow_y_scroll();
        // Keep the gap hoverable without blocking the sidebar's resize handle.
        let hover = div().id("aside-preview-hover").absolute().inset_0().left(px(-GAP)).on_hover(cx.listener(|this, over: &bool, _, cx| {
            this.preview.inside = *over;
            this.update_preview(cx);
            cx.notify();
        }));
        let panel = ui::pop(div().id("aside-project-preview"))
            .flex()
            .flex_col()
            .occlude()
            .on_mouse_down_out(cx.listener(|this, _: &MouseDownEvent, _, cx| {
                this.preview = ProjectPreview::default();
                cx.notify();
            }))
            .child(hover);
        // Snap the final bounds once so the origin stays put even near the bottom of the window.
        let frame = div().w(px(WIDTH)).h(px(2. * PAD + ROW + list_height));
        let open = self.preview.inside || self.preview.target.as_ref() == Some(&p.path);
        let menu = anchored().snap_to_window_with_margin(px(8.)).with_spring(
            ("aside-preview-motion", p.ix),
            SpringAnimation::new(fold::BOUNCE).to(open).from(false),
            move |anchor, t| {
                if t.0 <= 0. {
                    return anchor;
                }
                let scale = 0.9 + 0.1 * t.0;
                let size = |n| px(n * scale);
                let row = |d| ui::scale_menu_row(d, scale);
                let panel = panel
                    .w(size(WIDTH))
                    .p(size(PAD))
                    .rounded(size(R_POPOVER))
                    .opacity(t.0.min(1.))
                    .child(row(new))
                    .child(list.h(size(list_height)).children(sessions.into_iter().map(row)));
                anchor.child(frame.child(panel))
            },
        );
        div().absolute().top(px(-3.)).right(px(-GAP)).child(deferred(menu).with_priority(1))
    }
}

#[cfg(test)]
mod tests {
    use super::ProjectPreview;

    #[test]
    fn crossing_another_row_into_the_preview_keeps_the_current_project() {
        let mut preview = ProjectPreview { path: Some("a".into()), ..Default::default() };
        preview.point("b", true);
        assert!(preview.pending());
        assert!(!preview.point("a", false));
        assert_eq!(preview.target.as_deref(), Some("b"));
        preview.inside = true;
        assert!(!preview.pending());
        preview.point("b", false);
        assert!(!preview.pending());
        preview.inside = false;
        assert!(preview.pending());
        preview.point("a", true);
        assert!(!preview.pending());
    }
}
