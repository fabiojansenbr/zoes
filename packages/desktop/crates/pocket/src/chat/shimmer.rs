use gpui_kit::*;
use std::time::Duration;
use theme::*;

const SWEEP: Duration = Duration::from_millis(2200);

/// How lit `x` across a label (0 to 1) is `t` through a sweep: a peak a label wide each side travels from the label's
/// left edge to two labels on, the next one following, as the design's repeating background does.
fn amount(x: f32, t: f32) -> f32 {
    ((x - 2. * t).rem_euclid(2.) - 1.).abs()
}

/// A label in `base` with a band of light sweeping across it: what's at work right now.
pub(crate) fn shimmer(id: impl Into<ElementId>, text: impl Into<SharedString>, base: Token) -> AnimationElement<Div> {
    let text = text.into();
    let (base, peak): (Hsla, Hsla) = (base.into(), TEXT.into());
    // Uncapped, a repeating animation redraws the whole window every vsync.
    div().with_animation(id, Animation::new(SWEEP).repeat_synced().with_max_fps(20.), move |d, t| {
        let n = text.chars().count().max(1) as f32;
        let runs: Vec<_> = text
            .char_indices()
            .enumerate()
            .map(|(i, (at, c))| {
                let lit = amount((i as f32 + 0.5) / n, t);
                (at..at + c.len_utf8(), ui::painted(ui::toward(base, peak, lit)))
            })
            .collect();
        d.whitespace_nowrap().overflow_hidden().child(StyledText::new(text.clone()).with_highlights(runs))
    })
}

/// What's at work as a live row says it: a `TEXT_4` label swept to `TEXT`, or held at `TEXT_2` with motion reduced.
pub(crate) fn live_shimmer(id: impl Into<ElementId>, text: impl Into<SharedString>, reduce_motion: bool) -> AnyElement {
    if reduce_motion {
        div().whitespace_nowrap().overflow_hidden().text_color(TEXT_2).child(text.into()).into_any_element()
    } else {
        shimmer(id, text, TEXT_4).into_any_element()
    }
}

#[cfg(test)]
mod tests {
    use super::amount;

    #[test]
    fn a_band_a_label_wide_each_side_travels_two_labels_per_sweep() {
        assert_eq!([amount(0., 0.), amount(0.5, 0.), amount(1., 0.)], [1., 0.5, 0.]);
        assert_eq!([amount(0.5, 0.25), amount(1., 0.5)], [1., 1.]);
        assert_eq!(amount(0., 0.5), 0.);
    }

    #[test]
    fn a_sweep_ends_where_the_next_starts() {
        for x in [0., 0.3, 0.9] {
            assert!((amount(x, 0.) - amount(x, 1.)).abs() < 1e-5);
        }
    }
}
