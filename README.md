# Zoes chat performance comparison

The measurements compare [upstream main](https://github.com/mingo023/zoes/commit/9174676b18eb06ea7081736dfb715aaa2c2119f4) (`v1`, `before`) with [the performance changes](https://github.com/fabiojansenbr/zoes/commit/bd86630f791ad67e997de9ba6e077c76c8d60ced) (`v2`, `after`). All conversations are synthetic.

## How to read the results

- [Summary](summary.csv) contains median per-run timings, the ratio of medians and the range of scenarios. Size is the number of preloaded items, number of chat views for the tabs test, or bytes of response text for the daemon. The `over_8_33` columns count individual samples across all runs, summed instead of averaged.
- [Chat results](results.log) contain the round, variant, scenario and requested history size. After STREAM, the fields are history items, final row count, event CPU p50/p95, drawing p50/p95, combined p50/p95 in nanoseconds and count above 8.33 ms. The stopwatch measures elapsed time on the main thread using Instant. FIRST measures the initial search in nanoseconds. HITS records the final count. TABS gives history items, open views and refresh p50/p95 in nanoseconds. The built-in scroll benchmark reports milliseconds per frame.
- [Scroll](wheels.log) measures four 300-frame blocks in alternating directions per run, with find closed. The first columns are round, version, history size and block. [Go results](go.out) contain Go benchmark output for five runs per variant. B/op is cumulative allocated bytes per completed draft, not peak process memory.
- Both builds used Linux x86_64, an Intel Core Ultra 9 275HX, release mode, CEF, Xvfb at 1680 x 1050 and standard view invalidation. They share the same temporary capture step and fixture. The fixture loads an entire test history before timing. Initial chat load, model generation, network latency, GPU presentation and compositor time are outside the measurement.
- Each scenario alternates builds for three rounds. The chat step discards 25 warmups and measures 200 updates, growing a single reply with additional paragraphs. The find test looks for `module` using the transcript search and checks the result count. It starts near the first match, so the separate alternating scroll test is preferable for judging scroll performance.
- TABS measures the refresh of all views following an update to one chat. The active chat has 1,200 preloaded items and each extra view starts with 80. The first invocation populates the views. Each size discards 30 warmups and samples 300 refreshes. This measures local processing rather than simultaneous model turns.
- Scenarios ran on distinct CPU sets in parallel on a shared host. Compare variants within each scenario. The machine also ran other builds and tests, so small differences can be noise.

## Reproduction

Use a Linux checkout containing both commits and its prepared Ghostty libraries. The harness needs Rust, Go, Bun, Python 3, Xvfb, taskset, Git and CEF. Adjust the CEF library path in [frame.sh](bench/frame.sh) and the CPU sets in the scripts for other systems. The benchmark writes to a temporary directory and prints its name.

```sh
bash bench/reproduce.sh /path/to/zoes
```

The [instrumentation](bench/capture.patch) and [fixture changes](bench/fixture.patch) are for measurement only and are kept out of the product branch. The `--check` argument after the checkout path prepares both source trees without building. The measured binaries were built in temporary trees with the same instrumentation.

## Screenshots

The chat uses the same fixture at 496 items and the same query. After streaming, the application window was resized from 1440 px to 920 px and then restored to 1440 px. The images include the full virtual screen. The clock and activity indicators may differ between captures.

| State | Main | Proposed |
| --- | --- | --- |
| Narrow | ![Main at 920 px](v1-narrow.png) | ![Proposed at 920 px](v2-narrow.png) |
| Restored | ![Main at 1440 px](v1-wide.png) | ![Proposed at 1440 px](v2-wide.png) |

## Follow-up at 1,200 items

The initial shared-host run showed a slower median at 1,200 items with Find closed. [Control](control.log) repeats the same update test and [repeat](repeat.log) repeats the alternating wheel test with fewer concurrent jobs. These runs are separate from the main summary. Use the per-block medians in repeat.log to compare scrolling. The exact amount of unrelated system load is uncontrolled.
