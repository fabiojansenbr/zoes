use super::drop::{caret, half, pane_aim, top_index};
use super::{Panels, PanelsEvent};
use gpui_kit::*;
use theme::*;
use workspace::tree::{Edge, PaneId, Rect};

/// A top tab held below the bar, over the panes.
pub(super) struct Held {
    from: usize,
    /// The pane and edge it would drop at.
    aim: Option<(PaneId, Edge)>,
}

impl Panels {
    /// Follows top tab `i`, held below the bar, over worktree `tree`'s panes, redrawing only when where it would drop changes.
    pub(super) fn aim_top(&mut self, i: usize, at: (f32, f32), cx: &mut Context<Self>) {
        let Some(tree) = self.tree() else { return };
        let Some(w) = self.workspaces.read(cx).get(tree) else { return };
        let aim = pane_aim(&w.tree.drawn_layout(self.bounds), at, None);
        let held = self.pane_drag.get_or_insert(Held { from: i, aim: None });
        if held.aim != aim {
            held.aim = aim;
            cx.notify();
        }
    }

    /// Moves the held top tab's panes beside the pane it was aimed at; true if it was aimed at one.
    pub(super) fn drop_top(&mut self, cx: &mut Context<Self>) -> bool {
        let Some(Held { from: i, aim: Some((pane, edge)), .. }) = self.pane_drag.take() else { return false };
        if self.edit(cx, |w| w.place_top(i, pane, edge)).is_none() {
            return false;
        }
        cx.emit(PanelsEvent::Moved);
        true
    }

    /// Which top tab of worktree `tree` a drop at `(x, y)` lands before, if the pointer is on the bar.
    pub(super) fn bar_index(&self, tree: &str, (x, y): (f32, f32), cx: &App) -> Option<usize> {
        let b = self.top.read(cx).bounds;
        (b.x <= x && x < b.x + b.w && b.y <= y && y < b.y + b.h).then(|| top_index(&self.top_slots(tree, cx), x))
    }

    fn top_slots(&self, tree: &str, cx: &App) -> Vec<(f32, f32)> {
        self.workspaces.read(cx).get(tree).map(|w| self.top.read(cx).slots(w.others.len() + 1)).unwrap_or_default()
    }

    /// The caret before top tab `i` of worktree `tree`, within the box whose origin is `o`.
    pub(super) fn top_caret(&self, tree: &str, i: usize, o: Rect, cx: &App) -> Option<Div> {
        let x = caret(&self.top_slots(tree, cx), i)?;
        let b = self.top.read(cx).bounds;
        Some(div().absolute().left(px(x - 1. - o.x)).top(px(b.y + 7. - o.y)).w(px(2.)).h(px(26.)).rounded(px(1.)).bg(ACCENT))
    }

    /// Where the held top tab would drop in worktree `tree`: the half of the pane it would take, edged on its side.
    /// Drawn within the box that starts at the bar.
    pub(super) fn pane_marks(&self, tree: &str, cx: &App) -> Option<Deferred> {
        let (p, edge) = self.pane_drag.as_ref()?.aim?;
        let (o, w) = (self.top.read(cx).bounds, self.workspaces.read(cx).get(tree)?);
        let place = |r: Rect| div().absolute().left(px(r.x - o.x)).top(px(r.y - o.y)).w(px(r.w)).h(px(r.h));
        let r = w.tree.drawn_layout(self.bounds).into_iter().find(|&(q, _)| q == p)?.1;
        let line = match edge {
            Edge::Left => Rect { w: 2., ..r },
            Edge::Right => Rect { x: r.x + r.w - 2., w: 2., ..r },
            Edge::Top => Rect { h: 2., ..r },
            Edge::Bottom => Rect { y: r.y + r.h - 2., h: 2., ..r },
        };
        let mark = div().absolute().inset_0().child(place(half(r, edge)).bg(Hsla::from(ACCENT).opacity(0.15))).child(place(line).bg(ACCENT));
        Some(deferred(div().absolute().inset_0().child(mark)))
    }
}
