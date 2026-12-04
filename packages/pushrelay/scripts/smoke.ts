// Smoke-tests a deployed relay: node scripts/smoke.ts https://push-dev.zoes.app
// A made-up device token goes all the way to APNs, which answers BadDeviceToken: proof the key, JWT and route work.
// Prints statuses and reasons, never a handle or secret. Exits 1 when an answer isn't the expected one.
import { randomBytes } from "node:crypto";
import { fromB64url, sign } from "../src/handle.ts";

const base = process.argv[2] ?? "https://push-dev.zoes.app";
let failed = false;

function check(name: string, status: number, body: unknown, want: number, reason?: string) {
	const ok = status === want && (reason === undefined || (body as { reason?: string }).reason === reason);
	failed ||= !ok;
	console.log(`${ok ? "ok  " : "FAIL"} ${name}: ${status} ${JSON.stringify(body)}`);
}

const health = await fetch(`${base}/healthz`);
check("healthz", health.status, (await health.text()).trim(), 200);

for (const kind of ["alert", "activity"] as const) {
	const reg = await fetch(`${base}/v1/register`, {
		method: "POST",
		headers: { "content-type": "application/json" },
		body: JSON.stringify({ token: randomBytes(32).toString("hex"), kind, env: "development", bundle: "dev.mingo.anywhere.dev" }),
	});
	const { handle, secret, expiresAt } = (await reg.json()) as { handle: string; secret: string; expiresAt: number };
	check(`register ${kind}`, reg.status, { handle: handle ? "<sealed>" : null, secret: secret ? "<secret>" : null, expiresAt }, 200);
	const payload = kind === "alert" ? { aps: { alert: { title: "smoke", body: "test" } } } : { aps: { event: "update", "content-state": {} } };
	const body = JSON.stringify({ handle, priority: 10, expiration: 0, payload });
	const key = fromB64url(secret)! as Uint8Array<ArrayBuffer>;
	const send = async (ts: number, sig?: string) => {
		const stamp = String(ts);
		const res = await fetch(`${base}/v1/send`, {
			method: "POST",
			headers: { "content-type": "application/json", "X-Anywhere-Timestamp": stamp,
				"X-Anywhere-Signature": sig ?? (await sign(key, stamp, new TextEncoder().encode(body))) },
			body,
		});
		return [res.status, await res.json()] as const;
	};
	const now = Math.floor(Date.now() / 1000);
	check(`send ${kind} to a made-up token`, ...(await send(now)), 410, "BadDeviceToken");
	if (kind === "alert") {
		check("send with a bad signature", ...(await send(now, "AAAA")), 401, "BadSignature");
		check("send with a timestamp 10 minutes old", ...(await send(now - 600)), 401, "BadTimestamp");
	}
}
process.exit(failed ? 1 : 0);
