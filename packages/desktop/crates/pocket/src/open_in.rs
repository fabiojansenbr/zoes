use crate::actions::{CopyWorktreePath, OpenWorktreeIn};
use crate::desktop::Desktop;
use crate::desktop::chrome::Screen;
use crate::explorer::toast::Notice;
use crate::modals::form::home;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use project::open_in::{self, Cmd, Entry, FINDER, Group, Installed, Opener};
use std::collections::HashMap;
use std::path::{Path, PathBuf};
use theme::*;

const MENU_W: f32 = 200.;
const SUB_W: f32 = 220.;
const GAP: f32 = 4.;

/// The submenus showing: a group's, and in it a list of editions.
#[derive(Clone, Copy, Default, PartialEq, Debug)]
pub(crate) struct Flyouts {
    group: Option<&'static str>,
    sub: Option<&'static str>,
}

impl Flyouts {
    /// The group and the list of editions these name, among what's installed.
    fn shown<'a>(&self, groups: &'a [Group]) -> (Option<&'a Group>, Option<&'a [&'static Opener]>) {
        let group = groups.iter().find(|g| Some(g.id) == self.group);
        let editions = group.and_then(|g| {
            g.entries.iter().find_map(|e| match e {
                Entry::Editions { id, apps, .. } if Some(*id) == self.sub => Some(apps.as_slice()),
                _ => None,
            })
        });
        (group, editions)
    }
}

pub(crate) enum OpenInEvent {
    Picked(&'static str),
    CopyPath,
    Failed(&'static str),
}

/// The apps a worktree can open in, and their menu under the bar's right end.
#[derive(Default)]
pub(crate) struct OpenIn {
    apps: Installed,
    icons: HashMap<&'static str, PathBuf>,
    pub(crate) menu: Option<Flyouts>,
    folder: Option<String>,
    choice: String,
}

impl EventEmitter<OpenInEvent> for OpenIn {}

impl OpenIn {
    /// Finder until the background probe says what else this Mac has.
    pub(crate) fn new(home: &Path, cx: &mut Context<Self>) -> Self {
        if cfg!(target_os = "macos") {
            let cache = home.join("app-icons");
            cx.spawn(async move |this, cx| {
                let apps = cx.background_spawn(async { installed_apps() }).await;
                let bundles = apps.clone();
                this.update(cx, |o, cx| {
                    o.apps = apps;
                    cx.notify();
                })
                .ok();
                let icons = cx.background_spawn(async move { icon_pngs(&bundles, &cache) }).await;
                this.update(cx, |o, cx| {
                    o.icons = icons;
                    cx.notify();
                })
                .ok();
            })
            .detach();
        }
        Self { apps: open_in::installed(&[], |_| false), ..Self::default() }
    }

    pub(crate) fn set(&mut self, folder: String, choice: String) {
        self.folder = Some(folder);
        self.choice = choice;
    }

    /// Shows the menu, or shuts it when it shows.
    pub(crate) fn toggle(&mut self, cx: &mut Context<Self>) {
        self.menu = match self.menu {
            Some(_) => None,
            None => Some(Flyouts::default()),
        };
        cx.notify();
    }

    /// True when it changed which submenus show.
    fn hover(&mut self, to: Flyouts) -> bool {
        match &mut self.menu {
            Some(shown) if *shown != to => {
                *shown = to;
                true
            }
            _ => false,
        }
    }

    /// True when the press closed the menu.
    fn press_outside(&mut self) -> bool {
        self.menu.take().is_some()
    }
}

/// `cmd`'s output, when it ran and succeeded.
fn run(cmd: &Cmd) -> Option<String> {
    let out = daemon::command(cmd.program).args(&cmd.args).output().ok()?;
    out.status.success().then(|| String::from_utf8_lossy(&out.stdout).into_owned())
}

fn installed_apps() -> Installed {
    open_in::installed(&open_in::search_roots(Path::new(&home())), |p| p.exists())
}

/// A PNG of each app's icon, for those that have one.
fn icon_pngs(apps: &Installed, cache: &Path) -> HashMap<&'static str, PathBuf> {
    let _ = std::fs::create_dir_all(cache);
    apps.iter().filter_map(|(id, bundle)| Some((*id, icon_png(id, bundle, cache)?))).collect()
}

fn icon_png(id: &str, bundle: &Path, cache: &Path) -> Option<PathBuf> {
    let png = cache.join(format!("{id}.png"));
    if png.exists() {
        return Some(png);
    }
    let icns = open_in::icns_path(bundle, &run(&open_in::icon_name(bundle))?)?;
    run(&open_in::png_icon(&icns, &png)).map(|_| png)
}

fn flyout(id: &'static str, rows: Vec<Stateful<Div>>) -> Stateful<Div> {
    ui::pop(div().id(id)).w(px(SUB_W)).p(px(6.)).flex().flex_col().children(rows)
}

impl Render for OpenIn {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        div().when_some(self.menu, |d, flyouts| d.child(self.open_in_menu(flyouts, cx)))
    }
}

impl OpenIn {
    fn selected_opener(&self) -> &'static Opener {
        open_in::selected(&self.choice, &self.apps)
    }

    fn open_folder_in(&self, app: &'static Opener, cx: &mut Context<Self>) {
        let (Some(folder), Some(bundle)) = (self.folder.as_deref(), self.apps.get(app.id)) else { return };
        let launch = open_in::launch(app, bundle, folder);
        cx.spawn(async move |this, cx| {
            if cx.background_spawn(async move { run(&launch).is_some() }).await {
                return;
            }
            this.update(cx, |_, cx| cx.emit(OpenInEvent::Failed(app.label))).ok();
        })
        .detach();
    }

    fn pick_opener(&mut self, app: &'static Opener, cx: &mut Context<Self>) {
        self.choice = app.id.to_string();
        self.menu = None;
        self.open_folder_in(app, cx);
        cx.emit(OpenInEvent::Picked(app.id));
        cx.notify();
    }

    fn hover_open_in(to: Flyouts, cx: &mut Context<Self>) -> impl Fn(&bool, &mut Window, &mut App) + 'static {
        cx.listener(move |this, hovered: &bool, _, cx| {
            if *hovered && this.hover(to) {
                cx.notify();
            }
        })
    }

    fn opener_icon(&self, app: &Opener, size: f32) -> AnyElement {
        match self.icons.get(app.id) {
            Some(png) => img(png.clone()).size(px(size)).flex_none().into_any_element(),
            None => icon(app.generic_icon, size, TEXT_2).into_any_element(),
        }
    }

    fn open_in_menu(&self, flyouts: Flyouts, cx: &mut Context<Self>) -> Div {
        let groups = open_in::menu(&self.apps);
        let (group, editions) = flyouts.shown(&groups);
        let copy = ui::menu_row("open-in-copy", "copy", "Copy path", crate::settings::hint(&CopyWorktreePath, cx).as_deref())
            .on_hover(Self::hover_open_in(Flyouts::default(), cx))
            .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(OpenInEvent::CopyPath)));
        let main = ui::pop(div().id("open-in-menu"))
            .w(px(MENU_W))
            .p(px(6.))
            .flex()
            .flex_col()
            .child(self.opener_row(&FINDER, Flyouts::default(), cx))
            .children(groups.iter().map(|g| Self::group_row(g, flyouts, cx)))
            .child(ui::menu_divider())
            .child(copy);
        let panel = group.map(|g| flyout("open-in-group", g.entries.iter().map(|e| self.entry_row(e, g.id, flyouts, cx)).collect()));
        let nested = editions.map(|apps| flyout("open-in-editions", apps.iter().map(|app| self.opener_row(app, flyouts, cx)).collect()));
        let close = cx.listener(|this, _: &MouseDownEvent, _, cx| {
            if this.press_outside() {
                cx.notify();
            }
        });
        let body = div()
            .id("open-in-box")
            .flex()
            .flex_row_reverse()
            .items_start()
            .gap(px(GAP))
            .occlude()
            .on_mouse_down_out(close)
            .child(main)
            .children(panel)
            .children(nested);
        ui::dropdown_right(32., ui::menu_in("open-in-menu-in", body))
    }

    fn opener_row(&self, app: &'static Opener, to: Flyouts, cx: &mut Context<Self>) -> Stateful<Div> {
        let chosen = app.id == self.selected_opener().id;
        ui::menu_pick(format!("open-in-{}", app.id), self.opener_icon(app, 14.), app.label, chosen)
            .on_hover(Self::hover_open_in(to, cx))
            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.pick_opener(app, cx)))
    }

    fn submenu_row(id: String, lead: impl IntoElement, label: &str, open: bool, to: Flyouts, cx: &mut Context<Self>) -> Stateful<Div> {
        ui::menu_pick(id, lead, label, false).when(open, |d| d.bg(FILL_2)).child(icon("chevron-right", 12., TEXT_3)).on_hover(Self::hover_open_in(to, cx))
    }

    fn group_row(group: &Group, flyouts: Flyouts, cx: &mut Context<Self>) -> Stateful<Div> {
        Self::submenu_row(
            format!("open-in-{}", group.id),
            icon(group.icon, 14., TEXT_2),
            group.label,
            flyouts.group == Some(group.id),
            Flyouts { group: Some(group.id), sub: None },
            cx,
        )
    }

    fn entry_row(&self, entry: &Entry, group: &'static str, flyouts: Flyouts, cx: &mut Context<Self>) -> Stateful<Div> {
        let to = |sub| Flyouts { group: Some(group), sub };
        match entry {
            Entry::App(app) => self.opener_row(app, to(None), cx),
            Entry::Editions { id, label, apps } => {
                Self::submenu_row(format!("open-in-{id}"), self.opener_icon(apps[0], 14.), label, flyouts.sub == Some(*id), to(Some(*id)), cx)
            }
        }
    }
}

impl Desktop {
    pub(crate) fn on_open_in_event(&mut self, _: &Entity<OpenIn>, ev: &OpenInEvent, window: &mut Window, cx: &mut Context<Self>) {
        match ev {
            OpenInEvent::Picked(id) => {
                self.store.general.open_in = id.to_string();
                self.save_soon(cx);
                cx.notify();
            }
            OpenInEvent::CopyPath => self.copy_worktree_path(&CopyWorktreePath, window, cx),
            OpenInEvent::Failed(label) => {
                self.fail(format!("Couldn't open this folder in {label}"), cx);
                cx.notify();
            }
        }
    }

    pub(crate) fn copy_worktree_path(&mut self, _: &CopyWorktreePath, _: &mut Window, cx: &mut Context<Self>) {
        let Some(folder) = self.local_explore_root(cx).filter(|_| self.screen == Screen::Sessions) else { return };
        cx.write_to_clipboard(ClipboardItem::new_string(folder.clone()));
        self.side_panel.open_in.update(cx, |o, _| o.menu = None);
        self.show_notice(Notice::Copied(folder), cx);
    }

    /// The folder Open in offers: the shown worktree's, while its panes and their bar are on screen; none for a tree on a host or off macOS.
    pub(crate) fn opens_in(&self, cx: &App) -> Option<String> {
        let shown = cfg!(target_os = "macos") && self.session_tree(cx).is_some() && self.shown_create(cx).is_none();
        self.local_explore_root(cx).filter(|_| shown)
    }

    /// Shows the apps the selected worktree opens in, under the bar's right end.
    pub(crate) fn open_worktree_in(&mut self, _: &OpenWorktreeIn, _: &mut Window, cx: &mut Context<Self>) {
        let Some(folder) = self.opens_in(cx) else { return };
        let shown = self.side_panel.open_in.read(cx).menu.is_some();
        if !shown {
            self.close_menus(cx);
        }
        let choice = self.store.general.open_in.clone();
        self.side_panel.open_in.update(cx, |o, cx| {
            o.set(folder, choice);
            o.toggle(cx);
        });
        cx.notify();
    }
}

#[cfg(test)]
mod tests {
    use super::{Entry, FINDER, Flyouts, Group, OpenIn};

    fn shown() -> OpenIn {
        OpenIn { menu: Some(Flyouts::default()), ..OpenIn::default() }
    }

    #[test]
    fn flyouts_show_only_a_group_and_editions_that_are_installed() {
        let groups =
            [Group { id: "ide", label: "IDE", icon: "code", entries: vec![Entry::Editions { id: "vscode-editions", label: "VS Code", apps: vec![&FINDER] }] }];
        let (group, editions) = Flyouts { group: Some("ide"), sub: Some("vscode-editions") }.shown(&groups);
        assert_eq!((group.map(|g| g.id), editions.map(|apps| apps.len())), (Some("ide"), Some(1)));
        assert_eq!(Flyouts { group: Some("terminal"), sub: None }.shown(&groups), (None, None));
        assert_eq!(Flyouts { group: Some("ide"), sub: Some("jetbrains") }.shown(&groups).1, None);
    }

    #[test]
    fn hovering_a_row_reports_only_a_change_of_submenu() {
        let mut state = shown();
        let ide = Flyouts { group: Some("ide"), sub: None };
        assert!(state.hover(ide));
        assert!(!state.hover(ide));
        assert_eq!(state.menu, Some(ide));
    }

    #[test]
    fn a_closed_menu_ignores_hovers() {
        let mut state = OpenIn::default();
        assert!(!state.hover(Flyouts { group: Some("ide"), sub: None }));
        assert_eq!(state.menu, None);
    }

    #[test]
    fn a_press_outside_closes_the_menu() {
        let mut state = shown();
        assert!(state.press_outside());
        assert_eq!(state.menu, None);
        assert!(!state.press_outside());
    }
}
