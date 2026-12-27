import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { clipOf, serveDevices } from "./device";

const START = [0, 0, 0, 1];
const key = (frame: Uint8Array) => frame[0] === 1;
const seq = (frame: Uint8Array) => new DataView(frame.buffer, frame.byteOffset).getUint32(1);

test("the clip is 120 pictures behind one key frame, each framed as the stream sends it", () => {
  const { config, frames } = clipOf(readFileSync(join(import.meta.dir, "clip.h264")));
  expect(frames.length).toBe(120);
  expect(frames.map(key).indexOf(true)).toBe(0);
  expect(frames.filter(key).length).toBe(1);
  for (const frame of frames) expect(new DataView(frame.buffer).getUint32(5)).toBe(frame.length - 9);
  expect(config[0]).toBe(1);
  expect(config[5]).toBe(0xe1);
});

test("a stream's parameter sets go into its configuration, not its frames", () => {
  const sps = [0x67, 0x42, 0xc0, 0x1f, 0xaa];
  const pps = [0x68, 0xce, 0x3c, 0x80];
  const { config, frames } = clipOf(Uint8Array.from([...START, ...sps, ...START, ...pps, 0, 0, 1, 0x65, 9, 9, ...START, 0x41, 7]));
  expect([...config]).toEqual([1, 0x42, 0xc0, 0x1f, 0xff, 0xe1, 0, 5, ...sps, 1, 0, 4, ...pps]);
  expect(frames.map((f) => [...f])).toEqual([
    [1, 0, 0, 0, 0, 0, 0, 0, 3, 0x65, 9, 9],
    [0, 0, 0, 0, 0, 0, 0, 0, 2, 0x41, 7],
  ]);
});

test("a clip with no parameter sets, or that opens on another frame, is refused", () => {
  const refused = "the clip needs an SPS, a PPS and a key frame first";
  expect(() => clipOf(Uint8Array.from([...START, 0x65, 9]))).toThrow(refused);
  expect(() => clipOf(Uint8Array.from([...START, 0x67, 1, 2, 3, ...START, 0x68, 1, ...START, 0x41, 7]))).toThrow(refused);
});

test("the devices listed are running emulators, and the connection closes after the answer", async () => {
  const served = serveDevices(2);
  try {
    const answer = await fetch(`${served.page}api/devices`);
    expect(answer.headers.get("connection")).toBe("close");
    const { devices } = (await answer.json()) as { devices: { id: string; booted: boolean }[] };
    expect(devices.map((d) => [d.id, d.booted])).toEqual([
      ["bench-1", true],
      ["bench-2", true],
    ]);
    expect((await fetch(`${served.page}api/devices/bench-3/stream`)).status).toBe(404);
  } finally {
    served.stop();
  }
});

test("a stream opens with the device and its configuration, then plays from the key frame and counts what the app sends back", async () => {
  const served = serveDevices(2);
  const socket = new WebSocket(`${served.page.replace("http", "ws")}api/devices/bench-2/stream`);
  socket.binaryType = "arraybuffer";
  try {
    const texts: { type: string }[] = [];
    const frames: Uint8Array[] = [];
    const got = (count: number) =>
      new Promise<void>((done) => {
        socket.onmessage = ({ data }) => {
          if (typeof data === "string") texts.push(JSON.parse(data));
          else frames.push(new Uint8Array(data));
          if (frames.length >= count) done();
        };
      });
    await got(3);
    expect(texts.map((t) => t.type)).toEqual(["device", "config"]);
    expect(frames.slice(0, 3).map(key)).toEqual([true, false, false]);
    expect(frames.slice(0, 3).map(seq)).toEqual([0, 1, 2]);

    socket.send(JSON.stringify({ type: "ack", seq: 2, backlog: 0 }));
    socket.send(JSON.stringify({ type: "keyframe" }));
    const before = frames.length;
    await got(before + 30);
    const again = frames.slice(before).find(key);
    expect(again).toBeDefined();
    expect(seq(again!)).toBeGreaterThan(2);
    expect(served.played()).toEqual([
      { id: "bench-1", acks: 0, rekeys: 0 },
      { id: "bench-2", acks: 1, rekeys: 1 },
    ]);
  } finally {
    socket.close();
    served.stop();
  }
});
