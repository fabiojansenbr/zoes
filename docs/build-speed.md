# Build speed across worktrees and machines

Run `scripts/setup-build-cache.sh` once per machine. It installs `sccache` and `cargo-sweep` and sets `build.rustc-wrapper` in `~/.cargo/config.toml` (user level, so CI and machines without sccache are unaffected).

- **sccache** reuses compiled registry crates (tree-sitter grammars, etc.) across worktrees. Each worktree keeps its own `target/`, so parallel builds never wait on one Cargo lock. Crates under `vendor/` (gpui) are path dependencies and sccache skips incremental builds, so expect them to rebuild per worktree.
- **`[profile.dev] debug = "line-tables-only"`** keeps backtraces readable and shrinks `target/`. Set `debug = true` locally if a debugger needs variables.
- **Linker:** Rust 1.90+ links x86_64 Linux with `rust-lld` already. For mold, add to `~/.cargo/config.toml`:
  ```toml
  [target.x86_64-unknown-linux-gnu]
  rustflags = ["-C", "link-arg=-fuse-ld=mold"]
  ```
- **Disk:** `cargo sweep --time 14` in a worktree drops build files not used for 14 days. Delete a worktree's `target/` when you remove the worktree.
- **Linux only:** `term` needs `libghostty-vt.a`; run `scripts/build-ghostty.sh` before the first build.
