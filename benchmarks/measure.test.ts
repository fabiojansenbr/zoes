import { expect, test } from "bun:test";
import { type CpuTimes, busyCores, cpuBetween, median, otherCores, parseFrames, psTime, statTicks } from "./measure";

test("a bench line is read from among the app's other lines", () => {
  const logged = "link: connected\n[bench] frames=60 p50=1.23ms p90=1.29ms max=1.51ms\nsimulator: ready\n";
  expect(parseFrames("frame", logged)).toEqual({ frames: 60, p50: 1.23, p90: 1.29, max: 1.51 });
});

test("a scroll's line also counts its frames over 8.3 ms", () => {
  const logged = "[bench-scroll] frames=300 p50=1.50ms p90=1.64ms max=12.54ms over8.3=4\n";
  expect(parseFrames("scroll", logged)).toEqual({ frames: 300, p50: 1.5, p90: 1.64, max: 12.54, over: 4 });
});

test("a step that logged no result, another kind's, or two, measured nothing", () => {
  const frame = "[bench] frames=60 p50=1.23ms p90=1.29ms max=1.51ms\n";
  expect(() => parseFrames("frame", "link: connected\n")).toThrow("expected one [bench] line, the app logged 0");
  expect(() => parseFrames("scroll", frame)).toThrow("expected one [bench-scroll] line, the app logged 0");
  expect(() => parseFrames("frame", frame + frame)).toThrow("expected one [bench] line, the app logged 2");
});

test("a process's ticks are its user and system time, whatever its command holds", () => {
  expect(statTicks("4242 (pocket (dev) x) S 1 2 3 4 5 6 7 8 9 10 250 50 0 0 20 0 14 0 1000 2000 3000\n")).toBe(300);
});

test("ps's cputime reads as ms, with or without hours and days", () => {
  expect(psTime("0:01.23")).toBe(1230);
  expect(psTime("1:02:03")).toBe(3_723_000);
  expect(psTime("2-01:00:00")).toBe(176_400_000);
});

test("CPU between two samples is a percent of one core over the time between them, not the time asked for", () => {
  const before = { at: 1000, process: 200, main: 100, rssMb: 250.2 };
  expect(cpuBetween(5000, before, { at: 6250, process: 725, main: 362.5, rssMb: 270.6 })).toEqual({ ms: 5000, process: 10, main: 5, rssMb: 271 });
});

test("where the system can't tell the main thread apart, its CPU is left out", () => {
  const cpu = cpuBetween(1000, { at: 0, process: 0, rssMb: 100 }, { at: 1000, process: 250, rssMb: 100 });
  expect(cpu).toEqual({ ms: 1000, process: 25, rssMb: 100 });
});

const times = (busy: number, idle: number): CpuTimes => ({ user: busy, nice: 0, sys: 0, idle, irq: 0 });

test("the cores busy between two readings are each CPU's share of time not idle, added up", () => {
  expect(busyCores([times(0, 0), times(100, 900)], [times(1000, 0), times(350, 1650)])).toBe(1.25);
  expect(busyCores([times(5, 5)], [times(5, 5)])).toBe(0);
});

test("other programs' cores are what the CPUs did less the run's own CPU time, and never under none", () => {
  const before = { machine: [times(0, 0), times(0, 0)], own: 200 };
  const after = { machine: [times(1000, 0), times(500, 500)], own: 700 };
  expect(otherCores(1000, before, after)).toBe(1);
  expect(otherCores(1000, before, { ...after, own: 2200 })).toBe(0);
});

test("the median of an even count is the mean of its middle two", () => {
  expect(median([3, 1, 2])).toBe(2);
  expect(median([4, 1, 3, 2])).toBe(2.5);
});
