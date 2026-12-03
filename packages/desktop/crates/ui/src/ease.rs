//! CSS timing curves, so motion ported from a web design keeps its exact feel.

/// CSS `cubic-bezier(x1, y1, x2, y2)`: the curve's y at the point where its x is the elapsed fraction.
pub fn cubic_bezier(x1: f32, y1: f32, x2: f32, y2: f32) -> impl Fn(f32) -> f32 + Clone {
    let axis = |a: f32, b: f32| move |t: f32| ((1. - 3. * b + 3. * a) * t + (3. * b - 6. * a)) * t * t + 3. * a * t;
    let (x, y) = (axis(x1, x2), axis(y1, y2));
    let slope = move |t: f32| 3. * (1. - 3. * x2 + 3. * x1) * t * t + 2. * (3. * x2 - 6. * x1) * t + 3. * x1;
    move |p: f32| {
        let p = p.clamp(0., 1.);
        let mut t = p;
        for _ in 0..8 {
            let d = slope(t);
            if d.abs() < 1e-6 {
                break;
            }
            t = (t - (x(t) - p) / d).clamp(0., 1.);
        }
        // Newton can stall on a flat stretch; bisection always lands.
        if (x(t) - p).abs() > 1e-4 {
            let (mut lo, mut hi) = (0., 1.);
            for _ in 0..24 {
                t = (lo + hi) / 2.;
                if x(t) < p { lo = t } else { hi = t }
            }
        }
        y(t)
    }
}

/// The panel's `cubic-bezier(.2, .8, .2, 1)`.
pub fn glide() -> impl Fn(f32) -> f32 + Clone {
    cubic_bezier(0.2, 0.8, 0.2, 1.)
}

/// CSS `ease`.
pub fn css_ease() -> impl Fn(f32) -> f32 + Clone {
    cubic_bezier(0.25, 0.1, 0.25, 1.)
}

#[cfg(test)]
mod tests {
    use super::{cubic_bezier, glide};

    #[test]
    fn a_curve_starts_at_zero_and_ends_at_one() {
        let e = glide();
        assert!(e(0.).abs() < 1e-4);
        assert!((e(1.) - 1.).abs() < 1e-4);
    }

    #[test]
    fn the_linear_curve_is_the_identity() {
        let e = cubic_bezier(0., 0., 1., 1.);
        for p in [0.1, 0.25, 0.5, 0.9] {
            assert!((e(p) - p).abs() < 1e-3, "{p} gave {}", e(p));
        }
    }

    #[test]
    fn glide_is_most_of_the_way_there_halfway_through() {
        // Browsers give cubic-bezier(.2,.8,.2,1) ≈ 0.9 at half time.
        let e = glide();
        assert!(e(0.5) > 0.85 && e(0.5) < 0.95, "{}", e(0.5));
        assert!(e(0.25) < e(0.5) && e(0.5) < e(0.75));
    }

    #[test]
    fn progress_outside_the_animation_is_held_at_its_ends() {
        let e = glide();
        assert!(e(-1.).abs() < 1e-4);
        assert!((e(2.) - 1.).abs() < 1e-4);
    }
}
