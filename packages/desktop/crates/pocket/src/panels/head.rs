use super::Panels;
use super::frame::BarFrame;
use crate::desktop::chrome::move_area;
use gpui_kit::*;
use workspace::tree::{PaneId, Rect};

/// What the panes' top corners hold in place of a bar: room for the traffic lights and the sidebar toggle at the left; the
/// side panel's toggle at the right.
pub(super) struct Head {
    pub(super) lead: Div,
    pub(super) trail: AnyElement,
}

/// The panes whose strips hold the head: the one at the card's top-left corner, and the one at its top-right. Before the card is
/// measured, the first and last drawn.
pub(super) fn ends(layout: &[(PaneId, Rect)], card: Rect) -> Option<(PaneId, PaneId)> {
    let at = |x: f32, y: f32| layout.iter().find(|(_, r)| (r.x - x).abs() <= 1. && (r.y - y).abs() <= 1.).map(|(p, _)| *p);
    let first = at(card.x, card.y).or_else(|| layout.first().map(|(p, _)| *p))?;
    let last = super::tools::corner(layout, card).or_else(|| layout.last().map(|(p, _)| *p))?;
    Some((first, last))
}

impl Panels {
    pub(super) fn head(&self, bar: BarFrame) -> Head {
        let BarFrame { pad, toggle, side_toggle, caption } = bar;
        let inset = pad - super::CARD_INSET - 1.;
        let lead = if let Some(toggle) = toggle {
            div().h_full().flex().flex_none().items_center().pl(px(inset.max(super::STRIP_PAD))).mr(px(4.)).child(toggle)
        } else {
            // The strip adds one gap between this drag area and the first tab.
            move_area(div()).w(px(inset.max(super::TAB_INSET) - super::strip::GAP)).h_full().flex_none()
        };
        let trail = div().self_stretch().flex().flex_none().items_center().pl(px(2.)).child(side_toggle).children(caption.map(super::strip_end));
        Head { lead, trail: trail.into_any_element() }
    }
}

#[cfg(test)]
mod tests {
    use super::ends;
    use workspace::tree::Rect;

    const CARD: Rect = Rect { x: 10., y: 40., w: 1000., h: 600. };

    fn at(x: f32, y: f32, w: f32, h: f32) -> Rect {
        Rect { x: CARD.x + x, y: CARD.y + y, w, h }
    }

    #[test]
    fn a_lone_pane_holds_both_ends_of_the_head() {
        assert_eq!(ends(&[(3, CARD)], CARD), Some((3, 3)));
    }

    #[test]
    fn the_head_runs_from_the_top_left_pane_to_the_top_right_one() {
        let layout = [(0, at(0., 300., 500., 300.)), (1, at(0., 0., 500., 300.)), (2, at(500., 0., 500., 600.))];
        assert_eq!(ends(&layout, CARD), Some((1, 2)));
    }

    #[test]
    fn before_the_card_is_measured_the_first_and_last_panes_hold_the_head() {
        assert_eq!(ends(&[(0, at(0., 0., 500., 600.)), (1, at(500., 0., 500., 600.))], Rect::default()), Some((0, 1)));
        assert_eq!(ends(&[], CARD), None);
    }
}
