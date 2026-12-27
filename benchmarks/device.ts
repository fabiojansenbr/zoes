// A stand-in for zoes-device, as far as the Simulator's canvas asks of it (`crates/device`). The clip is 2 s of ffmpeg's
// test pattern, 480x1040 at 60 frames a second, one key frame and one slice a frame:
//   ffmpeg -f lavfi -i testsrc2=size=480x1040:rate=60 -t 2 -c:v libx264 -profile:v baseline -pix_fmt yuv420p -g 120 \
//     -keyint_min 120 -sc_threshold 0 -bf 0 -x264-params slices=1:aud=0:repeat-headers=1 -b:v 1000k -maxrate 1000k \
//     -bufsize 2000k -f h264 clip.h264

import { readFileSync } from "node:fs";
import { join } from "node:path";

const FPS = 60;
const SCREEN = { width: 480, height: 1040 };

export type Clip = {
  /** The decoder configuration record (avcC) its parameter sets make. */
  config: Uint8Array;
  /** Each picture as a stream frame: `[flags][seq u32 BE][length u32 BE][NAL unit]`, its `seq` still 0. */
  frames: Uint8Array[];
};

/** @throws when `annexb` has no SPS, no PPS, or doesn't open on a key frame. */
export function clipOf(annexb: Uint8Array): Clip {
  const starts: number[] = [];
  for (let i = 0; i + 2 < annexb.length; i++) {
    if (annexb[i] === 0 && annexb[i + 1] === 0 && annexb[i + 2] === 1) starts.push((i += 2) + 1);
  }
  let sps: Uint8Array | undefined, pps: Uint8Array | undefined;
  const frames: Uint8Array[] = [];
  starts.forEach((from, n) => {
    let to = n + 1 < starts.length ? starts[n + 1]! - 3 : annexb.length;
    // A NAL unit never ends in a zero byte: one before the next start code is that code's own.
    while (to > from && annexb[to - 1] === 0) to--;
    const nal = annexb.subarray(from, to);
    const type = nal[0]! & 0x1f;
    if (type === 7) sps = nal;
    else if (type === 8) pps = nal;
    else if (type === 1 || type === 5) {
      const frame = new Uint8Array(9 + nal.length);
      frame[0] = type === 5 ? 1 : 0;
      new DataView(frame.buffer).setUint32(5, nal.length);
      frame.set(nal, 9);
      frames.push(frame);
    }
  });
  if (!sps || !pps || frames[0]?.[0] !== 1) throw new Error("the clip needs an SPS, a PPS and a key frame first");
  const config = Uint8Array.from([1, sps[1]!, sps[2]!, sps[3]!, 0xff, 0xe1, sps.length >> 8, sps.length & 0xff, ...sps, 1, pps.length >> 8, pps.length & 0xff, ...pps]);
  return { config, frames };
}

type Playing = { device: number; timer?: Timer; at: number; seq: number };

/** What the app did with one device's stream: the acknowledgements it sent, and the times it asked for a key frame because it could not decode what came. */
export type Played = { id: string; acks: number; rekeys: number };

/** Serves `count` running emulators on a loopback port until stopped; `page` is what pocketd would answer `sim.open` with. */
export function serveDevices(count: number): { page: string; played: () => Played[]; stop: () => void } {
  const clip = clipOf(readFileSync(join(import.meta.dir, "clip.h264")));
  const devices = Array.from({ length: count }, (_, i) => ({ id: `bench-${i + 1}`, name: `Pixel ${i + 1}`, platform: "android", os: "15", booted: true, kind: "emulator" }));
  const played: Played[] = devices.map((d) => ({ id: d.id, acks: 0, rekeys: 0 }));
  // The desktop reads each answer to the end of the connection.
  const headers = { connection: "close" };
  const play = (ws: Bun.ServerWebSocket<Playing>) => {
    clearInterval(ws.data.timer);
    ws.data.at = 0;
    let due = performance.now();
    ws.data.timer = setInterval(() => {
      const now = performance.now();
      if (now < due) return;
      // After a stall the stream goes on from where it was, rather than send what it missed at once.
      due = now - due > 100 ? now : due + 1000 / FPS;
      const frame = clip.frames[ws.data.at]!;
      new DataView(frame.buffer).setUint32(1, ws.data.seq++);
      ws.sendBinary(frame);
      ws.data.at = (ws.data.at + 1) % clip.frames.length;
      if (ws.data.seq % FPS === 0) ws.sendText(JSON.stringify({ type: "stats", fps: FPS, bitrate: 1_000_000, delayMs: 0, dropped: 0 }));
    }, 2);
  };
  const server = Bun.serve<Playing>({
    hostname: "127.0.0.1",
    port: 0,
    fetch(request, server) {
      const { pathname } = new URL(request.url);
      if (pathname.endsWith("/api/devices")) return Response.json({ devices }, { headers });
      if (pathname.endsWith("/api/new")) return Response.json({ offers: [] }, { headers });
      const stream = pathname.match(/\/api\/devices\/([^/]+)\/stream$/);
      const device = devices.findIndex((d) => d.id === stream?.[1]);
      if (device >= 0 && server.upgrade(request, { data: { device, at: 0, seq: 0 } })) return undefined;
      return Response.json({ error: "not found" }, { status: 404, headers });
    },
    websocket: {
      open(ws) {
        ws.sendText(JSON.stringify({ type: "device", info: { name: "Pixel" }, screen: SCREEN, features: {} }));
        ws.sendText(JSON.stringify({ type: "config", description: Buffer.from(clip.config).toString("base64") }));
        play(ws);
      },
      message(ws, text) {
        const type = JSON.parse(String(text)).type;
        const counts = played[ws.data.device]!;
        if (type === "ack") counts.acks++;
        else if (type === "pause") clearInterval(ws.data.timer);
        else if (type === "resume" || type === "keyframe") {
          if (type === "keyframe") counts.rekeys++;
          // Either way the next frame it gets has to be the key frame.
          play(ws);
        }
      },
      close(ws) {
        clearInterval(ws.data.timer);
      },
    },
  });
  return { page: `http://127.0.0.1:${server.port}/sim/t/`, played: () => played, stop: () => void server.stop(true) };
}
