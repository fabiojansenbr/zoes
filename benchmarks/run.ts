import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { cpus, homedir, totalmem } from "node:os";
import { basename, dirname, join, resolve } from "node:path";
import { type Cpu, type Frames, median, round } from "./measure";
import { type Env, linux, play } from "./play";
import { type Failure, type Report, type Result, medianOfRounds, previousOf, render } from "./report";
import { parseScenario } from "./scenario";

const here = import.meta.dir;
const repo = resolve(here, "..");
const reports = join(here, "reports");

function die(message: string): never {
  console.error(message);
  process.exit(2);
}

const usage = "usage: benchmarks/run.sh [--rounds <n>] [--refresh] [<scenario> …]";
let rounds = 3;
let refresh = false;
const only: string[] = [];
const args = process.argv.slice(2);
for (let i = 0; i < args.length; i++) {
  const arg = args[i]!;
  if (arg === "--rounds") rounds = Number(args[++i]);
  else if (arg === "--refresh") refresh = true;
  else if (arg.startsWith("-")) die(usage);
  else only.push(basename(arg, ".txt"));
}
if (!Number.isInteger(rounds) || rounds < 1) die(usage);

const all = readdirSync(join(here, "scenarios"))
  .filter((file) => file.endsWith(".txt"))
  .sort()
  .map((file) => parseScenario(basename(file, ".txt"), readFileSync(join(here, "scenarios", file), "utf8")));
const unknown = only.filter((name) => !all.some((s) => s.name === name));
if (unknown.length) die(`no scenario ${unknown.join(", ")}; there are: ${all.map((s) => s.name).join(", ")}`);
const chosen = only.length ? all.filter((s) => only.includes(s.name)) : all;

// The default is not /tmp, often a small tmpfs, and is short: a unix socket's path holds 108 bytes, and the fixture's
// sits a few folders under this.
const scratch = process.env.TMPDIR ?? join(homedir(), ".cache", "zoes-bench");
const runs = join(scratch, `bench-${process.pid}`);
mkdirSync(runs, { recursive: true });
const env: Env = { ...process.env, TMPDIR: scratch, PATH: `${dirname(process.execPath)}:${process.env.PATH}` };
// Inside a Zoes terminal these point at the user's live pocketd.
for (const name of ["POCKETD_SOCK", "POCKETD_PTY", "POCKETD_PARENT"]) delete env[name];
// A fixture or capture knob left in the shell would change what every scenario measures, and no report would say so.
for (const name of Object.keys(env)) if (/^(FIXTURE|CAPTURE)_/.test(name)) delete env[name];
if (!refresh) env.CAPTURE_CACHED = "1";
if (linux) {
  if (!Bun.which("cage")) die("a Linux run draws the app in cage, a headless compositor: install cage first");
  // The compositor is the run's own, out of reach of the desktop it was started from.
  for (const name of ["WAYLAND_DISPLAY", "DISPLAY", "DBUS_SESSION_BUS_ADDRESS"]) delete env[name];
  const runtime = join(scratch, "runtime");
  mkdirSync(runtime, { recursive: true, mode: 0o700 });
  Object.assign(env, { XDG_RUNTIME_DIR: runtime, WLR_BACKENDS: "headless", WLR_LIBINPUT_NO_DEVICES: "1" });
}

console.log("Building pocket-desktop with --features capture");
// drive.sh builds too, but silently and inside ctl.sh's five-minute wait for the app. So build first, where it shows,
// as drive.sh does: on half the cores, behind the lock that every session's drive.sh takes.
const lock = [...(Bun.which("lockf") ? ["lockf", "-k"] : ["flock"]), join(process.env.TMPDIR ?? "/tmp", "verify-zoes-build.lock")];
const build = ["cargo", "build", "--release", "-j", String(cpus().length >> 1), "-p", "pocket", "--features", "capture", "--manifest-path", join(repo, "packages/desktop/Cargo.toml")];
if (Bun.spawnSync([...lock, ...build], { env, stdout: "inherit", stderr: "inherit" }).exitCode !== 0) die("the build failed");
const app = join(repo, "packages/desktop/target/release/pocket-desktop");
const git = (...args: string[]) => Bun.spawnSync(["git", "-C", repo, ...args]).stdout.toString().trim();
// drive.sh builds the app and starts the fixture from its source before every round. So the report names the code as
// it is right after this build, and a run in which either changes later is not saved.
const commit = git("rev-parse", "--short=8", "HEAD");
const dirty = git("status", "--porcelain", "--", "packages/desktop", ".ui-review/fixture", "benchmarks", ":(exclude)benchmarks/reports") !== "";
const code = () => `${statSync(app).mtimeMs} ${git("hash-object", "--", ...git("ls-files", "--", ".ui-review/fixture").split("\n"))}`;
const codeAtStart = code();

const at = new Date().toISOString();
const taken = new Map<string, (Frames | Cpu)[]>();
const others = new Map<string, number[]>();
const failed: Failure[] = [];
let window = "";
for (let n = 1; n <= rounds; n++) {
  for (const scenario of chosen) {
    if (failed.some((f) => f.scenario === scenario.name)) continue;
    const out = join(runs, `${scenario.name}-${n}`);
    const began = performance.now();
    process.stdout.write(`${scenario.name} (${n}/${rounds}) `);
    const clear = () => {
      rmSync(out, { recursive: true, force: true });
      rmSync(`${out}.log`, { force: true });
    };
    try {
      // The fixture listens on a port it picks at random, and now and then another program holds it. The app is then
      // never started, and the round gets one more go.
      const played = await play(scenario, out, env).catch((e) => {
        if (existsSync(join(out, "desktop.log"))) throw e;
        process.stdout.write(`failed (${e.message}), once more `);
        clear();
        return play(scenario, out, env);
      });
      window = played.window;
      others.set(scenario.name, [...(others.get(scenario.name) ?? []), played.others]);
      for (const [measure, value] of played.measures) {
        const key = `${scenario.name}/${measure}`;
        taken.set(key, [...(taken.get(key) ?? []), value]);
      }
      clear();
      console.log(`${Math.round((performance.now() - began) / 1000)} s`);
    } catch (e) {
      const error = e instanceof Error ? e.message : String(e);
      failed.push({ scenario: scenario.name, error });
      console.log(`failed: ${error}`);
    }
  }
}

const passed = chosen.filter((s) => !failed.some((f) => f.scenario === s.name));
const report: Report = {
  version: 1,
  at,
  commit,
  dirty,
  mode: refresh ? "refresh" : "cached",
  rounds,
  // Other work beside one round of a scenario leaves its median alone, so each scenario counts by its middle round.
  others: round(Math.max(0, ...passed.map((s) => median(others.get(s.name)!))), 2),
  machine: { os: process.platform, arch: process.arch, cpu: cpus()[0]!.model.trim(), threads: cpus().length, memoryGb: Math.round(totalmem() / 2 ** 30), window },
  results: passed.flatMap((s) =>
    s.steps.flatMap((step) =>
      step.kind === "run" || step.kind === "expect"
        ? []
        : [{ scenario: s.name, title: s.title, hash: s.hash, measure: step.name, kind: step.kind, ...medianOfRounds(taken.get(`${s.name}/${step.name}`)!) } as Result],
    ),
  ),
};
const earlier = existsSync(reports)
  ? readdirSync(reports)
      .filter((file) => file.endsWith(".json"))
      .map((file) => JSON.parse(readFileSync(join(reports, file), "utf8")) as Report)
  : [];
const text = render(report, previousOf(report, earlier), failed);
console.log(`\n${text}`);
if (failed.length) {
  console.error(`Not saved: ${failed.map((f) => f.scenario).join(", ")} failed. What each left is in ${runs}`);
  process.exit(1);
}
rmSync(runs, { recursive: true, force: true });
if (code() !== codeAtStart) {
  console.error("Not saved: the app or the fixture changed during the run, so its rounds did not all measure the same code.");
  process.exit(1);
}
if (only.length) {
  console.error("Not saved: a report holds the whole suite, and this ran part of it.");
} else {
  const stem = join(reports, `${at.slice(0, 19).replace(/:/g, "")}Z-${report.commit}`);
  mkdirSync(reports, { recursive: true });
  writeFileSync(`${stem}.json`, `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(`${stem}.md`, text);
  console.error(`Saved ${stem}.md and .json`);
}
