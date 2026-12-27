# Build speed across worktrees and machines

Run `scripts/setup-build-cache.sh` once per machine. It installs [mr boxington](https://mr-boxington.jdx.dev) (`mbx`) and a `cargo` shim, and removes the sccache wrapper earlier versions of the script set. Put the directory it prints ahead of `~/.cargo/bin` on `PATH`; `mbx doctor` says whether plain `cargo` goes through mbx. Without the shim, `mbx build` works in place of `cargo build`.

- **Across worktrees:** every worktree shares one store, vendored crates (gpui) included. A new worktree's first `cargo build --workspace` takes about 45s instead of 5 minutes (M-series Mac).
- **`target/` becomes a symlink** into mbx's cache directory. `mbx gc` runs by itself: it deletes the targets of removed worktrees and keeps the rest within a budget.
- **Low disk:** while less than 10% of the disk is free, mbx evicts what it just stored. On a nearly full disk, lower that: `mbx settings set gc.min_free_size 10GiB`.
- **CI:** `.github/actions/setup-mbx` restores the desktop jobs' cache, which `cache-mac.yml` saves on each push to main that touches the desktop. The release, Dev and UI capture workflows keep their own caches and don't use mbx.
- **`[profile.dev] debug = false`** skips `dsymutil`, which `split-debuginfo = "packed"` runs after every link when there is debug info (73s for `pocket-desktop`), and shrinks `target/`. A panic still names its file and line; backtrace frames show only function names. Set `debug = "line-tables-only"` locally for line numbers in backtraces, or `debug = true` if a debugger needs variables.
- **Linker:** Rust 1.90+ links x86_64 Linux with `rust-lld` already. For mold, add to `~/.cargo/config.toml`:
  ```toml
  [target.x86_64-unknown-linux-gnu]
  rustflags = ["-C", "link-arg=-fuse-ld=mold"]
  ```
- **Linux only:** `term` needs `libghostty-vt.a`; run `scripts/build-ghostty.sh` before the first build.
