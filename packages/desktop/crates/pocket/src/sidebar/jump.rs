use super::Sidebar;
use crate::glide::Glide;
use gpui_kit::*;
use std::time::Instant;
use theme::*;

const SIZE: f32 = 28.;
const GAP: f32 = 8.;
const RISE: f32 = 8.;
const RESPONSE: f32 = 0.3;
/// Under a pixel, yet far over the rounding of an offset thousands of pixels down, which would keep the spring moving.
const NEAR: f32 = 0.5;

/// The arrow that scrolls the projects' list to its end, and that scroll.
#[derive(Default)]
pub(super) struct Jump {
    shown: bool,
    glide: Option<Glide>,
}

impl Jump {
    /// True when `below`, how much of the list is cut off, shows or hides the arrow.
    fn measured(&mut self, below: f32) -> bool {
        let was = self.shown;
        self.shown = self.glide.is_none() && below > if was { 2. } else { ui::SIDEBAR_ROW_H / 2. };
        self.shown != was
    }

    fn start(&mut self, at: f32) {
        self.shown = false;
        self.glide = Some(Glide::from(at).response(RESPONSE));
    }

    /// The list's next offset on its way from `at` to `end`, and whether it still moves; `None` once anything else moved it.
    fn step(&mut self, at: f32, end: f32, now: Instant, reduce_motion: bool) -> Option<(f32, bool)> {
        let mut glide = self.glide.take().filter(|g| (g.at() - at).abs() < NEAR)?;
        let moving = glide.tick(end, now, reduce_motion) && (glide.at() - end).abs() >= NEAR;
        let to = if moving { glide.at() } else { end };
        self.glide = moving.then_some(glide);
        Some((to, moving))
    }
}

impl Sidebar {
    pub(super) fn glide_list(&mut self, window: &mut Window, cx: &App) {
        if self.jump.glide.is_none() {
            return;
        }
        let list = &self.reorder.projects;
        let (at, end) = (f32::from(list.offset().y), -f32::from(list.max_offset().y));
        let Some((to, moving)) = self.jump.step(at, end, Instant::now(), cx.reduce_motion()) else { return };
        list.set_offset(point(px(0.), px(to)));
        if moving {
            window.request_animation_frame();
        }
    }

    pub(super) fn with_jump(&self, list: Stateful<Div>, cx: &mut Context<Self>) -> Div {
        let this = cx.weak_entity();
        let measure = canvas(
            move |_, _, cx| {
                this.update(cx, |this, cx| {
                    let list = &this.reorder.projects;
                    if this.jump.measured(f32::from(list.max_offset().y + list.offset().y)) {
                        crate::region::notify_after_draw(cx);
                    }
                })
                .ok();
            },
            |_, _, _, _| {},
        )
        .absolute()
        .size_0();
        let face = ui::floating("aside-jump")
            .role(Role::Button)
            .aria_label("Scroll to bottom")
            .block_mouse_except_scroll()
            .size(px(SIZE))
            .flex()
            .items_center()
            .justify_center()
            .child(icon("arrow-down", 14., TEXT_2))
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
                this.jump.start(f32::from(this.reorder.projects.offset().y));
                cx.notify();
            }));
        let arrow = div().absolute().left_0().right_0().flex().justify_center().with_spring(
            "aside-jump-in",
            SpringAnimation::new(SPRING).to(self.jump.shown).from(false),
            |d, t| {
                let t = t.0.clamp(0., 1.);
                if t > 0. { d.bottom(px(GAP - RISE * (1. - t))).opacity(t).child(face) } else { d }
            },
        );
        // The measure follows the list, whose end is known only once it is laid out.
        div().relative().flex_1().min_h_0().flex().flex_col().child(list).child(measure).child(arrow)
    }
}

#[cfg(test)]
mod tests {
    use super::Jump;
    use std::time::{Duration, Instant};

    #[test]
    fn the_arrow_shows_once_over_half_a_row_is_cut_off_and_stays_until_the_end() {
        let mut jump = Jump::default();
        assert!(!jump.measured(0.));
        assert!(!jump.measured(ui::SIDEBAR_ROW_H / 2.));
        assert!(jump.measured(ui::SIDEBAR_ROW_H / 2. + 1.));
        assert!(!jump.measured(3.), "still on its way to the end");
        assert!(jump.shown);
        assert!(jump.measured(2.));
        assert!(!jump.shown);
    }

    #[test]
    fn a_click_hides_the_arrow_and_scrolls_the_list_to_its_end() {
        let (mut jump, start) = (Jump::default(), Instant::now());
        jump.measured(600.);
        jump.start(-100.);
        assert!(!jump.measured(600.));
        assert!(!jump.shown);
        let mut at = -100.;
        let mut frames = 0;
        while let Some((to, _)) = jump.step(at, -700., start + Duration::from_millis(8) * frames, false) {
            assert!(to <= at, "went back from {at} to {to}");
            at = to;
            frames += 1;
        }
        assert_eq!(at, -700.);
        assert!((10..200).contains(&frames), "{frames} frames");
    }

    #[test]
    fn the_scroll_of_a_long_list_comes_to_rest() {
        let start = Instant::now();
        for end in [-4200., -9000., -50000.] {
            let (mut jump, mut at, mut frames) = (Jump::default(), 0., 0);
            jump.start(at);
            while let Some((to, _)) = jump.step(at, end, start + Duration::from_micros(8333) * frames, false) {
                (at, frames) = (to, frames + 1);
                assert!(frames < 200, "still moving at {at} of {end}");
            }
            assert_eq!(at, end);
        }
    }

    #[test]
    fn a_wheel_during_the_scroll_stops_it_where_the_wheel_left_the_list() {
        let (mut jump, start) = (Jump::default(), Instant::now());
        jump.start(-100.);
        let (at, _) = jump.step(-100., -700., start, false).unwrap();
        let (at, _) = jump.step(at, -700., start + Duration::from_millis(16), false).unwrap();
        assert_eq!(jump.step(at + 40., -700., start + Duration::from_millis(32), false), None);
        assert!(jump.measured(560.), "the arrow is back");
    }

    #[test]
    fn with_reduced_motion_a_click_jumps_straight_to_the_end() {
        let mut jump = Jump::default();
        jump.start(-100.);
        assert_eq!(jump.step(-100., -700., Instant::now(), true), Some((-700., false)));
        assert_eq!(jump.step(-700., -700., Instant::now(), true), None);
    }
}
