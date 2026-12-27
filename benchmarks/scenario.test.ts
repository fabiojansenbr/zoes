import { expect, test } from "bun:test";
import { matches, parseScenario } from "./scenario";

const refusal = (text: string) => {
  try {
    parseScenario("x", text);
  } catch (e) {
    return (e as Error).message;
  }
  return "accepted";
};

test("a scenario's lines become its fixture, its environment and its steps", () => {
  const scenario = parseScenario(
    "chat",
    `# A long chat
fixture chat
env FIXTURE_CHAT=long-markdown CAPTURE_FEED=3
devices 2
chat
wait 2000
expect #table-* #pane:0

# at its end
bench

# scrolling back
bench-scroll #pane:0 0 8
bench-scroll #file:changes:* 0 -6.5

# left alone
cpu 3000
`,
  );
  expect(scenario).toMatchObject({ name: "chat", title: "A long chat", fixture: "chat", env: { FIXTURE_CHAT: "long-markdown", CAPTURE_FEED: "3" }, devices: 2 });
  expect(scenario.steps).toEqual([
    { kind: "run", line: "chat" },
    { kind: "run", line: "wait 2000" },
    { kind: "expect", ids: ["table-*", "pane:0"] },
    { kind: "frame", name: "at its end" },
    { kind: "scroll", id: "pane:0", by: "0 8", name: "scrolling back" },
    { kind: "scroll", id: "file:changes:*", by: "0 -6.5", name: "scroll" },
    { kind: "cpu", ms: 3000, name: "left alone" },
  ]);
});

test("a measure is named by the comment right above it, and by its kind without one", () => {
  const { steps, title } = parseScenario("x", "fixture chat\n# far above\n\nbench\n# right above\ncpu 1000");
  expect(steps).toEqual([
    { kind: "frame", name: "frame" },
    { kind: "cpu", ms: 1000, name: "right above" },
  ]);
  expect(title).toBe("far above");
});

test("a scenario with no comment is titled by its name", () => {
  expect(parseScenario("idle", "fixture sessions\nbench").title).toBe("idle");
});

test("a scenario's hash follows its text", () => {
  const hash = (text: string) => parseScenario("x", text).hash;
  expect(hash("fixture chat\nbench")).toBe(hash("fixture chat\nbench"));
  expect(hash("fixture chat\nbench")).not.toBe(hash("fixture chat\nwait 1\nbench"));
  expect(hash("fixture chat\nbench")).toMatch(/^[0-9a-f]{12}$/);
});

test("a line the runner can't run is refused with its file and line", () => {
  expect(refusal("fixture chat\nbench 5")).toBe("x.txt:2: `bench` takes nothing");
  expect(refusal("fixture chat\nbench\nquit")).toBe("x.txt:3: the runner quits the app itself");
  expect(refusal("fixture chat\nbench\nbench")).toBe('x.txt:3: a second measure named "frame": name each in a comment right above it');
  expect(refusal("fixture\nbench")).toBe("x.txt:1: expected `fixture <scenario>`");
  expect(refusal("fixture chat\nenv CHAT\nbench")).toBe("x.txt:2: env takes VAR=value words, not CHAT");
  expect(refusal("fixture chat\nexpect pane\nbench")).toBe("x.txt:2: expected `expect #<id> …`");
  for (const cpu of ["cpu", "cpu 0", "cpu 1.5", "cpu 1000 2000", "cpu soon"]) expect(refusal(`fixture chat\n${cpu}`)).toBe("x.txt:2: expected `cpu <a whole number above 0>`");
  expect(refusal("fixture chat\ndevices -1\nbench")).toBe("x.txt:2: expected `devices <a whole number above 0>`");
  for (const scroll of ["bench-scroll", "bench-scroll #pane 40", "bench-scroll 640 300 0 40", "bench-scroll pane 0 40", "bench-scroll #pane 0 down", "bench-scroll #a #b 0 40"]) {
    expect(refusal(`fixture chat\n${scroll}`)).toBe("x.txt:2: expected `bench-scroll #<id> <dx> <dy>`");
  }
});

test("a scenario with no fixture or nothing to measure is refused", () => {
  expect(refusal("chat\nbench")).toBe("x.txt: no `fixture <scenario>` line");
  expect(refusal("fixture chat\nchat")).toBe("x.txt: measures nothing; add `bench`, `bench-scroll` or `cpu`");
});

test("a star in an id pattern stands for any text, and nothing else is special", () => {
  expect(matches("perf-1200-*", "perf-1200-148-u")).toBe(true);
  expect(matches("perf-1200-*", "copy-perf-1200-148-u")).toBe(false);
  expect(matches("file:changes:*/f1.ts", "file:changes:src/gen/m0/f1.ts")).toBe(true);
  expect(matches("pane:0", "pane:01")).toBe(false);
  expect(matches("u1#0.5", "u1#0x5")).toBe(false);
  expect(matches("divider:[]:1", "divider:[]:1")).toBe(true);
});
