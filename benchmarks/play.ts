import { closeSync, openSync, readFileSync } from "node:fs";
import { cpus } from "node:os";
import { join, resolve } from "node:path";
import { serveDevices } from "./device";
import { type Cpu, type Frames, type Sample, type Work, cpuBetween, otherCores, parseFrames, psTime, statTicks } from "./measure";
import { type Scenario, matches } from "./scenario";

export const linux = process.platform === "linux";
const helpers = resolve(import.meta.dir, "../.claude/skills/verify-zoes/scripts");
const tick = linux ? 1000 / Number(Bun.spawnSync(["getconf", "CLK_TCK"]).stdout.toString()) : 0;

export type Env = Record<string, string | undefined>;

function sample(pid: number): Sample {
  const at = performance.now();
  if (linux) {
    const ms = (stat: string) => statTicks(readFileSync(stat, "utf8")) * tick;
    const rss = /VmRSS:\s+(\d+)/.exec(readFileSync(`/proc/${pid}/status`, "utf8"));
    return { at, process: ms(`/proc/${pid}/stat`), main: ms(`/proc/${pid}/task/${pid}/stat`), rssMb: Number(rss?.[1]) / 1024 };
  }
  const [time = "", rss] = Bun.spawnSync(["ps", "-o", "cputime=,rss=", "-p", String(pid)]).stdout.toString().trim().split(/\s+/);
  return { at, process: psTime(time), rssMb: Number(rss) / 1024 };
}

/** What the CPUs have done so far, the app's and this runner's own share apart. */
function work(app: number): Work & { at: number } {
  const runner = process.cpuUsage();
  return { at: performance.now(), machine: cpus().map((c) => c.times), own: sample(app).process + (runner.user + runner.system) / 1000 };
}

type Answer = { ok: boolean; error?: string; layout?: string };

/** The app's answer to one line, or a throw when it refuses, stays silent for `patience` ms, or `gone` settles first. */
async function ctl(env: Env, out: string, line: string, patience: number, gone: Promise<number>): Promise<Answer> {
  const sent = Bun.spawn(["sh", join(helpers, "ctl.sh"), out, line], { env, stdout: "pipe", stderr: "pipe", timeout: patience });
  const said = await Promise.race([Promise.all([new Response(sent.stdout).text(), new Response(sent.stderr).text()]), gone]);
  if (typeof said === "number") {
    sent.kill();
    throw new Error(`the app or its fixture quit before \`${line}\``);
  }
  let answer: Answer | undefined;
  try {
    answer = JSON.parse(said[0].trim().split("\n").at(-1) ?? "");
  } catch {}
  if (!answer?.ok) throw new Error(`\`${line}\`: ${answer?.error ?? (said[1].trim() || `no answer in ${patience / 1000} s`)}`);
  return answer;
}

/** Waits for `ended`, `ms` at most. A timer left to run would keep the runner alive after its last round. */
async function waitFor(ended: Promise<unknown>, ms: number): Promise<void> {
  let timer: Timer | undefined;
  await Promise.race([ended, new Promise((resolve) => (timer = setTimeout(resolve, ms)))]);
  clearTimeout(timer);
}

type Element = { id: string; x: number; y: number; w: number; h: number };

/**
 * One round of a scenario, on a fixture and an app of its own started with `env`. What they wrote stays in `out` and
 * `out.log` for the caller to delete, and `out/desktop.log` is there only if the app was started. `others` is the cores
 * that other programs kept busy while the app was up.
 */
export async function play(scenario: Scenario, out: string, env: Env): Promise<{ measures: Map<string, Frames | Cpu>; window: string; others: number }> {
  const devices = scenario.devices ? serveDevices(scenario.devices) : undefined;
  const log = openSync(`${out}.log`, "w");
  const drive = Bun.spawn([...(linux ? ["cage", "--"] : []), "sh", join(helpers, "drive.sh"), "--serve", scenario.fixture, out], {
    env: { ...env, ...scenario.env, ...(devices ? { FIXTURE_SIM_URL: devices.page } : {}) },
    stdout: log,
    stderr: log,
  });
  const say = (line: string, patience = 300_000) => ctl(env, out, line, patience, drive.exited);
  const screen = async () => readFileSync((await say("shot seen")).layout!, "utf8");
  const element = async (pattern: string) => {
    const found = (JSON.parse(await screen()) as Element[]).find((e) => matches(pattern, e.id));
    if (!found) throw new Error(`nothing on screen has the id #${pattern}`);
    return found;
  };
  const logged = join(out, "desktop.log");
  const frames = async (kind: "frame" | "scroll", line: string) => {
    const before = readFileSync(logged, "utf8").length;
    await say(line);
    return parseFrames(kind, readFileSync(logged, "utf8").slice(before));
  };
  const measures = new Map<string, Frames | Cpu>();
  try {
    // ctl.sh answers once the app is up. Before that there is no desktop.log and no app pid for a first measure to read.
    await say("wait 0").catch(() => {
      throw new Error("the fixture or the app did not start");
    });
    const app = Number(readFileSync(join(out, "run.pid"), "utf8").trim().split(" ").at(-1));
    const began = work(app);
    for (const step of scenario.steps) {
      if (step.kind === "run") {
        await say(step.line);
      } else if (step.kind === "expect") {
        for (const id of step.ids) await element(id);
      } else if (step.kind === "frame") {
        measures.set(step.name, await frames("frame", "bench"));
      } else if (step.kind === "cpu") {
        const before = sample(app);
        await say(`wait ${step.ms}`, step.ms + 60_000);
        measures.set(step.name, cpuBetween(step.ms, before, sample(app)));
      } else {
        // The id's place, not the id: what it names may have scrolled away by the step after the frames.
        const { x, y, w, h } = await element(step.id);
        const at = `${x + w / 2} ${y + h / 2}`;
        measures.set(step.name, await frames("scroll", `bench-scroll ${at} ${step.by}`));
        // A frame that scrolls nothing is drawn all the same, and reads as a fast one: one more step must still move.
        const after = await screen();
        await say(`scroll ${at} ${step.by}`);
        if ((await screen()) === after) throw new Error(`\`bench-scroll #${step.id} ${step.by}\` had no room left to scroll when its frames were up`);
      }
    }
    for (const stream of devices?.played() ?? []) {
      if (!stream.acks) throw new Error(`the app never played ${stream.id}`);
      if (stream.rekeys) throw new Error(`the app could not decode ${stream.id}: it asked for a key frame ${stream.rekeys} times`);
    }
    const ended = work(app);
    const root = await element("root");
    // The app may be gone before its answer to `quit` is written, and drive.sh may end before that answer is read.
    await say("quit").catch(() => {});
    await waitFor(drive.exited, 60_000);
    return { measures, window: `${root.w}x${root.h}`, others: otherCores(ended.at - began.at, began, ended) };
  } finally {
    devices?.stop();
    // After a failure the app and the fixture are still up; with them gone drive.sh ends by itself.
    Bun.spawnSync(["sh", join(helpers, "cleanup.sh"), out], { env });
    await waitFor(drive.exited, 10_000);
    drive.kill();
    closeSync(log);
  }
}
