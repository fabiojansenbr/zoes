use super::frame::{BarFrame, TopActions};
use super::strip::{DragTop, slots};
use super::{Panels, PanelsEvent, rect};
use crate::desktop::chrome::drag_area;
use crate::slide::Slide;
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::time::Instant;
use theme::*;
use workspace::tree::Rect;

/// The space between two top tabs.
const TAB_GAP: f32 = 4.;

#[derive(Default)]
pub(crate) struct TopBar {
    scroll: ScrollHandle,
    /// The worktree and tab last scrolled into view, so it is revealed once per switch rather than every frame.
    revealed: Option<(String, usize)>,
    /// The top tab held on the bar.
    drag: Option<Slide>,
    pub(super) bounds: Rect,
    shown: usize,
}

pub(crate) enum TopEvent {
    Switch(usize),
    Close(usize),
    Grabbed,
    Aim { from: usize, at: (f32, f32) },
    Level,
    Released(Option<(usize, usize)>),
    Menu(String, Point<Pixels>),
}

impl EventEmitter<TopEvent> for TopBar {}

pub(super) struct Face {
    pub(super) lead: Option<AnyElement>,
    pub(super) mark: Option<AnyElement>,
    pub(super) title: String,
    pub(super) italic: bool,
    pub(super) menu: Option<String>,
    /// The title is still the prompt's first line, dimmed until the agent names the session.
    pub(super) provisional: bool,
    /// What the title read before the agent named the session, and when, while the swap runs.
    pub(super) was: Option<(String, Instant)>,
}

pub(super) struct Bar {
    pub(super) tree: String,
    pub(super) at: usize,
    pub(super) closable: bool,
    pub(super) tabs: Vec<Face>,
    pub(super) pad: f32,
    pub(super) toggle: Option<Stateful<Div>>,
    pub(super) fixed: bool,
    pub(super) plus: Div,
    pub(super) trailing: Vec<AnyElement>,
}

impl TopBar {
    pub(super) fn holding(&self) -> bool {
        self.drag.is_some()
    }

    pub(super) fn cancel(&mut self) -> bool {
        self.drag.take_if(|d| !d.released).is_some()
    }

    pub(super) fn slots(&self, n: usize) -> Vec<(f32, f32)> {
        slots(&self.scroll, n)
    }

    pub(super) fn revealed(&mut self, tree: String, at: usize) {
        self.revealed = Some((tree, at));
    }

    pub(super) fn view(&mut self, bar: Bar, window: &mut Window, cx: &mut Context<Self>) -> Div {
        let Bar { tree, at, closable, tabs, pad, toggle, fixed, plus, trailing } = bar;
        let shown = Some((tree, at));
        if self.revealed != shown {
            self.scroll.scroll_to_item(at);
            self.revealed = shown;
        }
        self.shown = at;
        let reduce_motion = cx.reduce_motion();
        if let Some(d) = self.drag.as_mut() {
            // gpui ends a drag on any mouse up, even one the bar never sees; a hold outliving it would keep its tab lifted.
            if !d.lay(slots(&self.scroll, tabs.len())) || !(d.released || cx.has_active_drag()) {
                self.drag = None;
                window.request_animation_frame();
            } else if d.ease(Instant::now(), reduce_motion) {
                window.request_animation_frame();
            } else if d.released {
                self.drag = None;
                window.request_animation_frame();
            }
        }
        let held = self.drag.as_ref().and_then(Slide::held);
        let offsets = self.drag.as_ref().map(|d| d.offsets.clone()).unwrap_or_default();
        let page = fixed.then(|| tabs.len().saturating_sub(1));
        let tabs: Vec<_> = tabs
            .into_iter()
            .enumerate()
            .map(|(i, face)| {
                let tab = self.tab(i, i == at, closable, fixed, page == Some(i), face, cx).left(px(offsets.get(i).copied().unwrap_or(0.)));
                // The slot holds the tab's place while it slides, so the bar can measure where tabs sit; deferred, the held tab draws over the rest.
                div().flex().flex_initial().min_w_0().max_w(px(230.)).child(if held == Some(i) {
                    deferred(tab).into_any_element()
                } else {
                    tab.into_any_element()
                })
            })
            .collect();
        let strip = div()
            .id("top-strip")
            .track_scroll(&self.scroll)
            .overflow_x_scroll()
            .flex_1()
            .min_w_0()
            .h_full()
            .flex()
            .items_center()
            .gap(px(TAB_GAP))
            .on_drag_move(cx.listener(|this, e: &DragMoveEvent<DragTop>, _, cx| this.hold((e.event.position.x.into(), e.event.position.y.into()), cx)))
            .capture_any_mouse_up(cx.listener(|this, e: &MouseUpEvent, _, cx| {
                if e.button == MouseButton::Left {
                    this.release(cx);
                }
            }))
            .on_mouse_up_out(MouseButton::Left, cx.listener(|this, _: &MouseUpEvent, _, cx| this.release(cx)))
            .children(tabs)
            .child(plus);
        let this = cx.weak_entity();
        let measure = canvas(
            move |b, _, cx| {
                this.update(cx, |this, _| this.bounds = rect(b)).ok();
            },
            |_, _, _, _| {},
        )
        .absolute()
        .inset_0();
        drag_area(div())
            .h(px(44.))
            .flex_none()
            .flex()
            .items_center()
            .gap(px(6.))
            .pl(px(pad))
            .pr(px(8.))
            .children(toggle)
            .child(strip)
            .children(trailing)
            .child(measure)
    }

    /// `fixed` holds every tab in place; `page` is the New session page's own tab, which isn't switched to either.
    #[expect(clippy::too_many_arguments, reason = "a tab's state, each from the bar")]
    fn tab(&self, i: usize, selected: bool, closable: bool, fixed: bool, page: bool, face: Face, cx: &mut Context<Self>) -> Stateful<Div> {
        let Face { lead, mark, title, italic, menu, provisional, was } = face;
        let held = self.drag.is_some();
        let title = match was.filter(|_| !cx.reduce_motion()) {
            Some((from, at)) => ui::morph(SharedString::from(format!("top-title-{title}")), from.into(), title.clone().into(), at).into_any_element(),
            None => div().truncate().when(provisional, |d| d.opacity(0.5)).child(title).into_any_element(),
        };
        // Kept in the layout even when it can't close, so content-sized tabs don't change width mid-drag, nor grow under the pointer as the + adds a second.
        let armed = closable && !held;
        let close = ui::control(div().id(("close-top", i)))
            .size(px(20.))
            .flex()
            .flex_none()
            .items_center()
            .justify_center()
            .rounded(px(5.))
            .group("top-close")
            .opacity(if selected && armed { 1. } else { 0. })
            .when(armed, |d| {
                d.cursor_pointer().group_hover("top-tab", |s| s.opacity(1.)).hover(|s| s.bg(FILL_2)).on_click(cx.listener(move |_, _: &ClickEvent, _, cx| {
                    cx.stop_propagation();
                    cx.emit(TopEvent::Close(i));
                }))
            })
            .child(icon("x", 12., TEXT_3).group_hover("top-close", |s| s.text_color(TEXT)));
        let text = div().min_w_0().flex().flex_col().justify_center().line_height(relative(1.15)).child(
            div()
                .min_w_0()
                .flex()
                .items_center()
                .gap(px(6.))
                .text_size(px(12.5))
                .font_weight(FontWeight::MEDIUM)
                .when(italic, |d| d.italic())
                .child(div().min_w_0().child(title))
                .children(mark.map(|m| div().flex_none().flex().child(m))),
        );
        div()
            .id(("top-tab", i))
            .group("top-tab")
            .relative()
            .min_w_0()
            .h(px(30.))
            .flex()
            .items_center()
            .gap(px(8.))
            .pl(px(10.))
            .pr(px(6.))
            .rounded(px(9.))
            .text_color(if selected { TEXT } else { TEXT_2 })
            .when(selected, |d| d.bg(FILL_3))
            .when(!selected, |d| d.bg(FILL_1).hover(|s| s.bg(FILL_2)))
            .children(lead.map(|l| div().flex_none().flex().child(l)))
            .child(text)
            .child(close)
            // Else the bar's drag_area takes the press and moves the window.
            .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .when(!page, |d| d.cursor_pointer().on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(TopEvent::Switch(i)))))
            .when(!fixed, |d| {
                d.on_drag(DragTop, {
                    let this = cx.weak_entity();
                    move |_, grab, window, cx| {
                        let pointer = f32::from(window.mouse_position().x);
                        this.update(cx, |this, cx| {
                            this.drag = Some(Slide::new(i, grab.x.into(), pointer, TAB_GAP));
                            cx.emit(TopEvent::Grabbed);
                        })
                        .ok();
                        cx.new(|_| EmptyView)
                    }
                })
            })
            .when(closable, |d| d.on_mouse_up(MouseButton::Middle, cx.listener(move |_, _: &MouseUpEvent, _, cx| cx.emit(TopEvent::Close(i)))))
            .when_some(menu, |d, agent| {
                d.on_mouse_down(MouseButton::Right, cx.listener(move |_, e: &MouseDownEvent, _, cx| cx.emit(TopEvent::Menu(agent.clone(), e.position))))
            })
    }

    fn hold(&mut self, at: (f32, f32), cx: &mut Context<Self>) {
        let (shown, b) = (self.shown, self.bounds);
        let Some(d) = self.drag.as_mut() else { return };
        let away = at.1 >= b.y + b.h && d.from != shown;
        // A drag move comes every frame, moved or not; notifying on each would redraw forever.
        if d.away != away || (!away && d.pointer != at.0) {
            cx.notify();
        }
        (d.pointer, d.away) = (at.0, away);
        cx.emit(if away { TopEvent::Aim { from: d.from, at } } else { TopEvent::Level });
    }

    fn release(&mut self, cx: &mut Context<Self>) {
        let Some(d) = self.drag.as_mut() else { return };
        cx.emit(TopEvent::Released(d.release()));
    }
}

impl Panels {
    /// The + that opens the New session page, with no menu.
    fn new_workspace_button(&self, cx: &mut Context<Self>) -> Div {
        let plus = ui::control(div().id("new-workspace"))
            .group("new-workspace")
            .size(px(24.))
            .flex()
            .flex_none()
            .items_center()
            .justify_center()
            .rounded(px(6.))
            .cursor_pointer()
            .hover(|s| s.bg(FILL_2))
            .active(|s| s.bg(FILL_3))
            .child(icon("plus", 15., TEXT_2).group_hover("new-workspace", |s| s.text_color(TEXT)))
            .tooltip(|window, cx| {
                let key = crate::settings::hint(&crate::actions::StartSession, cx);
                Tooltip::element(move |_, _| {
                    div()
                        .flex()
                        .items_center()
                        .child("New session")
                        .children(key.clone().map(|k| div().ml(px(8.)).text_size(px(11.)).text_color(TEXT_3).child(k)))
                })
                .build(window, cx)
            })
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
                this.menu = None;
                cx.emit(PanelsEvent::NewSession);
            }));
        div().relative().flex().flex_none().items_center().child(plus)
    }

    /// The bar over worktree `tree`'s panes: its top tabs and a + that opens a new one. It moves the window.
    pub(super) fn top_bar(&mut self, tree: &str, bar: BarFrame, top: Option<&TopActions>, window: &mut Window, cx: &mut Context<Self>) -> Div {
        let BarFrame { at, closable, tabs, pad, toggle, side_toggle, fixed } = bar;
        let bar = Bar {
            tree: tree.to_string(),
            at,
            closable,
            tabs,
            pad,
            toggle,
            fixed,
            plus: self.new_workspace_button(cx),
            trailing: self
                .top_actions(top, cx)
                .map(IntoElement::into_any_element)
                .into_iter()
                // With the bar's gap and end padding, the toggle sits 8 after the tabs and 10 before the edge.
                .chain([div().flex_none().flex().items_center().px(px(2.)).child(side_toggle).into_any_element()])
                .collect(),
        };
        self.top.update(cx, |b, cx| b.view(bar, window, cx))
    }

    pub(super) fn on_top_event(&mut self, _: Entity<TopBar>, ev: &TopEvent, cx: &mut Context<Self>) {
        match ev {
            TopEvent::Switch(i) => cx.emit(PanelsEvent::TopSwitch(*i)),
            TopEvent::Close(i) => cx.emit(PanelsEvent::TopClose(*i)),
            TopEvent::Grabbed => cx.emit(PanelsEvent::Freeze),
            TopEvent::Aim { from, at } => self.aim_top(*from, *at, cx),
            TopEvent::Level => {
                if self.pane_drag.take().is_some() {
                    cx.notify();
                }
            }
            TopEvent::Released(moved) => self.release_top(*moved, cx),
            TopEvent::Menu(agent, at) => cx.emit(PanelsEvent::TopMenu(agent.clone(), *at)),
        }
    }

    fn release_top(&mut self, moved: Option<(usize, usize)>, cx: &mut Context<Self>) {
        if self.drop_top(cx) {
            return;
        }
        let Some((from, to)) = moved else { return };
        let Some(at) = self.edit(cx, |w| {
            w.move_top(from, to);
            w.at
        }) else {
            return;
        };
        let Some(tree) = self.tree().map(str::to_string) else { return };
        // The shown tab was dragged into view already; scrolling to its new index would jump the bar.
        self.top.update(cx, |b, _| b.revealed(tree, at));
        cx.emit(PanelsEvent::Changed);
    }
}
