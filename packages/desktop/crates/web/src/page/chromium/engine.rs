//! CEF's one engine per process: started by the first page, pumped from the app's own loop (CEF's
//! `external_message_pump`), and the subprocesses it runs this same binary as.

use cef::*;
use std::cell::Cell;
use std::path::{Path, PathBuf};
use std::sync::{Mutex, OnceLock};
use std::time::{Duration, Instant};

static PROFILE: OnceLock<PathBuf> = OnceLock::new();
static WAKER: OnceLock<Box<dyn Fn() + Send + Sync>> = OnceLock::new();
/// When CEF last asked to run next; it asks from any of its threads.
static DUE: Mutex<Option<Instant>> = Mutex::new(None);

thread_local! {
    /// Whether CEF started: unset until the first page.
    static STARTED: Cell<Option<bool>> = const { Cell::new(None) };
    /// Open pages; with none, CEF is pumped only as it asks.
    pub(super) static PAGES: Cell<usize> = const { Cell::new(0) };
}

/// The prefix of a console message that is a post to `window.ipc`, which [`SCRIPT`] defines.
pub(super) const IPC: &str = "__anywhere_ipc__:";

/// Run in each main frame before its own scripts. wry defines `window.ipc`; here a post goes out as a console message,
/// through a `console.debug` taken before the page can replace it.
const IPC_SCRIPT: &str = "(() => {
    const debug = console.debug.bind(console);
    const ipc = Object.freeze({ postMessage: (m) => debug('__anywhere_ipc__:' + String(m)) });
    Object.defineProperty(window, 'ipc', { value: ipc });
})();";

/// Where the engine keeps cookies, storage and its cache; unset, pages forget everything when the app quits.
pub fn set_profile(dir: PathBuf) {
    let _ = PROFILE.set(dir);
}

/// What wakes the app's loop to call [`pump`] sooner than it said; it runs on any thread.
pub fn set_waker(wake: impl Fn() + Send + Sync + 'static) {
    let _ = WAKER.set(Box::new(wake));
}

fn wake() {
    if let Some(wake) = WAKER.get() {
        wake();
    }
}

fn due() -> std::sync::MutexGuard<'static, Option<Instant>> {
    DUE.lock().unwrap_or_else(|e| e.into_inner())
}

/// Runs CEF's work if it is due, and says how long until it next is. Call on the main thread, never from inside a
/// page's callback.
pub fn pump() -> Duration {
    if STARTED.get() != Some(true) {
        return Duration::from_secs(3600);
    }
    let ready = {
        let mut due = due();
        let ready = due.is_none_or(|at| at <= Instant::now());
        if ready {
            *due = None;
        }
        ready
    };
    if ready {
        do_message_loop_work();
    }
    // CEF's own pump (cefclient) runs at least 30 times a second while it has work it didn't schedule.
    let most = if PAGES.get() > 0 { Duration::from_millis(1000 / 30) } else { Duration::from_secs(1) };
    due().map_or(most, |at| at.saturating_duration_since(Instant::now()).min(most))
}

/// When this binary was started by CEF as one of its subprocesses (renderer, GPU, …), runs it and returns its exit code.
/// Call first thing in `main`.
pub fn subprocess() -> Option<i32> {
    if !std::env::args().any(|a| a.starts_with("--type=")) {
        return None;
    }
    let _ = api_hash(sys::CEF_API_VERSION_LAST, 0);
    let args = args::Args::new();
    let mut app = ZoesApp::new();
    Some(execute_process(Some(args.as_main_args()), Some(&mut app), std::ptr::null_mut()))
}

/// Starts CEF in this, the browser, process, once.
pub(super) fn start() -> Result<(), String> {
    match STARTED.get() {
        Some(true) => return Ok(()),
        Some(false) => return Err("Chromium didn't start".into()),
        None => {}
    }
    let ok = initialize_here();
    STARTED.set(Some(ok));
    if !ok {
        return Err("Chromium didn't start".into());
    }
    wake();
    Ok(())
}

fn initialize_here() -> bool {
    let _ = api_hash(sys::CEF_API_VERSION_LAST, 0);
    let Some(runtime) = std::fs::read_to_string("/proc/self/maps").ok().and_then(|maps| library_dir(&maps)) else { return false };
    let profile = PROFILE.get().cloned().unwrap_or_else(|| std::env::temp_dir().join(format!("anywhere-browser-{}", std::process::id())));
    let _ = std::fs::create_dir_all(&profile);
    let path = |p: &Path| CefString::from(p.to_string_lossy().as_ref());
    let settings = Settings {
        no_sandbox: 1,
        windowless_rendering_enabled: 1,
        external_message_pump: 1,
        resources_dir_path: path(&runtime),
        locales_dir_path: path(&runtime.join("locales")),
        root_cache_path: path(&profile),
        cache_path: path(&profile),
        persist_session_cookies: 1,
        log_file: path(&profile.join("chromium.log")),
        log_severity: LogSeverity::ERROR,
        ..Default::default()
    };
    let args = args::Args::new();
    let mut app = ZoesApp::new();
    initialize(Some(args.as_main_args()), Some(&settings), Some(&mut app), std::ptr::null_mut()) == 1
}

/// The folder of the `libcef.so` this process loaded, read from `/proc/self/maps`: its `.pak`s and `locales/` sit beside it.
fn library_dir(maps: &str) -> Option<PathBuf> {
    maps.lines()
        .filter_map(|line| line.split_whitespace().nth(5))
        .find(|path| path.ends_with("/libcef.so"))
        .and_then(|path| Path::new(path).parent())
        .map(Path::to_path_buf)
}

wrap_app! {
    struct ZoesApp;

    impl App {
        fn on_before_command_line_processing(&self, process_type: Option<&CefStringUtf16>, command_line: Option<&mut CommandLine>) {
            let (Some(command_line), None) = (command_line, process_type.filter(|t| !t.to_string().is_empty())) else { return };
            // With no X server (Wayland without Xwayland) Chromium's default X11 platform can't start; pages draw
            // offscreen anyway, only the clipboard needs X.
            if std::env::var_os("DISPLAY").is_none() {
                command_line.append_switch_with_value(Some(&"ozone-platform".into()), Some(&"headless".into()));
            }
        }

        fn browser_process_handler(&self) -> Option<BrowserProcessHandler> {
            Some(Pump::new())
        }

        fn render_process_handler(&self) -> Option<RenderProcessHandler> {
            Some(Scripts::new())
        }
    }
}

wrap_browser_process_handler! {
    struct Pump;

    impl BrowserProcessHandler {
        fn on_schedule_message_pump_work(&self, delay_ms: i64) {
            let at = Instant::now() + Duration::from_millis(delay_ms.max(0) as u64);
            {
                let mut due = due();
                if due.is_none_or(|d| at < d) {
                    *due = Some(at);
                }
            }
            wake();
        }
    }
}

wrap_render_process_handler! {
    struct Scripts;

    impl RenderProcessHandler {
        fn on_context_created(&self, _browser: Option<&mut Browser>, frame: Option<&mut Frame>, context: Option<&mut V8Context>) {
            let (Some(frame), Some(context)) = (frame, context) else { return };
            if frame.is_main() == 0 {
                return;
            }
            for script in [IPC_SCRIPT, crate::pick::SCRIPT] {
                let (mut value, mut exception) = (None, None);
                context.eval(Some(&script.into()), None, 0, Some(&mut value), Some(&mut exception));
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::library_dir;
    use std::path::PathBuf;

    #[test]
    fn the_runtime_is_found_beside_the_loaded_libcef() {
        let maps = "\
7f0000000000-7f0000001000 r--p 00000000 00:1f 123 /usr/lib/libc.so.6
7f1000000000-7f1000001000 r-xp 00001000 00:1f 456 /opt/Zoes/cef/libcef.so
7f2000000000-7f2000001000 rw-p 00000000 00:00 0
";
        assert_eq!(library_dir(maps), Some(PathBuf::from("/opt/Zoes/cef")));
        assert_eq!(library_dir("7f0-7f1 r--p 0 00:1f 1 /usr/lib/libcef.so.bak\n"), None);
    }
}
