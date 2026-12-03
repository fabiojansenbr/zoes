import { jwtVerify, SignJWT } from "jose";
import type { Fetch } from "../src/externals/identity-provider/identity-provider.ts";

export const GOOGLE_CLIENT_ID = "google-client";
export const GOOGLE_CLIENT_SECRET = "google-secret";
export const APPLE = { clientId: "app.zoes.web", teamId: "TEAM123456", keyId: "KEY1234567" };

const RS256 = { name: "RSASSA-PKCS1-v1_5", modulusLength: 2048, publicExponent: new Uint8Array([1, 0, 1]), hash: "SHA-256" } as const;
const P256 = { name: "ECDSA", namedCurve: "P-256" } as const;

let keys: Promise<{ idp: CryptoKeyPair; other: CryptoKeyPair; apple: CryptoKeyPair }> | undefined;
const sharedKeys = () =>
	(keys ??= (async () => ({
		idp: (await crypto.subtle.generateKey(RS256, true, ["sign", "verify"])) as CryptoKeyPair,
		other: (await crypto.subtle.generateKey(RS256, true, ["sign", "verify"])) as CryptoKeyPair,
		apple: (await crypto.subtle.generateKey(P256, true, ["sign", "verify"])) as CryptoKeyPair,
	}))());
export async function applePrivateKeyPem(): Promise<string> {
	const der = new Uint8Array(await crypto.subtle.exportKey("pkcs8", (await sharedKeys()).apple.privateKey));
	const body = btoa(String.fromCharCode(...der)).match(/.{1,64}/g)!.join("\n");
	return `-----BEGIN PRIVATE KEY-----\n${body}\n-----END PRIVATE KEY-----\n`;
}

export interface IdTokenOptions {
	claims?: Record<string, unknown>;
	kid?: string;
	forged?: boolean;
	alg?: string;
}
export class StubIdp {
	private readonly grants = new Map<string, string>();
	readonly kid = "idp-key-1";
	lastClientSecret: string | undefined;

	constructor(
		readonly kind: "google" | "apple",
		private readonly now: () => Date,
		private readonly callbackUrl: string,
	) {}

	get clientId() {
		return this.kind === "google" ? GOOGLE_CLIENT_ID : APPLE.clientId;
	}
	get issuer() {
		return this.kind === "google" ? "https://accounts.google.com" : "https://appleid.apple.com";
	}
	private get tokenUrl() {
		return this.kind === "google" ? "https://oauth2.googleapis.com/token" : "https://appleid.apple.com/auth/token";
	}
	private get jwksUrl() {
		return this.kind === "google" ? "https://www.googleapis.com/oauth2/v3/certs" : "https://appleid.apple.com/auth/keys";
	}

	async idToken(sub: string, nonce: string, o: IdTokenOptions = {}): Promise<string> {
		const iat = Math.floor(this.now().getTime() / 1000);
		const claims: Record<string, unknown> = { iss: this.issuer, aud: this.clientId, sub, iat, exp: iat + 3600, nonce, ...o.claims };
		for (const k of Object.keys(claims)) if (claims[k] === undefined) delete claims[k];
		const pair = await sharedKeys();
		const key = o.alg === "HS256" ? new TextEncoder().encode("a-secret-an-attacker-picked-of-32-bytes") : (o.forged ? pair.other : pair.idp).privateKey;
		return new SignJWT(claims).setProtectedHeader({ alg: o.alg ?? "RS256", kid: o.kid ?? this.kid }).sign(key);
	}
	async grant(sub: string, nonce: string, o?: IdTokenOptions): Promise<string> {
		const code = `${this.kind}-code-${crypto.randomUUID()}`;
		this.grants.set(code, await this.idToken(sub, nonce, o));
		return code;
	}

	fetch: Fetch = async (input, init) => {
		const url = String(input instanceof Request ? input.url : input);
		if (url === this.jwksUrl) {
			const jwk = await crypto.subtle.exportKey("jwk", (await sharedKeys()).idp.publicKey);
			return Response.json({ keys: [{ ...jwk, kid: this.kid, alg: "RS256", use: "sig" }] });
		}
		if (url === this.tokenUrl && init?.method === "POST") return this.token(new URLSearchParams(String(init.body)));
		return new Response("unexpected", { status: 500 });
	};

	private async token(form: URLSearchParams): Promise<Response> {
		const refuse = (error: string) => Response.json({ error }, { status: 400 });
		const code = form.get("code") ?? "";
		this.lastClientSecret = form.get("client_secret") ?? undefined;
		if (form.get("grant_type") !== "authorization_code" || form.get("client_id") !== this.clientId || form.get("redirect_uri") !== this.callbackUrl) return refuse("invalid_request");
		if (this.kind === "google" ? this.lastClientSecret !== GOOGLE_CLIENT_SECRET : !(await this.appleSecretIsValid(this.lastClientSecret ?? ""))) return refuse("invalid_client");
		const idToken = this.grants.get(code);
		if (!idToken) return refuse("invalid_grant");
		this.grants.delete(code);
		return Response.json({ id_token: idToken, access_token: "unused", token_type: "Bearer" });
	}

	private async appleSecretIsValid(secret: string): Promise<boolean> {
		try {
			const { payload, protectedHeader } = await jwtVerify(secret, (await sharedKeys()).apple.publicKey, {
				algorithms: ["ES256"],
				issuer: APPLE.teamId,
				subject: APPLE.clientId,
				audience: "https://appleid.apple.com",
				currentDate: this.now(),
			});
			// Apple takes a client secret that lives up to 6 months.
			return protectedHeader.kid === APPLE.keyId && payload.exp! - payload.iat! <= 15777000;
		} catch {
			return false;
		}
	}
}
