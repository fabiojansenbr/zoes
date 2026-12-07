use super::{Reach, Space, flash_key, waiting};
use crate::desktop::Desktop;
use crate::desktop::chrome::RAIL;
use crate::region;
use crate::settings::ssh_hosts::link_color;
use crate::sidebar::rail::{NAV_SLOT, slot};
use crate::slide::Slide;
use crate::spaces::wash::lift_fill;
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::time::Instant;
use theme::*;

#[derive(PartialEq)]
pub(crate) struct Button {
    space: Space,
    glyph: &'static str,
    dot: Option<Token>,
    count: usize,
    tint: Option<u32>,
    tip: String,
    flashed: bool,
    on: bool,
}

pub(crate) enum SwitcherEvent {
    Switch(Space),
    /// Host `from` was dropped where host `to` is.
    Move {
        from: String,
        to: String,
    },
}

/// What a host button drag carries; the held button draws itself in the rail, so the drag has no preview.
#[derive(Clone)]
struct DragHost;

const GAP: f32 = 6.;

#[derive(Default)]
pub(crate) struct Switcher {
    buttons: Vec<Button>,
    /// Lays out the host buttons, which This Mac's stays out of: it holds the top.
    scroll: ScrollHandle,
    /// The host button held in the rail, as an index among the hosts, and the hosts' ids as the hold began.
    drag: Option<(Slide, Vec<String>)>,
    washed: bool,
}

impl EventEmitter<SwitcherEvent> for Switcher {}

impl Switcher {
    pub(crate) fn set(&mut self, buttons: Vec<Button>, washed: bool, cx: &mut Context<Self>) {
        if self.buttons != buttons || self.washed != washed {
            self.buttons = buttons;
            self.washed = washed;
            region::notify_after_draw(cx);
        }
    }
}

impl Switcher {
    /// Follows the pointer at `y`; a drag move comes every frame, moved or not, so it notifies only on a change.
    fn hold(&mut self, y: f32, cx: &mut Context<Self>) {
        let Some((d, _)) = self.drag.as_mut() else { return };
        if d.pointer != y {
            d.pointer = y;
            cx.notify();
        }
    }

    fn hosts(&self) -> Vec<String> {
        self.buttons.iter().filter_map(|b| b.space.host().map(str::to_string)).collect()
    }

    fn release(&mut self, cx: &mut Context<Self>) {
        let hosts = self.hosts();
        let Some((slide, held)) = self.drag.as_mut() else { return };
        let Some((from, to)) = slide.release() else { return };
        // The hosts changing under the hold leaves the slide's indices meaning other buttons.
        if *held == hosts && from != to {
            let moved = self.buttons.remove(from + 1);
            self.buttons.insert(to + 1, moved);
            *held = self.buttons.iter().filter_map(|b| b.space.host().map(str::to_string)).collect();
            cx.emit(SwitcherEvent::Move { from: hosts[from].clone(), to: hosts[to].clone() });
        }
        cx.notify();
    }

    fn slide(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let hosts = self.hosts();
        let Some((d, held)) = self.drag.as_mut() else { return };
        let slots: Vec<_> = (0..).map_while(|i| self.scroll.bounds_for_item(i)).map(|b| (f32::from(b.top()), f32::from(b.size.height))).collect();
        // gpui ends a drag on any mouse up, even one the rail never sees; a hold outliving it would keep its button lifted.
        if *held != hosts || !d.lay(slots) || !(d.released || cx.has_active_drag()) {
            self.drag = None;
            window.request_animation_frame();
        } else if d.ease(Instant::now(), cx.reduce_motion()) {
            window.request_animation_frame();
        } else if d.released {
            self.drag = None;
            window.request_animation_frame();
        }
    }

    /// Button `i`, a host's when `host` is its index among the hosts, which can be dragged; `offset` from its place while it slides.
    fn button(&self, i: usize, b: &Button, host: Option<usize>, offset: f32, cx: &mut Context<Self>) -> Div {
        let (on, to, tip) = (b.on, b.space.clone(), b.tip.clone());
        let held = host.is_some() && host == self.drag.as_ref().and_then(|(d, _)| d.held());
        let this = cx.weak_entity();
        let button = slot(("nav-space", i), on, NAV_SLOT)
            .child(icon(b.glyph, 18., if on { TEXT } else { TEXT_2 }))
            .when_some(b.dot, |d, dot| d.child(div().absolute().right(px(5.)).bottom(px(5.)).p(px(1.5)).rounded_full().bg(nav_fill()).child(ui::dot(6., dot))))
            .when(on, |d| d.child(selected_pill(b.tint)))
            .when_some(b.tint.filter(|_| on), |d, c| d.bg(Hsla::from(rgb(c)).opacity(0.16)))
            .when(b.count > 0 && !on, |d| d.child(ui::count_badge(b.count).top(px(-1.)).right(px(-1.))))
            .when(b.flashed, |d| d.bg(ACCENT_BG))
            .when(!held, |d| d.tooltip(move |window, cx| Tooltip::new(tip.clone()).build(window, cx)))
            .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(SwitcherEvent::Switch(to.clone()))))
            .when_some(host, |d, ix| {
                d.on_drag(DragHost, move |_, grab, window, cx| {
                    let pointer = f32::from(window.mouse_position().y);
                    this.update(cx, |this, cx| {
                        this.drag = Some((Slide::new(ix, grab.y.into(), pointer, GAP), this.hosts()));
                        cx.notify();
                    })
                    .ok();
                    cx.new(|_| EmptyView)
                })
            });
        // The slot keeps the button's place so the rail can measure where buttons sit while they slide; deferred, the held one draws over the rest.
        let visual = div().relative().top(px(offset)).child(button);
        let visual = if held {
            deferred(lift_fill(visual.rounded(px(9.)), self.washed, cx).shadow(ui::row_shadow())).into_any_element()
        } else {
            visual.into_any_element()
        };
        div().size(px(NAV_SLOT)).flex_none().child(visual)
    }
}

impl Render for Switcher {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        self.slide(window, cx);
        let offsets = self.drag.as_ref().map(|(d, _)| d.offsets.clone()).unwrap_or_default();
        let mut cells: Vec<Div> = self
            .buttons
            .iter()
            .enumerate()
            .map(|(i, b)| {
                let host = i.checked_sub(1);
                self.button(i, b, host, host.and_then(|h| offsets.get(h).copied()).unwrap_or(0.), cx)
            })
            .collect();
        let hosts = cells.split_off(1.min(cells.len()));
        let hosts = div()
            .id("nav-hosts")
            .track_scroll(&self.scroll)
            .flex()
            .flex_col()
            .items_center()
            .gap(px(GAP))
            .on_drag_move(cx.listener(|this, e: &DragMoveEvent<DragHost>, _, cx| this.hold(e.event.position.y.into(), cx)))
            .capture_any_mouse_up(cx.listener(|this, e: &MouseUpEvent, _, cx| {
                if e.button == MouseButton::Left {
                    this.release(cx);
                }
            }))
            .on_mouse_up_out(MouseButton::Left, cx.listener(|this, _: &MouseUpEvent, _, cx| this.release(cx)))
            .children(hosts);
        div().flex().flex_col().items_center().gap(px(GAP)).children(cells).children((self.buttons.len() > 1).then_some(hosts))
    }
}

/// The on space's mark at the rail's left edge, in its colour, so it reads apart from the page selected above it.
fn selected_pill(tint: Option<u32>) -> Div {
    let fill: Hsla = tint.map_or_else(|| TEXT_2.into(), |c| rgb(c).into());
    div().absolute().left(px(-(RAIL - NAV_SLOT) / 2.)).top(px(10.)).w(px(3.)).h(px(20.)).rounded_r(px(2.)).bg(fill)
}

impl Desktop {
    pub(crate) fn hand_spaces(&self, switcher: &Entity<Switcher>, order: &[Space], current: &Space, cx: &mut Context<Self>) {
        let waiting_in = self.waiting_projects(cx);
        let now = Instant::now();
        let buttons = order
            .iter()
            .enumerate()
            .map(|(i, space)| {
                let link = space.host().and_then(|id| self.fleet.hosts.links.get(id));
                let keys = crate::settings::hint(&crate::actions::SwitchSpace(i + 1), cx).map(|k| format!(" \u{b7} {k}")).unwrap_or_default();
                let off = if self.space_reach(space) == Reach::Offline { " (offline)" } else { "" };
                Button {
                    space: space.clone(),
                    glyph: self.space_glyph(space),
                    dot: space.host().map(|_| link_color(link)),
                    count: waiting(waiting_in.iter().map(String::as_str), space),
                    tint: self.space_colour(space),
                    tip: format!("{}{off}{keys}", self.space_name(space)),
                    flashed: self.spaces.flashed(&flash_key(space), now),
                    on: space == current,
                }
            })
            .collect();
        let washed = self.wash().is_some();
        switcher.update(cx, |s, cx| s.set(buttons, washed, cx));
    }

    pub(crate) fn on_switcher_event(&mut self, _: &Entity<Switcher>, ev: &SwitcherEvent, window: &mut Window, cx: &mut Context<Self>) {
        match ev {
            SwitcherEvent::Switch(to) => self.switch_space(to.clone(), window, cx),
            SwitcherEvent::Move { from, to } => {
                let shown: Vec<String> = self.space_order().iter().filter_map(|s| s.host().map(str::to_string)).collect();
                self.store.move_host(&shown, from, to);
                self.store.save();
                cx.notify();
            }
        }
    }

    pub(crate) fn rail_spaces(&self, order: &[Space], current: &Space, cx: &mut Context<Self>) -> Entity<Switcher> {
        let spaces = self.sidebar.read(cx).rail_spaces.clone();
        self.hand_spaces(&spaces, order, current, cx);
        spaces
    }

    /// Settings › Machines with the add form open.
    pub(crate) fn add_host_from_sidebar(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.close_menus(cx);
        self.show_hosts(window, cx);
        self.open_add_host(None, window, cx);
    }
}
