//! The cards' charts, each one painted canvas: a minute of bars, newest at the right edge, and a donut of shares.

use gpui_kit::*;
use hosts::stats::WINDOW;

/// Where each value lands in a `w`×`h` box scaled to `max`: `ages` says how many seconds before the newest reading
/// each was taken, so a slow host's sparse readings keep their place in the minute.
fn points(values: &[f32], ages: &[f32], max: f32, w: f32, h: f32) -> Vec<(f32, f32)> {
    let step = w / (WINDOW - 1) as f32;
    let max = if max > 0. { max } else { 1. };
    values.iter().zip(ages).map(|(v, age)| (w - age * step, h - (v / max).clamp(0., 1.) * h)).filter(|p| p.0 >= 0.).collect()
}

/// The largest value, so a rate chart fills its height; never below `floor`, so near-silence stays flat.
pub(super) fn top(traces: &[&[f32]], floor: f32) -> f32 {
    traces.iter().flat_map(|t| t.iter().copied()).fold(floor, f32::max)
}

/// A zero reading still shows a sliver, so the minute reads as a row of bars.
pub(super) fn bars(values: Vec<f32>, ages: Vec<f32>, max: f32, color: Hsla) -> impl IntoElement {
    canvas(
        |_, _, _| (),
        move |b, _, window, _| {
            let (w, h) = (f32::from(b.size.width), f32::from(b.size.height));
            let width = (w / (WINDOW - 1) as f32 * 0.55).max(1.);
            // A bar starts at its point, so the points span a bar less than the box and the newest stays inside it.
            for (x, y) in points(&values, &ages, max, w - width, h) {
                let top = y.min(h - 2.);
                let bar = Bounds::new(point(b.origin.x + px(x), b.origin.y + px(top)), size(px(width), px(h - top)));
                window.paint_quad(fill(bar, color).corner_radii(px((width / 2.).min(1.5))));
            }
        },
    )
    .size_full()
}

/// The point at `turn` of the way round a circle from twelve o'clock, clockwise.
fn on_circle(cx: f32, cy: f32, r: f32, turn: f32) -> (f32, f32) {
    let a = turn * std::f32::consts::TAU - std::f32::consts::FRAC_PI_2;
    (cx + r * a.cos(), cy + r * a.sin())
}

/// A ring split into `slices` by their share of the whole, from twelve o'clock clockwise, over `track`.
pub(super) fn donut(slices: Vec<(f32, Hsla)>, track: Hsla, thickness: f32) -> impl IntoElement {
    canvas(
        |_, _, _| (),
        move |b, _, window, _| {
            let d = f32::from(b.size.width).min(f32::from(b.size.height));
            let (cx, cy, r) = (d / 2., d / 2., (d - thickness) / 2.);
            let at = |(x, y): (f32, f32)| point(b.origin.x + px(x), b.origin.y + px(y));
            let arc = |from: f32, to: f32, color: Hsla, window: &mut Window| {
                let steps = ((to - from) * 120.).ceil().max(1.) as usize;
                let mut line = PathBuilder::stroke(px(thickness));
                line.move_to(at(on_circle(cx, cy, r, from)));
                (1..=steps).for_each(|i| line.line_to(at(on_circle(cx, cy, r, from + (to - from) * i as f32 / steps as f32))));
                if let Ok(path) = line.build() {
                    window.paint_path(path, color);
                }
            };
            arc(0., 1., track, window);
            let total: f32 = slices.iter().map(|s| s.0.max(0.)).sum();
            if total <= 0. {
                return;
            }
            let shown = slices.iter().filter(|s| s.0 / total > 0.004).count();
            let gap = if shown > 1 { 0.006 } else { 0. };
            let mut from = 0.;
            for (value, color) in &slices {
                let share = value.max(0.) / total;
                if share > 0.004 {
                    arc(from + gap / 2., (from + share - gap / 2.).max(from + gap / 2. + 0.001), *color, window);
                }
                from += share;
            }
        },
    )
    .size_full()
}

#[cfg(test)]
mod tests {
    use super::{on_circle, points, top};

    #[test]
    fn a_short_series_sits_at_the_right_edge_with_the_newest_value_last() {
        let pts = points(&[0., 50., 100.], &[2., 1., 0.], 100., 59., 10.);
        assert_eq!(pts, vec![(57., 10.), (58., 5.), (59., 0.)]);
    }

    #[test]
    fn sparse_readings_sit_where_their_time_falls_and_older_than_the_minute_drop_out() {
        let pts = points(&[1., 2., 3.], &[70., 30., 0.], 100., 59., 10.);
        assert_eq!(pts.iter().map(|p| p.0).collect::<Vec<_>>(), vec![29., 59.]);
    }

    #[test]
    fn values_past_the_scale_stay_inside_the_box_and_a_zero_scale_doesnt_divide_by_zero() {
        assert_eq!(points(&[200., -5.], &[1., 0.], 100., 59., 10.).iter().map(|p| p.1).collect::<Vec<_>>(), vec![0., 10.]);
        assert_eq!(points(&[3.], &[0.], 0., 59., 10.)[0].1, 0.);
    }

    #[test]
    fn a_rate_chart_scales_to_its_peak_but_never_below_its_floor() {
        assert_eq!(top(&[&[1., 9.], &[4.]], 2.), 9.);
        assert_eq!(top(&[&[0.5]], 2.), 2.);
    }

    #[test]
    fn the_circle_starts_at_twelve_and_turns_clockwise() {
        let round = |(x, y): (f32, f32)| (x.round(), y.round());
        assert_eq!(round(on_circle(10., 10., 5., 0.)), (10., 5.));
        assert_eq!(round(on_circle(10., 10., 5., 0.25)), (15., 10.));
        assert_eq!(round(on_circle(10., 10., 5., 0.5)), (10., 15.));
    }
}
