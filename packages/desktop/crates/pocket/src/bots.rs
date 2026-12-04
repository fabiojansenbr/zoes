//! The Bots screen: each Software house team this Mac's pocketd keeps, with its PM, the Bots at work and its roles, and
//! making, resetting and deleting a team.

pub(crate) mod logic;
mod page;
mod team;

use crate::desktop::Desktop;
use crate::desktop::chrome::{Confirm, Screen, popup_closing};
use gpui_kit::*;
pub(crate) use logic::{BotsEvent, Menu};
use logic::{Section, keep_menu, order, pickable, reachable, section};

/// A team's heading, or a project in the picker: its name and tile.
#[derive(Clone)]
pub(crate) struct Place {
    pub name: String,
    pub mark: ui::Mark,
}

/// The plain data `Desktop` hands the page each frame.
#[derive(Default)]
pub(crate) struct Frame {
    pub sections: Vec<Section>,
    /// Each section's heading, in the same order.
    pub places: Vec<Place>,
    /// The projects a team can be made in, besides No project, by folder.
    pub projects: Vec<(String, Place)>,
    /// The width the sidebar takes beside the page.
    pub beside: f32,
}

#[derive(Default)]
pub struct Bots {
    menu: Option<Menu>,
    frame: Frame,
}

impl EventEmitter<BotsEvent> for Bots {}

impl Bots {
    pub(crate) fn reset(&mut self) {
        self.menu = None;
    }

    /// Takes the latest teams; a gone team's menu shuts.
    pub(crate) fn set(&mut self, frame: Frame) {
        self.menu = keep_menu(self.menu.take(), &frame.sections);
        self.frame = frame;
    }

    pub(crate) fn menu(&self) -> Option<&Menu> {
        self.menu.as_ref()
    }

    pub(crate) fn menu_open(&self) -> bool {
        self.menu.is_some()
    }

    pub(crate) fn set_menu(&mut self, menu: Option<Menu>, cx: &mut Context<Self>) {
        self.menu = menu;
        cx.notify();
    }

    pub(crate) fn shut_menu(&mut self, cx: &mut Context<Self>) {
        if self.menu.take().is_some() {
            cx.notify();
        }
    }

    fn popup(&self, id: &'static str, width: f32, cx: &mut Context<Self>) -> Stateful<Div> {
        popup_closing(id, width, cx.listener(|_, _: &MouseDownEvent, _, cx| cx.emit(BotsEvent::CloseMenus)))
    }
}

/// A click that sends `ev` up to `Desktop`, going no further.
fn emitting(ev: BotsEvent, cx: &mut Context<Bots>) -> impl Fn(&ClickEvent, &mut Window, &mut App) + 'static {
    cx.listener(move |_, _: &ClickEvent, _, cx| {
        cx.stop_propagation();
        cx.emit(ev.clone());
    })
}

impl Desktop {
    pub(crate) fn open_bots(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if !self.agents.bots_offered() {
            return;
        }
        self.close_menus(cx);
        if self.overlay.is_some() {
            self.close_overlay(window, cx);
        }
        self.screen = Screen::Bots;
        window.focus(&self.root, cx);
        cx.notify();
    }

    /// The name a team goes by: its project's, its Scratch folder's, or No project.
    pub(crate) fn team_place(&self, team_id: &str, cx: &App) -> String {
        let projects = self.projects(cx);
        self.agents
            .teams
            .iter()
            .find(|t| t.id == team_id)
            .map_or_else(|| "Software house".to_string(), |t| self.team_heading(&t.project, &projects, ui::mark_letter).name)
    }

    /// `folder`'s name and tile, its letters made by `letters`: one as on the sidebar, two as in New session's picker.
    fn team_heading(&self, folder: &str, projects: &[String], letters: fn(&str) -> String) -> Place {
        let name = if projects.iter().any(|p| p == folder) || self.store.is_scratch(folder) {
            self.repo_name(folder)
        } else {
            crate::modals::new_session::NO_PROJECT.to_string()
        };
        Place { mark: self.project_mark(folder, letters(&name)), name }
    }

    fn bots_frame(&self, cx: &App) -> Frame {
        let all = self.projects(cx);
        let list = &self.agents.list;
        let teams = order(&self.agents.teams, &all);
        let sections = teams.iter().map(|t| section(t, list, &self.agents.pending)).collect();
        let places = teams.iter().map(|t| self.team_heading(&t.project, &all, ui::mark_letter)).collect();
        // Teams live on this Mac's pocketd, so a host's projects can't hold one.
        let local = self.store.without_scratch(all.clone()).into_iter().filter(|p| hosts::split(p).0.is_none()).collect();
        let projects = pickable(local, &self.agents.teams).into_iter().map(|p| (p.clone(), self.team_heading(&p, &all, crate::util::initials))).collect();
        Frame { sections, places, projects, beside: self.lead_width(cx) }
    }

    /// The Bots screen.
    pub(crate) fn bots_page(&mut self, cx: &mut Context<Self>) -> Div {
        let frame = self.bots_frame(cx);
        let (title, right) = self.bots.update(cx, |b, cx| {
            b.set(frame);
            b.bar(cx)
        });
        let bar = self.detail_bar(title, right, cx);
        div().flex_1().min_w_0().min_h_0().flex().flex_col().child(bar).child(self.bots.clone())
    }

    pub(crate) fn on_bots_event(&mut self, _: &Entity<Bots>, ev: &BotsEvent, window: &mut Window, cx: &mut Context<Self>) {
        match ev {
            BotsEvent::CloseMenus => _ = self.close_menus(cx),
            BotsEvent::ToggleMenu(menu) => {
                let was = self.bots.read(cx).menu().cloned();
                self.close_menus(cx);
                let menu = (was.as_ref() != Some(menu)).then(|| menu.clone());
                self.bots.update(cx, |b, cx| b.set_menu(menu, cx));
            }
            BotsEvent::Create(folder) => {
                self.close_menus(cx);
                self.outbox.local.team_create(&agents::teams::new_id(), folder.as_deref());
            }
            BotsEvent::Reset(team) => {
                self.close_menus(cx);
                self.outbox.local.team_reset(team);
            }
            BotsEvent::AskDelete(team) => {
                self.close_menus(cx);
                self.ask(Confirm::DeleteTeam(team.clone()), cx);
            }
            BotsEvent::OpenSession(agent) => self.focus_agent(agent, window, cx),
        }
        cx.notify();
    }

    pub(crate) fn watch_bots(bots: &Entity<Bots>, window: &mut Window, cx: &mut Context<Self>) -> Vec<Subscription> {
        vec![cx.subscribe_in(bots, window, Self::on_bots_event), cx.observe(bots, |_, _, cx| cx.notify())]
    }

    /// Called when pocketd's caps change: an older one keeps no teams.
    pub(crate) fn leave_unoffered_bots(&mut self) {
        self.screen = reachable(self.screen, self.agents.bots_offered());
    }

    /// Esc shuts an open menu, else leaves for the sessions.
    pub(crate) fn escape_bots(&mut self, cx: &mut Context<Self>) {
        if !self.close_menus(cx) {
            self.screen = Screen::Sessions;
        }
        cx.notify();
    }
}
