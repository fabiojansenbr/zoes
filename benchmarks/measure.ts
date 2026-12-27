/** One `bench` or `bench-scroll`: main-thread ms per frame, and for a scroll how many frames took over 8.3 ms. */
export type Frames = { frames: number; p50: number; p90: number; max: number; over?: number };

/** One `cpu`: percent of one core over `ms`, for the whole app and for its main thread where the system tells them apart. */
export type Cpu = { ms: number; process: number; main?: number; rssMb: number };

/** CPU time used so far, in ms, at `at` ms on the runner's clock. */
export type Sample = { at: number; process: number; main?: number; rssMb: number };

const FRAME = /^\[bench\] frames=(\d+) p50=([\d.]+)ms p90=([\d.]+)ms max=([\d.]+)ms$/gm;
const SCROLL = /^\[bench-scroll\] frames=(\d+) p50=([\d.]+)ms p90=([\d.]+)ms max=([\d.]+)ms over8\.3=(\d+)$/gm;

/**
 * What the app logged for one measuring line.
 *
 * @throws unless `logged` holds exactly one result of that kind: none means the step measured nothing.
 */
export function parseFrames(kind: "frame" | "scroll", logged: string): Frames {
  const found = [...logged.matchAll(kind === "frame" ? FRAME : SCROLL)];
  const [only] = found;
  if (found.length !== 1 || !only) throw new Error(`expected one ${kind === "frame" ? "[bench]" : "[bench-scroll]"} line, the app logged ${found.length}`);
  const [frames, p50, p90, max, over] = only.slice(1).map(Number);
  return { frames: frames!, p50: p50!, p90: p90!, max: max!, ...(over === undefined ? {} : { over }) };
}

/** User plus system time, in clock ticks, from a `/proc/<pid>/stat` line. Its command may hold spaces and brackets. */
export function statTicks(stat: string): number {
  const fields = stat.slice(stat.lastIndexOf(")") + 2).split(" ");
  return Number(fields[11]) + Number(fields[12]);
}

/** `ps -o cputime=` as ms: `[[days-]hours:]minutes:seconds[.hundredths]`. */
export function psTime(text: string): number {
  const [days, clock] = text.includes("-") ? (text.split("-") as [string, string]) : ["0", text];
  const seconds = clock.split(":").reduce((total, part) => total * 60 + Number(part), 0);
  return (Number(days) * 86400 + seconds) * 1000;
}

export function cpuBetween(ms: number, before: Sample, after: Sample): Cpu {
  const percent = (used: number) => round((used / (after.at - before.at)) * 100, 2);
  return {
    ms,
    process: percent(after.process - before.process),
    ...(before.main === undefined || after.main === undefined ? {} : { main: percent(after.main - before.main) }),
    rssMb: Math.round(after.rssMb),
  };
}

/** One CPU's times, as `os.cpus()` gives them. */
export type CpuTimes = { user: number; nice: number; sys: number; idle: number; irq: number };

/** How many cores were busy on average between two readings of every CPU's times. */
export function busyCores(before: CpuTimes[], after: CpuTimes[]): number {
  let busy = 0;
  let all = 0;
  after.forEach((now, i) => {
    const was = before[i]!;
    const worked = now.user - was.user + now.nice - was.nice + now.sys - was.sys + now.irq - was.irq;
    busy += worked;
    all += worked + now.idle - was.idle;
  });
  return all ? (busy / all) * after.length : 0;
}

/** What the CPUs have done so far: every CPU's times, and the ms of CPU time the run itself has used. */
export type Work = { machine: CpuTimes[]; own: number };

/** Cores that other programs kept busy over the `ms` between two readings. */
export function otherCores(ms: number, before: Work, after: Work): number {
  return Math.max(0, round(busyCores(before.machine, after.machine) - (after.own - before.own) / ms, 2));
}

export function median(values: number[]): number {
  const sorted = [...values].sort((a, b) => a - b);
  const mid = sorted.length >> 1;
  return sorted.length % 2 ? sorted[mid]! : (sorted[mid - 1]! + sorted[mid]!) / 2;
}

export function round(n: number, places: number): number {
  return Math.round(n * 10 ** places) / 10 ** places;
}
