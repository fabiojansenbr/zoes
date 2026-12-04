// A handle seals an APNs token so only this relay can open it; its secret is what pocketd signs each send with.

export type Kind = "alert" | "activity" | "start";
export type Env = "development" | "production";

/** What a handle seals. `b` is empty in a handle sealed before bundles were named; `x` is when it expires, unix seconds. */
export interface Token {
	t: string;
	k: string;
	e: string;
	b?: string;
	x: number;
}

const utf8 = new TextEncoder();

export function b64url(bytes: Uint8Array): string {
	let s = "";
	for (const b of bytes) s += String.fromCharCode(b);
	return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** Unpadded base64url, as Go's RawURLEncoding reads it; null for anything else. */
export function fromB64url(s: string): Uint8Array | null {
	if (!/^[A-Za-z0-9_-]*$/.test(s) || s.length % 4 === 1) return null;
	const bin = atob(s.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (s.length % 4)) % 4));
	return Uint8Array.from(bin, (c) => c.charCodeAt(0));
}

export function concat(...parts: Uint8Array[]): Uint8Array<ArrayBuffer> {
	const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
	let at = 0;
	for (const p of parts) {
		out.set(p, at);
		at += p.length;
	}
	return out;
}

const hmacKey = (raw: Uint8Array<ArrayBuffer>, usage: KeyUsage[]) =>
	crypto.subtle.importKey("raw", raw, { name: "HMAC", hash: "SHA-256" }, false, usage);

async function hmac(key: Uint8Array<ArrayBuffer>, data: Uint8Array<ArrayBuffer>): Promise<Uint8Array<ArrayBuffer>> {
	return new Uint8Array(await crypto.subtle.sign("HMAC", await hmacKey(key, ["sign"]), data));
}

const signed = (ts: string, body: Uint8Array) => concat(utf8.encode(`${ts}.`), body);

/** X-Anywhere-Signature: b64url(HMAC-SHA256(secret, ts + "." + body)). */
export async function sign(secret: Uint8Array<ArrayBuffer>, ts: string, body: Uint8Array): Promise<string> {
	return b64url(await hmac(secret, signed(ts, body)));
}

/** Checks a signature in constant time. */
export async function verify(secret: Uint8Array<ArrayBuffer>, ts: string, body: Uint8Array, sig: string): Promise<boolean> {
	const got = fromB64url(sig);
	if (!got) return false;
	return crypto.subtle.verify("HMAC", await hmacKey(secret, ["verify"]), new Uint8Array(got), signed(ts, body));
}

export interface Sealer {
	/** b64url(nonce12 ‖ AES-GCM(K_seal, token)). */
	seal(t: Token): Promise<string>;
	/** The token a handle sealed, or null when it was tampered with or sealed under other keys. */
	open(h: string): Promise<Token | null>;
	/** HMAC-SHA256(K_mac, handle): the key this handle's sends are signed with. */
	secret(h: string): Promise<Uint8Array<ArrayBuffer>>;
}

const NONCE = 12;
const TAG = 16;

export async function sealer(sealKey: Uint8Array<ArrayBuffer>, macKey: Uint8Array<ArrayBuffer>): Promise<Sealer> {
	if (sealKey.length !== 32 || macKey.length !== 32) throw new Error("handle: keys are 32 bytes each");
	const aes = await crypto.subtle.importKey("raw", sealKey, "AES-GCM", false, ["encrypt", "decrypt"]);
	return {
		async seal(t) {
			// Go's json.Marshal of handle.Token writes these keys in this order, `b` only when set.
			const plain = JSON.stringify({ v: 1, t: t.t, k: t.k, e: t.e, ...(t.b ? { b: t.b } : {}), x: t.x });
			const iv = crypto.getRandomValues(new Uint8Array(NONCE));
			const sealed = new Uint8Array(await crypto.subtle.encrypt({ name: "AES-GCM", iv }, aes, utf8.encode(plain)));
			return b64url(concat(iv, sealed));
		},
		async open(h) {
			const raw = fromB64url(h);
			if (!raw || raw.length < NONCE + TAG) return null;
			let plain: ArrayBuffer;
			try {
				plain = await crypto.subtle.decrypt({ name: "AES-GCM", iv: raw.slice(0, NONCE) }, aes, raw.slice(NONCE));
			} catch {
				return null;
			}
			return token(new TextDecoder().decode(plain));
		},
		secret: (h) => hmac(macKey, utf8.encode(h)),
	};
}

function token(json: string): Token | null {
	let v: unknown;
	try {
		v = JSON.parse(json);
	} catch {
		return null;
	}
	if (typeof v !== "object" || v === null || Array.isArray(v)) return null;
	const o = v as Record<string, unknown>;
	const str = (k: string) => (o[k] === undefined || o[k] === null ? "" : typeof o[k] === "string" ? o[k] : null);
	const [t, k, e, b] = [str("t"), str("k"), str("e"), str("b")];
	if (o.v !== 1 || t === null || k === null || e === null || b === null || !Number.isSafeInteger(o.x ?? 0)) return null;
	return { t, k, e, ...(b ? { b } : {}), x: (o.x as number | undefined) ?? 0 };
}
