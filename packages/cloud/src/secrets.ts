const utf8 = new TextEncoder();

export function b64url(bytes: Uint8Array): string {
	let s = "";
	for (const b of bytes) s += String.fromCharCode(b);
	return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function fromB64url(s: string): Uint8Array<ArrayBuffer> | null {
	if (!/^[A-Za-z0-9_-]*$/.test(s)) return null;
	try {
		const bin = atob(s.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (s.length % 4)) % 4));
		return Uint8Array.from(bin, (c) => c.charCodeAt(0));
	} catch {
		return null;
	}
}

function decodeJson(s: string): unknown {
	const bytes = fromB64url(s);
	if (!bytes) return null;
	try {
		return JSON.parse(new TextDecoder().decode(bytes));
	} catch {
		return null;
	}
}

function encodeJson(v: unknown): string {
	return b64url(utf8.encode(JSON.stringify(v)));
}

export function randomSecret(): string {
	return b64url(crypto.getRandomValues(new Uint8Array(32)));
}

async function sha256(s: string): Promise<Uint8Array> {
	return new Uint8Array(await crypto.subtle.digest("SHA-256", utf8.encode(s)));
}

export async function sha256Hex(s: string): Promise<string> {
	return Array.from(await sha256(s), (b) => b.toString(16).padStart(2, "0")).join("");
}

export async function pkceChallenge(verifier: string): Promise<string> {
	return b64url(await sha256(verifier));
}

export type Purpose = "state" | "session" | "csrf";

/** HMACs under one key, each bound to a purpose so a value made for one use is refused for another. */
export interface Sealer {
	mac(purpose: Purpose, data: string): Promise<string>;
	check(purpose: Purpose, data: string, mac: string): Promise<boolean>;
	seal<T extends { exp: number }>(purpose: Purpose, payload: T): Promise<string>;
	open<T extends { exp: number }>(purpose: Purpose, token: string, now: Date): Promise<T | null>;
}

export async function sealer(secret: string): Promise<Sealer> {
	const key = await crypto.subtle.importKey("raw", utf8.encode(secret), { name: "HMAC", hash: "SHA-256" }, false, ["sign", "verify"]);
	const mac = async (purpose: Purpose, data: string) =>
		b64url(new Uint8Array(await crypto.subtle.sign("HMAC", key, utf8.encode(`${purpose}.${data}`))));
	const check = async (purpose: Purpose, data: string, m: string) => {
		const sig = fromB64url(m);
		return sig !== null && crypto.subtle.verify("HMAC", key, sig, utf8.encode(`${purpose}.${data}`));
	};
	return {
		mac,
		check,
		async seal<T extends { exp: number }>(purpose: Purpose, payload: T) {
			const body = encodeJson(payload);
			return `${body}.${await mac(purpose, body)}`;
		},
		async open<T extends { exp: number }>(purpose: Purpose, token: string, now: Date) {
			const [body, m, extra] = token.split(".");
			if (!body || !m || extra !== undefined || !(await check(purpose, body, m))) return null;
			const payload = decodeJson(body) as T | null;
			if (!payload || typeof payload.exp !== "number" || payload.exp * 1000 <= now.getTime()) return null;
			return payload;
		},
	};
}
