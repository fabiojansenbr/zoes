import { createHash } from "node:crypto";

export type Step =
  | { kind: "run"; line: string }
  | { kind: "expect"; ids: string[] }
  | { kind: "frame"; name: string }
  /** `by` is `<dx> <dy>`: what each of the 300 frames scrolls by, twice. */
  | { kind: "scroll"; id: string; by: string; name: string }
  | { kind: "cpu"; ms: number; name: string };

export type Scenario = {
  name: string;
  title: string;
  /** Of the file's text: a measure is compared only with one the same script made. */
  hash: string;
  fixture: string;
  env: Record<string, string>;
  devices: number;
  steps: Step[];
};

/**
 * A scenario file: a capture script (`crates/pocket/src/capture/script.rs`) with the runner's own lines among it.
 * The first comment is its title, and the comment right above a measuring line names that measure.
 *
 * @throws on a line the runner can't run, naming the file and line.
 */
export function parseScenario(name: string, text: string): Scenario {
  const scenario: Scenario = { name, title: "", hash: createHash("sha256").update(text).digest("hex").slice(0, 12), fixture: "", env: {}, devices: 0, steps: [] };
  const names = new Set<string>();
  let above: string | undefined;
  text.split("\n").forEach((raw, i) => {
    const fail = (why: string): never => {
      throw new Error(`${name}.txt:${i + 1}: ${why}`);
    };
    const line = raw.trim();
    const label = above;
    above = undefined;
    if (line.startsWith("#")) {
      above = line.slice(1).trim();
      scenario.title ||= above;
      return;
    }
    if (!line) return;
    const [word = "", ...rest] = line.split(/\s+/);
    const count = () => {
      const n = Number(rest[0]);
      return rest.length === 1 && Number.isInteger(n) && n > 0 ? n : fail(`expected \`${word} <a whole number above 0>\``);
    };
    const named = (kind: "frame" | "scroll" | "cpu") => {
      const name = label || kind;
      if (names.has(name)) fail(`a second measure named "${name}": name each in a comment right above it`);
      names.add(name);
      return name;
    };
    switch (word) {
      case "fixture":
        if (rest.length !== 1) fail("expected `fixture <scenario>`");
        scenario.fixture = rest[0]!;
        break;
      case "env":
        for (const pair of rest) {
          const at = pair.indexOf("=");
          if (!/^[A-Za-z_][A-Za-z0-9_]*=/.test(pair)) fail(`env takes VAR=value words, not ${pair}`);
          scenario.env[pair.slice(0, at)] = pair.slice(at + 1);
        }
        break;
      case "devices":
        scenario.devices = count();
        break;
      case "expect":
        if (!rest.length || rest.some((id) => !/^#./.test(id))) fail("expected `expect #<id> …`");
        scenario.steps.push({ kind: "expect", ids: rest.map((id) => id.slice(1)) });
        break;
      case "cpu":
        scenario.steps.push({ kind: "cpu", ms: count(), name: named("cpu") });
        break;
      case "bench":
        if (rest.length) fail("`bench` takes nothing");
        scenario.steps.push({ kind: "frame", name: named("frame") });
        break;
      case "bench-scroll":
        if (rest.length !== 3 || !/^#./.test(rest[0]!) || rest.slice(1).some((n) => !Number.isFinite(Number(n)))) fail("expected `bench-scroll #<id> <dx> <dy>`");
        scenario.steps.push({ kind: "scroll", id: rest[0]!.slice(1), by: rest.slice(1).join(" "), name: named("scroll") });
        break;
      case "quit":
        fail("the runner quits the app itself");
        break;
      default:
        scenario.steps.push({ kind: "run", line });
    }
  });
  if (!scenario.fixture) throw new Error(`${name}.txt: no \`fixture <scenario>\` line`);
  if (!names.size) throw new Error(`${name}.txt: measures nothing; add \`bench\`, \`bench-scroll\` or \`cpu\``);
  scenario.title ||= name;
  return scenario;
}

/** Whether `id` is one `pattern` names, where `*` stands for any text, as in a capture script's `#<id>`. */
export function matches(pattern: string, id: string): boolean {
  const literal = (part: string) => part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return new RegExp(`^${pattern.split("*").map(literal).join(".*")}$`).test(id);
}
