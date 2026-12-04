import { readFileSync } from "node:fs";
import { type Bucket, type Limits, Rates, take } from "../src/limit.ts";

/** What the Go relay sealed, derived and signed, from its own code before it was removed. */
export const go = JSON.parse(readFileSync(new URL("./go-vectors.json", import.meta.url), "utf8")) as Record<string, string> & {
	handleOpens: Record<string, unknown>;
};

export async function p8(alg: EcKeyGenParams | Algorithm = { name: "ECDSA", namedCurve: "P-256" }) {
	const pair = (await crypto.subtle.generateKey(alg, true, ["sign", "verify"] as KeyUsage[])) as CryptoKeyPair;
	const der = btoa(String.fromCharCode(...new Uint8Array(await crypto.subtle.exportKey("pkcs8", pair.privateKey))));
	return { pem: `-----BEGIN PRIVATE KEY-----\n${der.replace(/.{64}/g, "$&\n")}\n-----END PRIVATE KEY-----\n`, publicKey: pair.publicKey };
}

/** Checks a JWT the way APNs does: header, claims and an ES256 r‖s signature under publicKey. */
export async function verifyJWT(jwt: string, publicKey: CryptoKey) {
	const parts = jwt.split(".");
	if (parts.length !== 3) throw new Error(`${parts.length} parts`);
	const dec = (s: string) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
	const sig = dec(parts[2]!);
	if (sig.length !== 64) throw new Error(`signature is ${sig.length} bytes`);
	const ok = await crypto.subtle.verify({ name: "ECDSA", hash: "SHA-256" }, publicKey, sig, new TextEncoder().encode(`${parts[0]}.${parts[1]}`));
	if (!ok) throw new Error("signature doesn't verify under the public key");
	return { head: JSON.parse(new TextDecoder().decode(dec(parts[0]!))), claims: JSON.parse(new TextDecoder().decode(dec(parts[1]!))) };
}

export interface Pushed {
	url: string;
	headers: Headers;
	body: string;
}

/** A fetch answering as APNs does, keeping each push. */
export function fakeAPNs() {
	const pushes: Pushed[] = [];
	const f = {
		pushes,
		answer: undefined as ((n: number) => [number, string]) | undefined,
		fetch: (async (url: string, init: RequestInit) => {
			const headers = new Headers(init.headers);
			pushes.push({ url, headers, body: String(init.body) });
			const [status, reason] = f.answer?.(pushes.length) ?? [200, ""];
			return new Response(reason ? JSON.stringify({ reason }) : null, { status, headers: { "apns-id": headers.get("apns-id")! } });
		}) as unknown as typeof fetch,
	};
	return f;
}

/** Buckets in memory, standing in for the Durable Objects. */
export function memoryLimits(): Limits {
	const buckets = new Map<string, Bucket>();
	return async (scope, key, now) => {
		const id = `${scope}:${key}`;
		const r = take(buckets.get(id), Rates[scope], now);
		buckets.set(id, r.bucket);
		return r.resetsAt;
	};
}
