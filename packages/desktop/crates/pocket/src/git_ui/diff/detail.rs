use crate::desktop::chrome::{SEAM, seam_handle};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;
use workspace::tree::{Axis, PaneId};

/// The keys the Changes and Files panels keep their previews under, apart from any pane's tabs so a preview never takes over a tab.
pub(crate) const CHANGES_PREVIEW: PaneId = PaneId::MAX;
pub(crate) const FILES_PREVIEW: PaneId = PaneId::MAX - 1;

/// Whether `pane` is a panel's preview, kept while no pane holds it.
pub(crate) fn is_preview(pane: PaneId) -> bool {
    pane >= FILES_PREVIEW
}

/// How a Changes or Files panel lays out its list and the file it previews, by its own width.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub(crate) enum Mode {
    /// The preview slides over the list.
    Narrow,
    /// The list keeps a column beside the preview.
    #[default]
    Columns,
    /// As `Columns`, with room for a diff's two sides.
    Wide,
}

pub(crate) fn mode(width: f32) -> Mode {
    match width {
        w if w >= 960. => Mode::Wide,
        w if w >= 560. => Mode::Columns,
        _ => Mode::Narrow,
    }
}

const MIN_LIST: f32 = 200.;
const MIN_DETAIL: f32 = 280.;

/// The list column's width beside the preview in a panel `width` wide: where its seam was `dragged` to, else its own share, leaving the preview its floor.
pub(crate) fn list_width(width: f32, dragged: Option<f32>) -> f32 {
    dragged.unwrap_or((width * 0.32).clamp(260., 340.)).min(width - MIN_DETAIL).max(MIN_LIST)
}

/// What a list column's seam carries while dragged: the seam's id, so another panel's drag moves only its own list.
pub(crate) struct ListSeam(&'static str);

/// The seam on a list column's edge at `x`: drag it to resize the list, double-click it to give the list its own width back.
pub(crate) fn list_seam<T: 'static>(id: &'static str, x: f32, set: fn(&mut T, Option<f32>), cx: &mut Context<T>) -> Stateful<Div> {
    let reset = move |this: &mut T, cx: &mut Context<T>| {
        set(this, None);
        cx.notify();
    };
    seam_handle(id, Axis::Row, reset, cx).left(px(x - SEAM / 2.)).on_drag(ListSeam(id), |_, _, _, cx| {
        cx.stop_propagation();
        cx.new(|_| EmptyView)
    })
}

/// Moves the list's edge to where seam `id` is dragged, measured from the panel's left.
pub(crate) fn on_list_seam<T: 'static>(
    id: &'static str,
    set: fn(&mut T, Option<f32>),
    cx: &mut Context<T>,
) -> impl Fn(&DragMoveEvent<ListSeam>, &mut Window, &mut App) + 'static {
    cx.listener(move |this, e: &DragMoveEvent<ListSeam>, _, cx| {
        if e.drag(cx).0 == id {
            set(this, Some(f32::from(e.event.position.x - e.bounds.left())));
            cx.notify();
        }
    })
}

/// A diff shows its sides apart only where the settings ask and there is room; the setting itself is kept either way.
pub(crate) fn splits(pref: bool, mode: Mode) -> bool {
    pref && mode == Mode::Wide
}

/// A path's folders, each its own crumb, and its name.
pub(crate) fn crumbs(path: &str) -> (Vec<&str>, &str) {
    let mut parts: Vec<&str> = path.split('/').filter(|p| !p.is_empty()).collect();
    let name = parts.pop().unwrap_or_default();
    (parts, name)
}

/// A panel's width, measured as it lays out; `on` is told each time and returns whether the change needs a redraw.
pub(crate) fn measure<V: 'static>(cx: &mut Context<V>, on: impl Fn(&mut V, f32, &mut Context<V>) -> bool + 'static) -> impl IntoElement {
    let this = cx.weak_entity();
    canvas(
        move |b, _, cx| {
            this.update(cx, |v, cx| {
                if on(v, f32::from(b.size.width), cx) {
                    crate::region::notify_after_draw(cx);
                }
            })
            .ok();
        },
        |_, _, _, _| {},
    )
    .absolute()
    .size_full()
}

/// What sits in the preview while nothing is picked.
pub(crate) fn blank(glyph: &'static str, text: &'static str) -> Div {
    div()
        .flex_1()
        .min_w_0()
        .flex()
        .flex_col()
        .items_center()
        .justify_center()
        .gap(px(8.))
        .text_size(px(13.))
        .text_color(TEXT_3)
        .child(icon(glyph, 22., TEXT_4))
        .child(text)
}

/// The preview's head: back to the list while it covers it, the path, and the controls a caller adds.
pub(crate) struct Head<'a> {
    pub(crate) path: &'a str,
    pub(crate) mode: Mode,
    /// The list's name, for the back button.
    pub(crate) back_to: &'static str,
    pub(crate) totals: Option<(usize, usize)>,
}

type Act<V> = Box<dyn Fn(&mut V, &mut Window, &mut Context<V>)>;

impl Head<'_> {
    /// `controls` sit before More; `close` shuts the preview from the back button or ✕.
    pub(crate) fn render<V: 'static>(self, controls: Option<AnyElement>, more: AnyElement, close: Act<V>, cx: &mut Context<V>) -> Div {
        let narrow = self.mode == Mode::Narrow;
        let close = std::rc::Rc::new(close);
        let (dirs, name) = crumbs(self.path);
        let back = narrow.then(|| {
            let close = close.clone();
            div()
                .id("preview-back")
                .h(px(28.))
                .pl(px(4.))
                .pr(px(8.))
                .flex()
                .flex_none()
                .items_center()
                .gap(px(2.))
                .rounded(px(7.))
                .cursor_pointer()
                .text_color(TEXT_2)
                .font_weight(FontWeight::MEDIUM)
                .hover(|s| s.bg(FILL_2).text_color(TEXT))
                .active(|s| s.bg(FILL_3))
                .child(icon("back", 15., TEXT_2))
                .child(self.back_to)
                .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| close(this, window, cx)))
        });
        let slash = || div().flex_none().child("/");
        let crumbs = div()
            .flex_1()
            .min_w_0()
            .flex()
            .items_center()
            .gap(px(6.))
            .overflow_hidden()
            .whitespace_nowrap()
            .text_size(px(12.5))
            .text_color(TEXT_3)
            .when(!narrow, |d| d.children(dirs.into_iter().flat_map(|dir| [div().min_w(px(12.)).flex_shrink(100.).truncate().child(dir.to_string()), slash()])))
            .child(div().min_w_0().truncate().text_color(TEXT).font_weight(FontWeight::MEDIUM).child(name.to_string()));
        let totals = self.totals.map(|(added, removed)| {
            div()
                .flex()
                .flex_none()
                .gap(px(6.))
                .font_family(MONO)
                .text_size(px(11.5))
                .child(div().text_color(SUCCESS_TEXT).child(format!("+{added}")))
                .child(div().text_color(FAILED_TEXT).child(format!("−{removed}")))
        });
        let x = (!narrow).then(|| {
            ui::glyph_frame("preview-close", 20., 20., 5.)
                .hover(|s| s.bg(FILL_2))
                .active(|s| s.bg(FILL_3))
                .child(icon("x", 12., TEXT_2))
                .on_click(cx.listener(move |this, _: &ClickEvent, window, cx| close(this, window, cx)))
        });
        div()
            .h(px(40.))
            .flex_none()
            .pl(px(if narrow { 6. } else { 14. }))
            .pr(px(6.))
            .flex()
            .items_center()
            .gap(px(8.))
            .border_b(px(1.))
            .border_color(SEPARATOR)
            .children(back)
            .child(crumbs)
            .children(totals)
            .children(controls)
            .child(more)
            .children(x)
    }
}

#[cfg(test)]
mod tests {
    use super::{Mode, crumbs, list_width, mode, splits};

    #[test]
    fn a_panel_previews_over_its_list_below_560_beside_it_from_560_and_with_room_for_two_sides_from_960() {
        assert_eq!([0., 559., 560., 959., 960., 2000.].map(mode), [Mode::Narrow, Mode::Narrow, Mode::Columns, Mode::Columns, Mode::Wide, Mode::Wide]);
    }

    #[test]
    fn the_list_column_takes_a_third_of_the_panel_within_260_and_340() {
        assert_eq!([560., 900., 1200.].map(|w| list_width(w, None)), [260., 288., 340.]);
    }

    #[test]
    fn a_dragged_list_keeps_the_preview_its_floor() {
        assert_eq!(list_width(900., Some(500.)), 500.);
        assert_eq!(list_width(900., Some(800.)), 620.);
        assert_eq!(list_width(900., Some(50.)), 200.);
    }

    #[test]
    fn a_diff_splits_only_when_asked_and_wide_enough() {
        assert!(splits(true, Mode::Wide));
        assert!(!splits(true, Mode::Columns));
        assert!(!splits(false, Mode::Wide));
    }

    #[test]
    fn crumbs_are_each_folder_then_the_name() {
        assert_eq!(crumbs("src/components/Button.tsx"), (vec!["src", "components"], "Button.tsx"));
        assert_eq!(crumbs("README.md"), (vec![], "README.md"));
        assert_eq!(crumbs("/r/a.rs"), (vec!["r"], "a.rs"));
    }
}
