use crate::ease::cubic_bezier;
use gpui_kit::*;
use std::time::{Duration, Instant};

/// How long a morphing label holds the old text's width; after it, the label reads the new text plainly.
pub const MORPH: Duration = Duration::from_millis(280);
const OUT: f32 = 180.;
const IN: f32 = 260.;
const UNDIM: f32 = 200.;
const RISE: f32 = 4.;

/// Each layer's opacity and vertical offset, and the whole label's opacity.
#[derive(Debug, PartialEq)]
struct Frame {
    old: (f32, f32),
    new: (f32, f32),
    opacity: f32,
}

/// The label `ms` into a morph: the old text lifting and fading, the new settling up from below, the label undimming.
fn frame(ms: f32) -> Frame {
    let out = cubic_bezier(0.42, 0., 1., 1.)((ms / OUT).clamp(0., 1.));
    let settle = cubic_bezier(0.23, 1., 0.32, 1.)((ms / IN).clamp(0., 1.));
    let undim = cubic_bezier(0., 0., 0.58, 1.)((ms / UNDIM).clamp(0., 1.));
    Frame { old: (1. - out, -RISE * out), new: (settle, RISE * (1. - settle)), opacity: 0.5 + 0.5 * undim }
}

/// `to` replacing `from` in place since `since`; the label keeps `from`'s width until the swap ends.
pub fn morph(id: impl Into<ElementId>, from: SharedString, to: SharedString, since: Instant) -> AnimationElement<Div> {
    div().relative().min_w_0().with_animation(id, Animation::new(MORPH), move |d, _| {
        let ms = since.elapsed().as_secs_f32() * 1000.;
        if ms >= MORPH.as_secs_f32() * 1000. {
            return d.child(div().truncate().child(to.clone()));
        }
        let f = frame(ms);
        // The old text stays in the flow, so the label holds its width and its neighbours don't shift mid-swap.
        d.opacity(f.opacity)
            .child(div().relative().top(px(f.old.1)).opacity(f.old.0).truncate().child(from.clone()))
            .child(div().absolute().left_0().right_0().top(px(f.new.1)).opacity(f.new.0).truncate().child(to.clone()))
    })
}

#[cfg(test)]
mod tests {
    use super::{Frame, frame};

    fn near(a: f32, b: f32) -> bool {
        (a - b).abs() < 1e-3
    }

    #[test]
    fn a_morph_starts_on_the_dimmed_old_text() {
        let Frame { old, new, opacity } = frame(0.);
        assert!(near(old.0, 1.) && near(old.1, 0.));
        assert!(near(new.0, 0.) && near(new.1, 4.));
        assert!(near(opacity, 0.5));
    }

    #[test]
    fn the_old_text_is_gone_by_180ms_and_the_label_undimmed_by_200ms() {
        let f = frame(180.);
        assert!(near(f.old.0, 0.) && near(f.old.1, -4.));
        assert!(near(frame(200.).opacity, 1.));
    }

    #[test]
    fn the_new_text_settles_at_rest_by_260ms() {
        let f = frame(260.);
        assert!(near(f.new.0, 1.) && near(f.new.1, 0.));
    }

    #[test]
    fn the_new_text_rises_quickly_then_eases_in() {
        assert!(frame(65.).new.0 > 0.5, "a quarter of the way through it is mostly there");
        assert!(frame(30.).new.1 < frame(10.).new.1);
    }
}
