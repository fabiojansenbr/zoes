# Benchmarks

Measures the desktop app where it is used most, and keeps every run's report in `reports/` so that the next run shows what moved.

```sh
benchmarks/run.sh              # every scenario, three rounds. The report is saved.
benchmarks/run.sh chat diff    # only these. The report is printed, not saved.
benchmarks/run.sh --rounds 5   # more rounds, for a steadier median
benchmarks/run.sh --refresh    # every view drawn again each frame, not only what changed
```

It needs `cargo`, `bun`, and on Linux `cage`. A full run takes about seven minutes after the build.

## What a run does

Each scenario gets a fresh fake pocketd (`.ui-review/fixture`) and a fresh `pocket-desktop --capture` in every round, started through verify-zoes's `drive.sh --serve`. The runner sends the app the scenario's lines one at a time. The app has its own home and its own pocketd, so nothing reaches the Zoes you are running. On Linux it draws into `cage`, a headless compositor, at 1280x720 whatever your monitor is.

The fixture listens on a port it picks at random, and now and then another program holds that port. So a round whose fixture fails before the app is started runs once more. Any other failure fails the scenario, and a run with a failed scenario is not saved. Neither is a run during which the app or the fixture changed, since its rounds did not all measure the same code.

There are two kinds of measure.

- **Frames.** `bench` and `bench-scroll` time the main thread drawing one frame of the whole window, in ms. `bench` draws 60 frames, each after a notify, as the daemon poll and the git refresh cause one. `bench-scroll` draws 300 frames while it scrolls. The report gives p50, p90 and max. For a scroll it also counts the frames over 8.3 ms, which is one frame at 120 Hz.
- **Live.** `cpu` reads the CPU the app uses by itself over a stretch of time, as a percent of one core. It gives the whole process, its main thread (Linux only), and its memory at the end.

A report holds the median of each number over the rounds.

## Scenarios

| File | What is on screen | Measures |
| --- | --- | --- |
| `chat` | A chat 1200 items long | A frame at its end, scrolling back, scrolling forward |
| `chat-markdown` | A chat of long Markdown replies | The same three |
| `chat-streaming` | A chat while a reply's code block streams in | CPU over 3 s of the stream |
| `sidebar` | 66 sessions and 1200 changed files | A frame of the new session form, scrolling the sidebar, CPU over 10 s left alone |
| `terminal` | A session's terminal | A frame |
| `changes` | The Changes list with 1200 changed files | A frame, scrolling the list |
| `changes-feed` | The Changes feed with 1200 changed files | A frame, scrolling the feed |
| `diff` | A diff of 5000 added lines | A frame, scrolling down |
| `settings` | Settings, on the keyboard shortcuts | A frame, scrolling down |
| `simulator` | The Simulator with two emulators streaming at 60 frames a second | A frame, CPU over 10 s of both playing |

The Simulator's emulators come from `device.ts`, a stand-in for zoes-device that plays `clip.h264` on a loop to each stream. The scenario fails if the app never acknowledges a stream, or asks for a key frame because it could not decode one.

## Reading a report

Each number has a "Since last run" column. The last run is the latest earlier report in `reports/` from the same machine (same OS, CPU, thread count and window size) in the same mode. A measure is compared only if its scenario file has not changed since.

- A frame's p50 within 7% of the last run's is noise. Live CPU within 1 point is noise. Past that, the column reads **slower** or **more** in bold, or faster or less. Both limits fit the default three rounds. One round moves more.
- The header says how much other work ran beside the scenarios, in cores. For each round of a scenario, the runner takes what all the CPUs did while the app was up, less the app's share and its own. A scenario counts by the median of its rounds, and the header gives the highest. Past 0.75 of a core, the header calls the machine busy. Other work slows the app's frames, so a run on a quiet machine is never compared with a busy one. Run it again when the machine is quiet.
- "with uncommitted changes" means that the app, the fixture or this suite differed from the commit the report names.
- The comparison knows a scenario's script, not what the fixture serves it. A change to the fixture between two runs moves the numbers the way a change to the app does.

Commit the `.md` and the `.json` of a run worth keeping, such as the one before a performance change and the one after it.

## Writing a scenario

A scenario is a capture script in `scenarios/<name>.txt`. `packages/desktop/crates/pocket/src/capture/script.rs` has the grammar. The runner adds these lines of its own.

- `fixture <scenario>` names the fake pocketd's scenario. Every file needs one.
- `env VAR=value …` sets `FIXTURE_*` and `CAPTURE_*` knobs for the fixture and the app. The runner drops the ones left in your shell, so a scenario measures only what its file says.
- `devices <n>` serves `n` emulators for the Simulator.
- `expect #<id> …` fails the scenario unless an element with each id is on screen. `*` stands for any text. Put one before a measure, to prove that the screen is the one the scenario is about.
- `bench`, `bench-scroll #<id> <dx> <dy>` and `cpu <ms>` are the measures. A `bench-scroll` scrolls at the middle of the first element on screen with that id.

The first comment is the scenario's title. The comment right above a measure names it. Later runs compare by that name, so keep it once reports exist.

Each of a `bench-scroll`'s 300 frames scrolls by twice `<dx> <dy>`. A frame with nothing left to scroll is drawn all the same, and reads as a fast one. So the runner sends one more scroll after the frames, and fails the scenario if the screen stays as it was. Pick a step small enough that 601 of them fit.

To find ids, run a scenario under `drive.sh` and read a shot's `.layout.json`.

## Not measured

- **The in-app browser.** On Linux it exists only in a build with the `cef` feature. That build needs CMake, Ninja and a download of Chromium, and `drive.sh` does not make it. A scenario for it would start from `/fixture browser`, the fixture's 40 s demo page.
- **A terminal at work.** `terminal` times a frame of a terminal that stands still, and the default mode reuses a view that did not change. So that number is mostly the rest of the window, and `--refresh` gives the terminal's own drawing. Output streaming in and scrollback are not measured, since the fixture's terminal only echoes what is typed.
- **macOS.** The runner reads CPU through `ps` there and needs no `cage`, but nobody has run it on a Mac yet.
- **A release bundle.** The build measured is the `capture` one that `drive.sh` makes.

The runner's own tests run with `bun test benchmarks`.
