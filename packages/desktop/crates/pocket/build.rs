fn main() {
    let os = std::env::var("CARGO_CFG_TARGET_OS");
    if os.as_deref() == Ok("windows") {
        windows_icon();
    }
    if os.as_deref() == Ok("linux") && std::env::var_os("CARGO_FEATURE_CEF").is_some() {
        chromium_rpath();
    }
}

/// Where the binary finds Chromium's `libcef.so`, which it loads when the first page opens: in `cef/` beside it, as a release ships it, or beside it, or in
/// `build/` beside it, where CEF's build copies its runtime in the target folder (Cargo 1.100 and later).
fn chromium_rpath() {
    println!("cargo:rustc-link-arg-bins=-Wl,-rpath,$ORIGIN/cef:$ORIGIN:$ORIGIN/build");
}

/// Embeds the app icon as resource 1, which gpui loads for the window and Explorer shows for the exe.
/// zig compiles it, being needed for a Windows build anyway (scripts/build-ghostty.sh), into a COFF object
/// rather than a .res, which only lld links: a native build links with GNU ld.
fn windows_icon() {
    let ico = std::path::Path::new(&std::env::var("CARGO_MANIFEST_DIR").expect("cargo sets CARGO_MANIFEST_DIR")).join("../../assets/AppIcon.ico");
    let out = std::path::PathBuf::from(std::env::var("OUT_DIR").expect("cargo sets OUT_DIR"));
    std::fs::write(out.join("app.rc"), format!("1 ICON \"{}\"\n", ico.display().to_string().replace('\\', "/"))).expect("OUT_DIR is writable");
    let res = out.join("app.o");
    let status = std::process::Command::new("zig")
        .arg("rc")
        .arg("/:output-format")
        .arg("coff")
        .arg("/:target")
        .arg(std::env::var("CARGO_CFG_TARGET_ARCH").expect("cargo sets CARGO_CFG_TARGET_ARCH"))
        .arg(format!("/fo{}", res.display()))
        .arg(out.join("app.rc"))
        .status()
        .unwrap_or_else(|e| panic!("zig rc: {e}; install zig to build for Windows"));
    assert!(status.success(), "zig rc failed");
    println!("cargo:rustc-link-arg-bins={}", res.display());
    println!("cargo:rerun-if-changed={}", ico.display());
}
