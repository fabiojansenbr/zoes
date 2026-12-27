import { type Cpu, type Frames, median, round } from "./measure";

/** What a run's numbers depend on besides the code; hostnames, users and paths stay out, since reports are committed. */
export type Machine = { os: string; arch: string; cpu: string; threads: number; memoryGb: number; window: string };

export type Result = { scenario: string; title: string; hash: string; measure: string } & (({ kind: "frame" | "scroll" } & Frames) | ({ kind: "cpu" } & Cpu));

export type Report = {
  version: 1;
  /** When measuring began, ISO 8601 in UTC. */
  at: string;
  commit: string;
  /** Whether the app, the fixture or the suite had uncommitted changes. */
  dirty: boolean;
  /** `cached` draws a frame as a user gets one; `refresh` draws every view again. */
  mode: "cached" | "refresh";
  rounds: number;
  /** Cores that other programs kept busy while a scenario's app was up: each scenario's median over its rounds, and of those the highest. */
  others: number;
  machine: Machine;
  results: Result[];
};

export type Failure = { scenario: string; error: string };

/** Under this, a difference between two runs on one machine is noise: percent of a frame's p50, points of CPU. */
export const NOISE = { frames: 7, cpu: 1 };

export type Change = { by: number; unit: "%" | "pt"; verdict: "noise" | "worse" | "better" };

/** Cores of other work past which a scenario's numbers are not worth comparing: beside a full core, frames drew 10% slower and more. */
const BUSY = 0.75;

export function busy(report: Report): boolean {
  return report.others > BUSY;
}

export function medianOfRounds<T extends Frames | Cpu>(rounds: T[]): T {
  const keys = Object.keys(rounds[0]!) as (keyof T)[];
  return Object.fromEntries(keys.map((key) => [key, round(median(rounds.map((r) => r[key] as number)), 2)])) as T;
}

function machineKey(m: Machine): string {
  return [m.os, m.arch, m.cpu, m.threads, m.window].join(" | ");
}

/** A quiet run is never compared with a busy one, whose slow numbers would make it read as faster. */
export function previousOf(report: Report, others: Report[]): Report | undefined {
  const quiet = (o: Report) => busy(report) || !busy(o);
  const comparable = others.filter((o) => o.at < report.at && o.mode === report.mode && machineKey(o.machine) === machineKey(report.machine) && quiet(o));
  return comparable.sort((a, b) => a.at.localeCompare(b.at)).at(-1);
}

/** How `now` moved since `before` measured the same thing with the same script; nothing when it didn't. */
export function changeOf(now: Result, before: Report | undefined): Change | undefined {
  const was = before?.results.find((r) => r.scenario === now.scenario && r.measure === now.measure && r.hash === now.hash);
  if (!was) return undefined;
  let by: number, unit: Change["unit"], noise: number;
  if (now.kind === "cpu") {
    if (was.kind !== "cpu") return undefined;
    [by, unit, noise] = [now.process - was.process, "pt", NOISE.cpu];
  } else {
    if (was.kind === "cpu" || !was.p50) return undefined;
    [by, unit, noise] = [((now.p50 - was.p50) / was.p50) * 100, "%", NOISE.frames];
  }
  return { by: round(by, 1), unit, verdict: Math.abs(by) < noise ? "noise" : by > 0 ? "worse" : "better" };
}

const when = (at: string) => `${at.slice(0, 16).replace("T", " ")} UTC`;

function moved(change: Change | undefined, worse: string, better: string): string {
  if (!change) return "new";
  const by = `${change.by > 0 ? "+" : ""}${change.by.toFixed(1)}${change.unit === "%" ? "%" : " pt"}`;
  return change.verdict === "noise" ? `${by} (noise)` : change.verdict === "worse" ? `**${by}, ${worse}**` : `${by}, ${better}`;
}

function table(head: string[], rows: string[][]): string[] {
  const line = (cells: string[]) => `| ${cells.join(" | ")} |`;
  return [line(head), line(head.map(() => "---")), ...rows.map(line), ""];
}

export function render(report: Report, before: Report | undefined, failed: Failure[] = []): string {
  const { machine: m } = report;
  let shown = "";
  const titleOnFirstRow = (r: Result) => (r.scenario === shown ? "" : ((shown = r.scenario), r.title));
  const frames = report.results.flatMap((r) =>
    r.kind === "cpu"
      ? []
      : [[titleOnFirstRow(r), r.measure, r.p50.toFixed(2), r.p90.toFixed(2), r.max.toFixed(2), r.over === undefined ? "" : `${r.over} of ${r.frames}`, moved(changeOf(r, before), "slower", "faster")]],
  );
  shown = "";
  const live = report.results.flatMap((r) =>
    r.kind === "cpu"
      ? [[titleOnFirstRow(r), r.measure, `${r.ms / 1000} s`, `${r.process.toFixed(1)}%`, r.main === undefined ? "" : `${r.main.toFixed(1)}%`, `${r.rssMb} MB`, moved(changeOf(r, before), "more", "less")]]
      : [],
  );
  const mode = report.mode === "cached" ? "frames as a user gets them, with views that did not change reused" : "every view drawn again each frame (`--refresh`)";
  return [
    `# Zoes benchmarks, ${when(report.at)}`,
    "",
    `- Commit: \`${report.commit}\`${report.dirty ? ", with uncommitted changes" : ""}`,
    `- Machine: ${m.os} ${m.arch}, ${m.cpu}, ${m.threads} threads, ${m.memoryGb} GB, a ${m.window} window`,
    `- Run: median of ${report.rounds} ${report.rounds === 1 ? "round" : "rounds"}; ${mode}; at most ${report.others.toFixed(2)} cores of other work beside a scenario${busy(report) ? ", **a busy machine: not a run to compare with**" : ""}`,
    `- Compared with: ${before ? `${when(before.at)} at \`${before.commit}\`` : "nothing, no earlier run on this machine in this mode to compare with"}`,
    "",
    ...(frames.length
      ? [
          "## Frames",
          "",
          `Main-thread ms to draw one frame; lower is better. 8.3 ms is a frame at 120 Hz. A p50 within ${NOISE.frames}% of the last run's is noise.`,
          "",
          ...table(["Scenario", "Measure", "p50", "p90", "max", "Over 8.3 ms", "Since last run"], frames),
        ]
      : []),
    ...(live.length
      ? [
          "## Live",
          "",
          `Percent of one core while the app runs by itself; lower is better. Within ${NOISE.cpu} point of the last run is noise.`,
          "",
          ...table(["Scenario", "Measure", "Over", "App", "Main thread", "Memory", "Since last run"], live),
        ]
      : []),
    ...(failed.length ? ["## Failed", "", ...failed.map((f) => `- \`${f.scenario}\`: ${f.error}`), ""] : []),
  ].join("\n");
}
