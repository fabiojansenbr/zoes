use super::catalog::Setting;

const GROUP: &str = "Help improve Zoes";

pub(super) const ROWS: &[Setting] = &[
    Setting::switch("crash-reports", GROUP, "Send crash reports", |s| s.privacy.crashes, |s, on| s.privacy.crashes = on)
        .hint(concat!("If Zoes crashes: which part broke, and your Zoes and ", channel::os_name!(), " version"))
        .effect(|d, cx| d.apply_privacy(cx)),
    Setting::switch("usage-statistics", GROUP, "Send usage statistics", |s| s.privacy.usage, |s, on| s.privacy.usage = on)
        .hint("Which features you use, as counts. Never what you type, your code or your terminals")
        .effect(|d, cx| d.apply_privacy(cx)),
];
