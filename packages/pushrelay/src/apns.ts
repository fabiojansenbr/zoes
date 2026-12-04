// Posts to Apple's push service with a token (JWT) it caches. APNs speaks only HTTP/2; Workers' fetch does too.
import { b64url } from "./handle.ts";

export const Hosts: Record<string, string> = {
	production: "https://api.push.apple.com",
	development: "https://api.sandbox.push.apple.com",
};

/** How long a JWT is reused. Apple refuses one older than an hour and throttles refreshing more often than every 20 minutes. */
export const TokenAge = 40 * 60_000;

/** Reads the .p8 Apple issues: a PEM PKCS#8 P-256 key. */
export async function parseKey(p8: string): Promise<CryptoKey> {
	const m = /-----BEGIN PRIVATE KEY-----([\s\S]*?)-----END PRIVATE KEY-----/.exec(p8);
	if (!m) throw new Error("apns: the key isn't PEM");
	const der = Uint8Array.from(atob(m[1]!.replace(/\s+/g, "")), (c) => c.charCodeAt(0));
	return crypto.subtle.importKey("pkcs8", der, { name: "ECDSA", namedCurve: "P-256" }, false, ["sign"]);
}

export interface Request {
	token: string;
	env: string;
	topic: string;
	pushType: string;
	priority: number;
	expiration: number;
	collapseId?: string;
	payload: string;
}

/** APNs' answer; reason is its error reason, retryAfter its Retry-After in seconds. */
export interface Response {
	status: number;
	id: string;
	reason: string;
	retryAfter: number;
}

export interface APNsOptions {
	keyId: string;
	teamId: string;
	key: CryptoKey;
	/** Overrides Hosts, for a fake APNs under test. */
	hosts?: Record<string, string>;
	fetch?: typeof fetch;
	now?: () => number;
}

export type APNs = ReturnType<typeof apns>;

export function apns(o: APNsOptions) {
	const now = o.now ?? Date.now;
	const send = o.fetch ?? fetch;
	let jwt: { value: Promise<string>; at: number } | undefined;

	/** The cached JWT, signed anew once it is TokenAge old. */
	function token(): Promise<string> {
		const t = now();
		if (!jwt || t - jwt.at >= TokenAge) {
			const value = sign(o.key, o.keyId, o.teamId, t);
			jwt = { value, at: t };
			value.catch(() => (jwt = undefined));
		}
		return jwt.value;
	}

	return {
		token,
		/** Posts one push. A throw is a transport failure; APNs refusals come back in the Response. */
		async send(r: Request, signal?: AbortSignal): Promise<Response> {
			const host = (o.hosts ?? Hosts)[r.env];
			if (!host) throw new Error(`apns: unknown env ${r.env}`);
			const bearer = await token();
			const headers: Record<string, string> = {
				authorization: `bearer ${bearer}`,
				"apns-topic": r.topic,
				"apns-push-type": r.pushType,
				"apns-priority": String(r.priority),
				"apns-expiration": String(r.expiration),
				"apns-id": crypto.randomUUID(),
				"content-type": "application/json",
			};
			if (r.collapseId) headers["apns-collapse-id"] = r.collapseId;
			const res = await send(`${host}/3/device/${r.token}`, { method: "POST", headers, body: r.payload, signal });
			const out: Response = { status: res.status, id: res.headers.get("apns-id") ?? "", reason: "", retryAfter: 0 };
			if (res.status === 200) {
				await res.body?.cancel();
				return out;
			}
			try {
				const body = JSON.parse((await res.text()).slice(0, 4096)) as { reason?: unknown };
				if (typeof body.reason === "string") out.reason = body.reason;
			} catch {}
			const after = res.headers.get("retry-after") ?? "";
			if (/^[+-]?\d+$/.test(after)) out.retryAfter = Number(after);
			if (res.status === 403 && (out.reason === "ExpiredProviderToken" || out.reason === "InvalidProviderToken")) {
				if (jwt && (await jwt.value.catch(() => "")) === bearer) jwt = undefined;
			}
			return out;
		},
	};
}

/** An ES256 JWT; WebCrypto's ECDSA signature is already raw r‖s, 64 bytes, as JWS wants. Keys sorted as Go's json.Marshal writes a map. */
async function sign(key: CryptoKey, keyId: string, teamId: string, now: number): Promise<string> {
	const part = (v: object) => b64url(new TextEncoder().encode(JSON.stringify(v)));
	const unsigned = `${part({ alg: "ES256", kid: keyId })}.${part({ iat: Math.floor(now / 1000), iss: teamId })}`;
	const sig = await crypto.subtle.sign({ name: "ECDSA", hash: "SHA-256" }, key, new TextEncoder().encode(unsigned));
	return `${unsigned}.${b64url(new Uint8Array(sig))}`;
}
