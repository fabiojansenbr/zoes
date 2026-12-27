//! Zoe, the mint mascot that watches a create and winces when it fails.
use gpui_kit::*;
use std::sync::{Arc, LazyLock};

const BODY: [u32; 5] = [0x064b44, 0x13856a, 0x22bf91, 0x52eab1, 0xbeffde];
const EYE: u32 = 0xf7eedb;
const AMBER: u32 = 0xffc15e;
const RED: u32 = 0xff6b6b;

fn wool() -> Arc<RenderImage> {
    static MASK: LazyLock<image::RgbaImage> = LazyLock::new(|| {
        image::load_from_memory_with_format(include_bytes!("wool.webp"), image::ImageFormat::WebP)
            .expect("bundled wool texture")
            .resize_exact(360, 300, image::imageops::FilterType::Triangle)
            .into_rgba8()
    });
    static COAT: LazyLock<Arc<RenderImage>> = LazyLock::new(|| {
        let palette: [[u8; 3]; 256] = std::array::from_fn(|i| {
            let x = i * 4;
            let j = (x / 255).min(3);
            let t = x - j * 255;
            // GPUI expects BGRA. The design uses a five-stop sRGB transfer table.
            [0, 8, 16].map(|shift| {
                let channel = |v: u32| ((v >> shift) & 255u32) as usize;
                ((channel(BODY[j]) * (255 - t) + channel(BODY[j + 1]) * t) / 255) as u8
            })
        });
        let mut pixels = MASK.clone();
        for pixel in pixels.pixels_mut() {
            let colour = palette[pixel[0] as usize];
            pixel.0[..3].copy_from_slice(&colour);
        }
        Arc::new(RenderImage::new(vec![image::Frame::new(pixels)]))
    });
    COAT.clone()
}

struct Pose {
    eyes: &'static str,
    look: (f32, f32),
    light: u32,
}

/// Its eyes squint and its antenna light turns red, `size` px square.
pub fn oops(size: f32) -> Div {
    draw(Pose { eyes: "mascot-eyes-squint", look: (2., 6.), light: RED }, size, 0.)
}

const WATCH: std::time::Duration = std::time::Duration::from_millis(3600);
/// Where in a watch the eyes blink.
const WATCH_BLINK: f32 = 2.4 / 3.6;

/// Where the eyes look across, in the artwork's units, `t` through a watch: left, a quick glance right, back.
fn glance(t: f32) -> f32 {
    let s = t * WATCH.as_secs_f32();
    let ease = |u: f32| 0.5 - 0.5 * (std::f32::consts::PI * u).cos();
    match s {
        s if s < 1.4 => -4.,
        s if s < 1.64 => -4. + 7. * ease((s - 1.4) / 0.24),
        s if s < 3.36 => 3.,
        s => 3. - 7. * ease(((s - 3.36) / 0.24).min(1.)),
    }
}

/// The eyes, down on the work below it, `t` through a watch.
fn watch(t: f32) -> Pose {
    let blink = (WATCH_BLINK..WATCH_BLINK + 0.15 / WATCH.as_secs_f32()).contains(&t);
    Pose { eyes: if blink { "mascot-eyes-closed" } else { "mascot-eyes" }, look: (glance(t), 7.), light: AMBER }
}

/// Watching work below it, `size` px square: it stands still, glances and blinks; drawn once when `still`.
pub fn watching(id: impl Into<ElementId>, size: f32, still: bool) -> AnyElement {
    if still {
        return draw(watch(0.), size, 0.).into_any_element();
    }
    let id = id.into();
    let key = SharedString::from(format!("{id:?}:{size}:watching"));
    let content = move || {
        let animation = Animation::new(WATCH).repeat().with_max_fps(24.);
        div().size(px(size)).with_animation("mascot-watch", animation, move |d, t| d.child(draw(watch(t), size, t))).into_any_element()
    };
    div().id(id).size(px(size)).flex_none().child(crate::own_view(key, content)).into_any_element()
}

/// Cropped to the figure as the design's `tight` avatars are; `t` pulses the halo.
fn draw(p: Pose, size: f32, t: f32) -> Div {
    let k = size / 166.;
    let wave = (std::f32::consts::TAU * t).sin();
    let art = 200. * k;
    let (left, top) = (-20. * k, -8. * k);
    let layer = |name: &str, color: Hsla, (dx, dy): (f32, f32)| {
        let transform = Transformation::translate(point(px(dx * k), px(dy * k)));
        svg().path(format!("icons/{name}.svg")).absolute().top(px(top)).left(px(left)).size(px(art)).text_color(color).with_transformation(transform)
    };
    let hex = |h: u32| Hsla::from(rgb(h));
    let body = hex(BODY[2]);
    let light = hex(p.light);
    let still = (0., 0.);
    let coat = img(wool()).absolute().object_fit(ObjectFit::Fill).left(px(left + 12. * k)).top(px(top + 32. * k)).w(px(180. * k)).h(px(150. * k));
    div()
        .relative()
        .flex_none()
        .size(px(size))
        .child(
            div()
                .absolute()
                .top(px(top + 1. * k))
                .left(px(left + 113. * k))
                .size(px(36. * k))
                .rounded_full()
                // gpui grows a spread shadow without growing its corner radius, which squares the glow off.
                .shadow(vec![crate::shadow(light.opacity(0.4 * (1. + wave * 0.2)), 0., 16. * k)]),
        )
        .child(layer("mascot-antenna", body, still))
        .child(layer("mascot-light", light, still))
        .child(layer("mascot-shine", Hsla::white().opacity(0.65), still))
        .child(coat)
        .child(layer(p.eyes, Hsla::black().opacity(0.38), (p.look.0, p.look.1 + 3.)))
        .child(layer(p.eyes, hex(EYE), p.look))
}

#[cfg(test)]
mod tests {
    use super::glance;

    #[test]
    fn a_watch_looks_left_glances_right_and_comes_back() {
        assert_eq!((glance(0.), glance(0.3), glance(0.6), glance(1.)), (-4., -4., 3., -4.));
        assert!(glance(0.42) > -4. && glance(0.42) < 3.);
    }
}
