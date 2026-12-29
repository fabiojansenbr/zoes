use super::Service;
use serde::Deserialize;
use std::path::PathBuf;

/// What `pocketd service … --json` prints.
#[derive(Deserialize)]
struct State {
    installed: bool,
}

/// The pocketd the release package ships beside the app's own binary.
fn pocketd() -> Result<PathBuf, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let path = exe.with_file_name(if cfg!(windows) { "pocketd.exe" } else { "pocketd" });
    if path.is_file() { Ok(path) } else { Err(format!("{} is missing", path.display())) }
}

fn run(program: impl AsRef<std::ffi::OsStr>, args: &[&str]) -> Result<String, String> {
    let mut cmd = crate::command(program);
    cmd.args(args);
    let out = cmd.output().map_err(|e| e.to_string())?;
    if out.status.success() { Ok(String::from_utf8_lossy(&out.stdout).into_owned()) } else { Err(String::from_utf8_lossy(&out.stderr).trim().to_string()) }
}

/// Runs `pocketd service <action>` for the app's own label, apart from a host install's.
fn service(action: &str) -> Result<State, String> {
    let out = run(pocketd()?, &["service", action, "--json", "--label", channel::daemon_label()])?;
    out.lines().rev().find_map(|l| serde_json::from_str(l).ok()).ok_or_else(|| format!("pocketd service {action}: {out}"))
}

/// The owner token this app sends its own pocketd, minted once with `pocketd pair` and kept in `file`.
#[cfg(windows)]
pub fn own_token(file: &std::path::Path) -> Option<String> {
    if let Ok(token) = std::fs::read_to_string(file).map(|t| t.trim().to_string())
        && !token.is_empty()
    {
        return Some(token);
    }
    // A dev build has no pocketd beside it; the one on PATH is the one running.
    let out = run(pocketd().unwrap_or_else(|_| "pocketd".into()), &["pair", "--json", "--name", "Zoes desktop"]).ok()?;
    let token = out.lines().rev().find_map(|l| serde_json::from_str::<serde_json::Value>(l).ok()?["token"].as_str().map(String::from))?;
    std::fs::write(file, &token).ok()?;
    Some(token)
}

pub fn status() -> Service {
    match service("status") {
        Ok(s) if s.installed => Service::Enabled,
        Ok(_) => Service::NotRegistered,
        Err(_) => Service::NotFound,
    }
}

pub fn register() -> Result<(), String> {
    service("install").map(|_| ())
}

/// No app bundle to swap off macOS.
pub fn bundle_version() -> Option<String> {
    None
}

/// Restarts the service; pocketd resumes its agents on the way back.
pub fn restart() -> Result<(), String> {
    let label = channel::daemon_label();
    #[cfg(windows)]
    {
        let _ = run("schtasks", &["/End", "/TN", label]);
        run("schtasks", &["/Run", "/TN", label]).map(|_| ())
    }
    #[cfg(not(windows))]
    run("systemctl", &["--user", "restart", &format!("{label}.service")]).map(|_| ())
}

/// Makes the app itself open at login, or not: an XDG autostart entry, or the Run key on Windows.
pub fn open_at_login(on: bool) -> Result<(), String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    #[cfg(windows)]
    {
        let key = r"HKCU\Software\Microsoft\Windows\CurrentVersion\Run";
        let name = channel::bundle_id();
        let result = if on {
            run("reg", &["add", key, "/v", name, "/t", "REG_SZ", "/d", &format!("\"{}\"", exe.display()), "/f"])
        } else {
            run("reg", &["delete", key, "/v", name, "/f"])
        };
        // Deleting a value that isn't there fails, and leaves what was asked for.
        result.map(|_| ()).or_else(|e| if on { Err(e) } else { Ok(()) })
    }
    #[cfg(not(windows))]
    {
        let dir = xdg_dir("XDG_CONFIG_HOME", ".config")?.join("autostart");
        let path = dir.join(format!("{}.desktop", channel::bundle_id()));
        if !on {
            return match std::fs::remove_file(&path) {
                Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(e.to_string()),
                _ => Ok(()),
            };
        }
        std::fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
        std::fs::write(&path, autostart_entry(&exe.to_string_lossy(), channel::bundle_id())).map_err(|e| e.to_string())
    }
}

#[cfg(windows)]
type MenuIcon = i32;
#[cfg(not(windows))]
type MenuIcon = &'static [u8];

/// Points the app-menu entry at this binary; runs every launch so a moved folder is picked up.
pub fn add_to_app_menu(icon: MenuIcon) {
    if let Err(e) = std::env::current_exe().map_err(|e| e.to_string()).and_then(|exe| app_menu_entry(&exe, icon)) {
        eprintln!("app menu entry: {e}");
    }
}

#[cfg(not(windows))]
fn app_menu_entry(exe: &std::path::Path, icon: MenuIcon) -> Result<(), String> {
    let id = channel::bundle_id();
    let data = xdg_dir("XDG_DATA_HOME", ".local/share")?;
    // hicolor has no 1024x1024 folder; a 1024px icon is the doubled 512.
    let icons = data.join("icons/hicolor/512x512@2/apps");
    let apps = data.join("applications");
    for dir in [&icons, &apps] {
        std::fs::create_dir_all(dir).map_err(|e| e.to_string())?;
    }
    let icon_path = icons.join(format!("{id}.png"));
    if std::fs::read(&icon_path).ok().as_deref() != Some(icon) {
        std::fs::write(icon_path, icon).map_err(|e| e.to_string())?;
    }
    let path = apps.join(format!("{id}.desktop"));
    let exe = exe.to_string_lossy();
    // A menu editor saves the user's changes (hidden, renamed) into this file; replace it only once the app has moved.
    if std::fs::read_to_string(&path).is_ok_and(|old| old.lines().any(|l| l == exec_line(&exe))) {
        return Ok(());
    }
    std::fs::write(path, desktop_entry(&exe, id)).map_err(|e| e.to_string())
}

/// Start menu shortcut with the process's AppUserModelID, so the taskbar groups the window and pins under it.
#[cfg(windows)]
fn app_menu_entry(exe: &std::path::Path, icon: MenuIcon) -> Result<(), String> {
    use std::mem::ManuallyDrop;
    use windows::Win32::Storage::EnhancedStorage::PKEY_AppUserModel_ID;
    use windows::Win32::System::Com::StructuredStorage::{PROPVARIANT, PROPVARIANT_0, PROPVARIANT_0_0, PROPVARIANT_0_0_0};
    use windows::Win32::System::Com::{CLSCTX_INPROC_SERVER, COINIT_APARTMENTTHREADED, CoCreateInstance, CoInitializeEx, CoUninitialize, IPersistFile};
    use windows::Win32::System::Variant::VT_LPWSTR;
    use windows::Win32::UI::Shell::PropertiesSystem::IPropertyStore;
    use windows::Win32::UI::Shell::{IShellLinkW, SHStrDupW, ShellLink};
    use windows::core::{HSTRING, Interface};

    let programs = std::env::var_os("APPDATA").map(PathBuf::from).ok_or("APPDATA isn't set")?.join(r"Microsoft\Windows\Start Menu\Programs");
    let shortcut = || -> windows::core::Result<()> {
        unsafe {
            let link: IShellLinkW = CoCreateInstance(&ShellLink, None, CLSCTX_INPROC_SERVER)?;
            link.SetPath(&HSTRING::from(exe.as_os_str()))?;
            link.SetIconLocation(&HSTRING::from(exe.as_os_str()), icon)?;
            // The ID must be a VT_LPWSTR, which windows-rs has no constructor for; PropVariantClear on drop frees the copy.
            let id = PROPVARIANT {
                Anonymous: PROPVARIANT_0 {
                    Anonymous: ManuallyDrop::new(PROPVARIANT_0_0 {
                        vt: VT_LPWSTR,
                        Anonymous: PROPVARIANT_0_0_0 { pwszVal: SHStrDupW(&HSTRING::from(channel::bundle_id()))? },
                        ..Default::default()
                    }),
                },
            };
            let store: IPropertyStore = link.cast()?;
            store.SetValue(&PKEY_AppUserModel_ID, &id)?;
            store.Commit()?;
            link.cast::<IPersistFile>()?.Save(&HSTRING::from(programs.join("Zoes.lnk").as_os_str()), true)
        }
    };
    unsafe { CoInitializeEx(None, COINIT_APARTMENTTHREADED) }.ok().map_err(|e| e.to_string())?;
    let result = shortcut();
    unsafe { CoUninitialize() };
    result.map_err(|e| e.to_string())
}

#[cfg(not(windows))]
fn xdg_dir(var: &str, default: &str) -> Result<PathBuf, String> {
    std::env::var_os(var)
        .map(PathBuf::from)
        .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(default)))
        .ok_or_else(|| "HOME isn't set".to_string())
}

/// Only macOS can switch the service off behind the app's back, so there is nothing to open.
pub fn open_login_items() {}

#[cfg(not(windows))]
fn exec_line(exe: &str) -> String {
    // The Exec key quotes with "…", escapes ", `, $ and \ inside them, and doubles % so it isn't a field code. The
    // key's string unescaping runs first, so each of those backslashes is itself written doubled.
    let exe: String = exe
        .chars()
        .flat_map(|c| match c {
            '"' | '`' | '$' => vec!['\\', '\\', c],
            '\\' => vec!['\\'; 4],
            '%' => vec!['%', '%'],
            _ => vec![c],
        })
        .collect();
    format!("Exec=\"{exe}\"")
}

#[cfg(not(windows))]
fn desktop_entry(exe: &str, id: &str) -> String {
    format!("[Desktop Entry]\nType=Application\nName=Zoes\n{}\nIcon={id}\nStartupWMClass={id}\nCategories=Development;\n", exec_line(exe))
}

#[cfg(not(windows))]
fn autostart_entry(exe: &str, id: &str) -> String {
    desktop_entry(exe, id) + "X-GNOME-Autostart-enabled=true\n"
}

#[cfg(all(test, not(windows)))]
mod tests {
    use super::{autostart_entry, desktop_entry};

    #[test]
    fn the_autostart_entry_quotes_the_app_path() {
        assert!(autostart_entry("/opt/Any where/anywhere", "id").contains("Exec=\"/opt/Any where/anywhere\"\n"));
        assert!(autostart_entry("/home/a$b/x", "id").contains("Exec=\"/home/a\\\\$b/x\"\n"));
        assert!(autostart_entry("/home/100%/x", "id").contains("Exec=\"/home/100%%/x\"\n"));
    }

    #[test]
    fn the_app_menu_entry_names_its_icon_and_window_by_the_app_id() {
        let entry = desktop_entry("/opt/Zoes/pocket-desktop", "dev.mingo.anywhere");
        assert!(entry.starts_with("[Desktop Entry]\n"));
        assert!(entry.contains("\nIcon=dev.mingo.anywhere\n"));
        assert!(entry.contains("\nStartupWMClass=dev.mingo.anywhere\n"));
        assert!(!entry.contains("Autostart"));
    }
}
