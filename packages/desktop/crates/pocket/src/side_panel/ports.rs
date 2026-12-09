use super::branch_of;
use crate::desktop::Desktop;
use crate::desktop::chrome::Screen;
use agents::ports::Port;
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::path::Path;
use std::time::{Duration, Instant};
use theme::*;
use workspace::{Place, Tab};

const PULSE: Duration = Duration::from_millis(2400);
/// The share of a pulse the ring spreads over; it rests for the rest.
const SPREAD_UNTIL: f32 = 0.7;
const RING: f32 = 5.;
const FADE: Duration = Duration::from_millis(120);
const RUNNERS: [&str; 4] = ["npm", "pnpm", "yarn", "bun"];
const INTERPRETERS: [&str; 5] = ["node", "deno", "bun", "python", "python3"];

fn basename(path: &str) -> &str {
    path.rsplit('/').next().unwrap_or(path)
}

/// The first of a command's arguments that isn't `run`.
fn script<'a>(args: &[&'a str]) -> Option<&'a str> {
    args.iter().copied().find(|a| *a != "run")
}

/// One process may listen on several ports, so a row is known by both.
fn key(pid: i64, port: u16) -> u64 {
    (pid as u64) << 16 | u64::from(port)
}

/// How visible a row's actions are on their way in or out.
#[derive(Default)]
struct Fade {
    on: bool,
    from: f32,
    since: Option<Instant>,
}

impl Fade {
    /// Heads for `on` from wherever it is; says how visible it is at `now`, and whether it is still moving.
    fn tick(&mut self, on: bool, now: Instant) -> (f32, bool) {
        if on != self.on {
            (self.from, _) = self.tick(self.on, now);
            (self.on, self.since) = (on, Some(now));
        }
        let to = if self.on { 1. } else { 0. };
        let Some(since) = self.since else { return (to, false) };
        let t = (now.duration_since(since).as_secs_f32() / FADE.as_secs_f32()).min(1.);
        (self.from + (to - self.from) * ui::ease::cubic_bezier(0., 0., 0.58, 1.)(t), t < 1.)
    }
}

/// A port row's Open and Stop, which show while the pointer is on the row or the keyboard on one of them.
pub(super) struct Actions {
    focus: [FocusHandle; 2],
    hovered: bool,
    fade: Fade,
}

/// What a port's row calls it, from the command that listens: the script a package manager runs, the script an
/// interpreter runs (its package bin's name, or the file's stem), else the program.
pub(crate) fn name(argv: &[String]) -> String {
    let Some(program) = argv.first().map(|p| basename(p)) else { return String::new() };
    let args: Vec<&str> = argv[1..].iter().map(String::as_str).filter(|a| !a.starts_with('-')).collect();
    if RUNNERS.contains(&program)
        && let Some(s) = script(&args).filter(|s| !s.contains('/') && !s.contains('.'))
    {
        return s.to_string();
    }
    if INTERPRETERS.contains(&program)
        && let Some(path) = script(&args)
    {
        let file = basename(path);
        return Path::new(file).file_stem().map_or(file, |s| s.to_str().unwrap_or(file)).to_string();
    }
    program.to_string()
}

/// The path a port's address opens at: the project's dev URL's when it names this port, else the root.
pub(crate) fn url_path(dev_url: &str, port: u16) -> String {
    let rest = dev_url.split_once("://").map_or(dev_url, |(_, r)| r);
    let (host, path) = rest.find('/').map_or((rest, "/"), |i| (&rest[..i], &rest[i..]));
    match host.rsplit_once(':').and_then(|(_, p)| p.parse::<u16>().ok()) {
        Some(p) if p == port => path.to_string(),
        _ => "/".into(),
    }
}

/// How long a port has listened, from `started` to `now` in Unix seconds: "up 2h 14m", "up 5m", "just now".
pub(crate) fn uptime(started: i64, now: i64) -> String {
    let secs = (now - started).max(0);
    let (h, m) = (secs / 3600, secs % 3600 / 60);
    match (h, m) {
        (0, 0) => "just now".into(),
        (0, m) => format!("up {m}m"),
        (h, m) => format!("up {h}h {m}m"),
    }
}

fn open_port(url: String, cx: &mut Context<Desktop>) -> impl Fn(&ClickEvent, &mut Window, &mut App) + 'static {
    cx.listener(move |this, _: &ClickEvent, window, cx| {
        cx.stop_propagation();
        this.open_port(url.clone(), window, cx);
    })
}

fn unix_now() -> i64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map_or(0, |d| d.as_secs() as i64)
}

/// A port as its row shows it.
struct Shown {
    port: Port,
    name: String,
    branch: String,
    url: String,
}

impl Desktop {
    /// The ports listening on this Mac under the current project's worktrees.
    fn side_ports_shown(&self) -> Vec<Shown> {
        let trees = self.project_trees();
        let dev_url = self.project.as_ref().and_then(|p| self.store.repos.get(p)).map(|r| r.dev_url.as_str()).unwrap_or_default();
        let ports = self.agents.ports.get("").map(Vec::as_slice).unwrap_or_default();
        ports
            .iter()
            .filter_map(|p| {
                let branch = branch_of(&p.cwd, &trees)?.to_string();
                let url = format!("http://localhost:{}{}", p.port, url_path(dev_url, p.port));
                Some(Shown { name: name(&p.argv), branch, url, port: p.clone() })
            })
            .collect()
    }

    pub(super) fn side_ports(&mut self, window: &mut Window, cx: &mut Context<Self>) -> AnyElement {
        let shown = self.side_ports_shown();
        self.side_panel.actions.retain(|k, _| shown.iter().any(|s| key(s.port.pid, s.port.port) == *k));
        let body = div().id("side-ports").flex_1().min_h_0().p(px(6.)).overflow_y_scroll().track_scroll(&self.side_panel.ports);
        if shown.is_empty() {
            return body
                .child(div().py(px(48.)).flex().justify_center().text_size(px(13.)).text_color(TEXT_3).child("Nothing is listening."))
                .into_any_element();
        }
        let (now, reduce) = (unix_now(), cx.reduce_motion());
        body.children(shown.into_iter().map(|s| self.port_row(s, now, reduce, window, cx))).into_any_element()
    }

    fn port_row(&mut self, s: Shown, now: i64, reduce: bool, window: &mut Window, cx: &mut Context<Self>) -> Stateful<Div> {
        let Shown { port: p, name, branch, url } = s;
        let (pid, key) = (p.pid, key(p.pid, p.port));
        let dot = div().relative().mt(px(6.)).size(px(8.)).flex_none().map(|d| {
            let core = div().absolute().inset_0().rounded_full().bg(SUCCESS);
            if reduce {
                return d.child(core);
            }
            let ring = div().absolute().rounded_full().with_animation(("port-pulse", key), Animation::new(PULSE).repeat_synced().with_max_fps(20.), |r, t| {
                let k = ui::ease::cubic_bezier(0., 0., 0.58, 1.)((t / SPREAD_UNTIL).min(1.));
                let spread = RING * k;
                r.top(px(-spread)).left(px(-spread)).size(px(8. + 2. * spread)).bg(Hsla::from(SUCCESS).opacity(0.45 * (1. - k)))
            });
            d.child(ring).child(core)
        });
        let chip = div()
            .id(("port-url", key))
            .h(px(20.))
            .px(px(6.))
            .flex()
            .flex_none()
            .items_center()
            .gap(px(4.))
            .rounded(px(6.))
            .bg(FILL_2)
            .text_color(TEXT_2)
            .font_family(MONO)
            .text_size(px(11.5))
            .cursor_pointer()
            .hover(|s| s.bg(FILL_3).text_color(TEXT))
            .child(format!(":{}", p.port))
            .child(icon("external", 11., TEXT_4))
            .on_click(open_port(url.clone(), cx));
        let line1 = div()
            .h(px(20.))
            .flex()
            .items_center()
            .gap(px(8.))
            .min_w_0()
            .child(div().min_w_0().truncate().text_size(px(13.)).font_weight(FontWeight::MEDIUM).text_color(TEXT).child(name.clone()))
            .child(chip);
        let line2 = div()
            .flex()
            .items_center()
            .gap(px(6.))
            .min_w_0()
            .whitespace_nowrap()
            .text_size(px(12.))
            .line_height(px(16.8))
            .text_color(TEXT_4)
            .child(icon("branch", 11., TEXT_5))
            .child(div().min_w_0().truncate().child(branch))
            .child("\u{b7}")
            .child(div().flex_none().child(uptime(p.started_at, now)));
        let line3 = div().truncate().font_family(MONO).text_size(px(11.5)).line_height(px(14.)).text_color(TEXT_4).child(format!("$ {}", p.argv.join(" ")));
        let row = self.side_panel.actions.entry(key).or_insert_with(|| Actions {
            focus: std::array::from_fn(|_| cx.focus_handle().tab_stop(true)),
            hovered: false,
            fade: Fade::default(),
        });
        let on = row.hovered || row.focus.iter().any(|f| f.is_focused(window));
        let (opacity, fading) = row.fade.tick(on, Instant::now());
        if fading {
            window.request_animation_frame();
        }
        let [open_focus, stop_focus] = row.focus.clone();
        let action = |id: &'static str, glyph: &'static str, tip: &'static str, focus: FocusHandle| {
            ui::control(div().id((id, key)))
                .track_focus(&focus)
                .focus_visible(|s| s.bg(FILL_2).shadow(vec![ui::ring(ACCENT_GLOW, 2.).inset()]))
                // A click leaves the keyboard where it was, so the actions don't stay shown after it.
                .on_mouse_down(MouseButton::Left, |_, window, _| window.prevent_default())
                .size(px(24.))
                .flex()
                .items_center()
                .justify_center()
                .rounded(px(6.))
                .cursor_pointer()
                .text_color(TEXT_2)
                .group("port-action")
                .hover(|s| s.bg(FILL_2))
                .active(|s| s.bg(FILL_3))
                .child(icon(glyph, 14., TEXT_2).group_hover("port-action", |s| s.text_color(TEXT)))
                .tooltip(move |window, cx| Tooltip::new(tip).build(window, cx))
        };
        let label = format!("Stopped {name} on :{}", p.port);
        let actions = div()
            .flex()
            .flex_none()
            .gap(px(1.))
            .opacity(opacity)
            .child(action("port-open", "machine-monitor", "Open in Browser", open_focus).on_click(open_port(url, cx)))
            .child(action("port-stop", "stop", "Stop", stop_focus).on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                cx.stop_propagation();
                this.stop_port(pid, label.clone());
            })));
        div()
            .id(("port", key))
            .on_hover(cx.listener(move |this, over: &bool, _, cx| {
                if let Some(row) = this.side_panel.actions.get_mut(&key) {
                    row.hovered = *over;
                    cx.notify();
                }
            }))
            .flex()
            .items_start()
            .gap(px(10.))
            .px(px(8.))
            .py(px(9.))
            .rounded(px(9.))
            .hover(|s| s.bg(FILL_1))
            .child(dot)
            .child(div().flex_1().min_w_0().flex().flex_col().gap(px(3.)).child(line1).child(line2).child(line3))
            .child(actions)
    }

    /// Shows `url` in the browser tab already at it, else in a new one.
    fn open_port(&mut self, url: String, window: &mut Window, cx: &mut Context<Self>) {
        let same = |u: &str| u.trim_end_matches('/') == url.trim_end_matches('/');
        let open = self.place(cx).and_then(|tree| {
            self.workspaces.read(cx).get(&tree)?.tree.find(|t| matches!(t, Tab::Web(id) if self.browsers.tabs.get(id).is_some_and(|b| same(&b.url))))
        });
        match open {
            Some((pane, i)) => {
                self.screen = Screen::Sessions;
                self.select_tab(pane, i, window, cx);
                cx.notify();
            }
            None => self.open_browser_at(Place::Pane(None), Some(url), window, cx),
        }
    }

    fn stop_port(&mut self, pid: i64, said: String) {
        let request = self.outbox.local.port_stop(pid);
        self.side_panel.stopping.insert(request, said);
    }

    /// pocketd's answer to a stop: a toast saying what stopped, or why it couldn't.
    pub(crate) fn on_port_stopped(&mut self, request: String, stopped: Result<i64, String>, cx: &mut Context<Self>) {
        let Some(said) = self.side_panel.stopping.remove(&request) else { return };
        match stopped {
            Ok(_) => self.show_notice(crate::explorer::toast::Notice::Said(said), cx),
            Err(why) => self.fail(why, cx),
        }
        cx.notify();
    }
}

#[cfg(test)]
mod tests {
    use super::{FADE, Fade, key, name, uptime, url_path};
    use std::time::Instant;

    #[test]
    fn a_rows_actions_fade_in_and_turn_back_from_where_they_are() {
        let (mut fade, start) = (Fade::default(), Instant::now());
        assert_eq!(fade.tick(false, start), (0., false));
        assert_eq!(fade.tick(true, start), (0., true));
        let (halfway, _) = fade.tick(true, start + FADE / 2);
        assert!(halfway > 0.5 && halfway < 1.);
        assert_eq!(fade.tick(false, start + FADE / 2), (halfway, true));
        assert_eq!(fade.tick(false, start + FADE * 2), (0., false));
    }

    fn argv(s: &str) -> Vec<String> {
        s.split(' ').map(String::from).collect()
    }

    #[test]
    fn each_port_of_a_process_is_its_own_row() {
        assert_ne!(key(4242, 8081), key(4242, 8082));
        assert_ne!(key(4242, 8081), key(4243, 8081));
    }

    #[test]
    fn a_package_managers_port_is_named_after_its_script() {
        assert_eq!(name(&argv("pnpm start")), "start");
        assert_eq!(name(&argv("/usr/local/bin/npm run dev")), "dev");
        assert_eq!(name(&argv("yarn storybook")), "storybook");
        assert_eq!(name(&argv("bun run --watch dev")), "dev");
    }

    #[test]
    fn an_interpreters_port_is_named_after_the_script_it_runs() {
        assert_eq!(name(&argv("node /abs/node_modules/.bin/vite")), "vite");
        assert_eq!(name(&argv("node mock/server.js")), "server");
        assert_eq!(name(&argv("python3 -u manage.py runserver")), "manage");
        assert_eq!(name(&argv("bun src/index.ts")), "index");
        assert_eq!(name(&argv("deno run -A main.ts")), "main");
    }

    #[test]
    fn any_other_port_is_named_after_its_program() {
        assert_eq!(name(&argv("/opt/bin/caddy run")), "caddy");
        assert_eq!(name(&argv("node")), "node");
        assert_eq!(name(&[]), "");
    }

    #[test]
    fn a_port_opens_at_the_dev_urls_path_only_when_the_dev_url_names_it() {
        assert_eq!(url_path("http://localhost:8081/session/restore", 8081), "/session/restore");
        assert_eq!(url_path("localhost:8081/health", 8081), "/health");
        assert_eq!(url_path("http://localhost:8081", 8081), "/");
        assert_eq!(url_path("http://localhost:8081/x", 6006), "/");
        assert_eq!(url_path("", 6006), "/");
    }

    #[test]
    fn uptime_reads_in_hours_and_minutes_and_just_now_under_a_minute() {
        assert_eq!(uptime(0, 2 * 3600 + 14 * 60 + 5), "up 2h 14m");
        assert_eq!(uptime(0, 5 * 60), "up 5m");
        assert_eq!(uptime(0, 59), "just now");
        assert_eq!(uptime(10, 0), "just now");
    }
}
