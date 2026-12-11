use super::CONTEXT;
use crate::actions::{Back, FocusAddress, Forward, PageEdit, Reload};
use crate::desktop::Desktop;
use crate::desktop::chrome::Overlay;
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::rc::{Rc, Weak};
use std::sync::Arc;
use std::time::Duration;
use theme::*;
use workspace::tree::PaneId;

pub(crate) struct Slot {
    view: Entity<BrowserPane>,
    _sub: Subscription,
}

struct Look {
    url: String,
    /// The Simulator's page draws its own bar.
    sim: bool,
    back: bool,
    forward: bool,
    loading: bool,
    picking: bool,
    can_pick: bool,
    /// Weak: the pane keeps its last look after the tab closes, and a page kept alive stays drawn over GPUI.
    page: Option<Weak<web::Page>>,
    shot: Option<Arc<RenderImage>>,
    focus: Option<FocusHandle>,
    /// An open menu a page under it must make room for.
    menu: Option<Bounds<Pixels>>,
}

fn button(id: &'static str, glyph: impl IntoElement) -> Stateful<Div> {
    inert(id, glyph).cursor_pointer().hover(|s| s.bg(FILL_2)).active(|s| s.bg(FILL_3))
}

fn inert(id: &'static str, glyph: impl IntoElement) -> Stateful<Div> {
    div().id(id).group(id).size(px(24.)).flex().flex_none().items_center().justify_center().rounded(px(6.)).child(glyph)
}

fn lit(button: &'static str, name: &str) -> Svg {
    icon(name, 15., TEXT_2).group_hover(button, |s| s.text_color(TEXT))
}

fn reload_glyph(loading: bool, reduce_motion: bool) -> AnyElement {
    let glyph = lit("browser-reload", "reload");
    if !loading {
        return glyph.into_any_element();
    }
    let turn = Duration::from_millis(if reduce_motion { 2000 } else { 700 });
    glyph
        .with_animation("browser-loading", Animation::new(turn).repeat_synced().with_max_fps(30.), |i, t| {
            i.with_transformation(Transformation::rotate(percentage(t)))
        })
        .into_any_element()
}

pub(crate) enum BrowserEvent {
    Browse(String),
    Pick,
}

/// One pane's browser tab: its toolbar and address bar over the page, which WebKit draws above GPUI.
pub(crate) struct BrowserPane {
    address: Entity<InputState>,
    look: Option<Look>,
    _sub: Subscription,
}

impl EventEmitter<BrowserEvent> for BrowserPane {}

impl BrowserPane {
    fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let address = cx.new(|cx| InputState::new(window, cx).placeholder("Search or enter address"));
        let sub = cx.subscribe_in(&address, window, |_, address, ev: &InputEvent, _, cx| {
            let text = address.read(cx).value();
            if let InputEvent::PressEnter { secondary: false, .. } = ev
                && !text.trim().is_empty()
            {
                cx.emit(BrowserEvent::Browse(text.to_string()));
            }
        });
        Self { address, look: None, _sub: sub }
    }

    pub(crate) fn focus_address(&mut self, url: String, window: &mut Window, cx: &mut Context<Self>) {
        self.address.update(cx, |s, cx| {
            s.set_value(url, window, cx);
            s.focus(window, cx);
            s.select_all(window, cx);
        });
    }

    fn page(&self) -> Option<Rc<web::Page>> {
        self.look.as_ref()?.page.as_ref()?.upgrade()
    }
}

impl Render for BrowserPane {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let Some(look) = self.look.take() else { return div().flex_1() };
        let address = self.address.clone();
        if !address.focus_handle(cx).is_focused(window) && *address.read(cx).value() != *look.url {
            address.update(cx, |s, cx| s.set_value(look.url.clone(), window, cx));
        }
        let nav = |id: &'static str, name: &str, on: bool| {
            if on { button(id, lit(id, name)) } else { inert(id, icon(name, 15., TEXT_5)) }
        };
        let url = look.url.clone();
        let bar = div()
            .h(px(40.))
            .flex_none()
            .flex()
            .items_center()
            .gap(px(2.))
            .px(px(8.))
            .border_b_1()
            .border_color(SEPARATOR)
            .child(nav("browser-back", "back", look.back).on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.back(&Back, window, cx))))
            .child(nav("browser-forward", "forward", look.forward).on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.forward(&Forward, window, cx))))
            .child(
                button("browser-reload", reload_glyph(look.loading, cx.reduce_motion()))
                    .on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.reload(&Reload, window, cx))),
            )
            .child(
                div()
                    .flex_1()
                    .min_w_0()
                    .h(px(28.))
                    .mx(px(6.))
                    .px(px(9.))
                    .flex()
                    .items_center()
                    .gap(px(6.))
                    .rounded(px(8.))
                    .bg(FILL_2)
                    .text_size(px(12.))
                    .text_color(TEXT_BODY)
                    .child(Input::new(&address).appearance(false).p_0().text_size(px(12.))),
            )
            .child(
                if look.picking { button("browser-pick", icon("pointer", 15., TEXT)).bg(FILL_3) } else { nav("browser-pick", "pointer", look.can_pick) }
                    .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(BrowserEvent::Pick))),
            )
            .child(button("browser-external", lit("browser-external", "external")).on_click(cx.listener(move |_, _: &ClickEvent, _, cx| {
                if !url.is_empty() {
                    cx.open_url(&url);
                }
            })));
        let (page, focus, focused, menu) = (look.page.clone(), look.focus.clone(), look.focus.is_some(), look.menu);
        let (shot, sim) = (look.shot.clone(), look.sim);
        self.look = Some(look);
        let place = canvas(
            |_, _, _| {},
            move |bounds, _, window, _| {
                let covered = menu.is_some_and(|m| m.intersects(&bounds));
                let bounds = window.unzoomed(bounds);
                let rect =
                    web::Rect { x: bounds.origin.x.into(), y: bounds.origin.y.into(), width: bounds.size.width.into(), height: bounds.size.height.into() };
                let Some(page) = page.and_then(|p| p.upgrade()) else { return };
                if covered {
                    page.park();
                } else if page.place(rect) && focused && focus.as_ref().is_some_and(|f| f.is_focused(window)) {
                    page.take_keys();
                }
            },
        )
        .absolute()
        .size_full();
        div()
            .flex_1()
            .min_h_0()
            .flex()
            .flex_col()
            .key_context(CONTEXT)
            .when_some(self.look.as_ref().and_then(|l| l.focus.clone()), |d, focus| d.track_focus(&focus))
            .on_action(cx.listener(Self::focus))
            .on_action(cx.listener(Self::reload))
            .on_action(cx.listener(Self::back))
            .on_action(cx.listener(Self::forward))
            .on_action(cx.listener(Self::page_edit))
            .when(!sim, |d| d.child(bar))
            .child(div().flex_1().min_h_0().relative().child(place).when_some(shot, |d, shot| d.child(img(shot).absolute().inset_0().size_full().opacity(0.6))))
    }
}

impl BrowserPane {
    fn focus(&mut self, _: &FocusAddress, window: &mut Window, cx: &mut Context<Self>) {
        let Some(url) = self.look.as_ref().map(|l| l.url.clone()) else { return };
        if let Some(page) = self.page() {
            page.give_keys();
        }
        self.focus_address(url, window, cx);
    }

    fn reload(&mut self, _: &Reload, _: &mut Window, _: &mut Context<Self>) {
        if let Some(page) = self.page() {
            page.reload();
        }
    }

    fn back(&mut self, _: &Back, _: &mut Window, _: &mut Context<Self>) {
        if let Some(page) = self.page() {
            page.back();
        }
    }

    fn forward(&mut self, _: &Forward, _: &mut Window, _: &mut Context<Self>) {
        if let Some(page) = self.page() {
            page.forward();
        }
    }

    fn page_edit(&mut self, edit: &PageEdit, _: &mut Window, _: &mut Context<Self>) {
        if let Some(page) = self.page() {
            page.edit(edit.0);
        }
    }
}

impl Desktop {
    pub(crate) fn browser_view(&mut self, pane: PaneId, id: u64, window: &mut Window, cx: &mut Context<Self>) -> Div {
        if !self.browsers.tabs.contains_key(&id) {
            return div().flex_1();
        }
        let view = self.browser_entity(pane, window, cx);
        let b = &self.browsers.tabs[&id];
        if let Some(page) = &b.page {
            page.set_marks(&self.pick_marks(b, cx));
        }
        let look = Look {
            url: b.url.clone(),
            sim: b.sim,
            back: b.page.as_ref().is_some_and(|p| p.can_go_back()),
            forward: b.page.as_ref().is_some_and(|p| p.can_go_forward()),
            loading: b.loading,
            picking: b.picking,
            can_pick: b.page.is_some(),
            page: b.page.as_ref().filter(|_| self.browsers.shown.contains(&id)).map(Rc::downgrade),
            shot: b.shot.clone(),
            focus: (pane == self.focused_pane(cx)).then(|| self.browsers.focus.clone()),
            menu: (self.overlay == Some(Overlay::More)).then(|| self.panels.read(cx).more.read(cx).frame()),
        };
        view.update(cx, |p, _| p.look = Some(look));
        div().flex_1().min_h_0().flex().flex_col().child(view)
    }

    pub(crate) fn browser_entity(&mut self, pane: PaneId, window: &mut Window, cx: &mut Context<Self>) -> Entity<BrowserPane> {
        if let Some(slot) = self.browsers.panes.get(&pane) {
            return slot.view.clone();
        }
        let view = cx.new(|cx| BrowserPane::new(window, cx));
        let sub = cx.subscribe_in(&view, window, move |this, _, ev, window, cx| this.on_browser_pane(pane, ev, window, cx));
        self.browsers.panes.insert(pane, Slot { view: view.clone(), _sub: sub });
        view
    }

    fn on_browser_pane(&mut self, pane: PaneId, ev: &BrowserEvent, window: &mut Window, cx: &mut Context<Self>) {
        let Some(id) = self.web_tab(pane, cx) else { return };
        match ev {
            BrowserEvent::Browse(text) => self.browse(id, web::resolve(text, self.store.browser.search_url()), window, cx),
            BrowserEvent::Pick => self.toggle_pick(id, window, cx),
        }
    }
}
