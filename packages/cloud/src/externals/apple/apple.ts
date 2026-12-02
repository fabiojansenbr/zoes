import { sign } from "hono/jwt";
import { z } from "zod";
import { fetchIdToken, verifyIdToken } from "../identity-provider/id-token.ts";
import { type Fetch, globalFetch, type IdentityProvider } from "../identity-provider/identity-provider.ts";
import { seconds } from "../../shared/time.ts";

interface AppleConfig {
	/** The Services ID, which is the `client_id` of the web flow. */
	clientId: string;
	teamId: string;
	keyId: string;
	privateKey: string;
	base?: string;
	now?: () => Date;
	fetch?: Fetch;
}

const ISSUER = "https://appleid.apple.com";
const CLIENT_SECRET_SECONDS = 5 * 60;

const profileSchema = z.object({ name: z.object({ firstName: z.string().optional(), lastName: z.string().optional() }).optional() });

/** Apple's `user` field comes through the browser, so it may only name the account, never identify it. */
function nameFrom(profile: string | undefined): string | null {
	if (!profile) return null;
	try {
		const { name } = profileSchema.parse(JSON.parse(profile));
		const full = [name?.firstName, name?.lastName]
			.filter(Boolean)
			.join(" ")
			.replace(/[\p{Cc}\u061C\u200E\u200F\u2028\u2029\u202A-\u202E\u2066-\u2069]/gu, "")
			.trim()
			.slice(0, 100);
		return full || null;
	} catch {
		return null;
	}
}

function pemToDer(pem: string): Uint8Array<ArrayBuffer> {
	const body = unescapeNewlines(pem).replace(/-+(BEGIN|END)[^-]*-+/g, "").replace(/\s/g, "");
	return Uint8Array.from(atob(body), (c) => c.charCodeAt(0));
}

function unescapeNewlines(s: string): string {
	return s.replace(/\\n/g, "\n");
}

export function apple({ clientId, teamId, keyId, privateKey, base = ISSUER, now = () => new Date(), fetch: doFetch = globalFetch }: AppleConfig): IdentityProvider {
	async function clientSecret(): Promise<string> {
		const der = pemToDer(privateKey);
		const key = await crypto.subtle.importKey("pkcs8", der, { name: "ECDSA", namedCurve: "P-256" }, true, ["sign"]);
		const iat = seconds(now());
		// hono/jwt takes the header's `kid` from a JWK that names its algorithm.
		const jwk = { ...(await crypto.subtle.exportKey("jwk", key)), alg: "ES256", kid: keyId };
		return sign({ iss: teamId, iat, exp: iat + CLIENT_SECRET_SECONDS, aud: ISSUER, sub: clientId }, jwk);
	}

	return {
		callbackMethod: "POST",
		authorizeUrl({ redirectUri, state, nonce }) {
			const q = new URLSearchParams({ client_id: clientId, redirect_uri: redirectUri, response_type: "code", response_mode: "form_post", scope: "name email", state, nonce });
			// Apple wants a space in the scope written %20, not the + that URLSearchParams writes.
			return `${base}/auth/authorize?${q.toString().replace(/\+/g, "%20")}`;
		},
		async identify({ code, redirectUri, nonce, profile }) {
			const idToken = await fetchIdToken(doFetch, `${base}/auth/token`, {
				client_id: clientId,
				client_secret: await clientSecret(),
				code,
				redirect_uri: redirectUri,
				grant_type: "authorization_code",
			});
			if (!idToken) return null;
			const claims = await verifyIdToken(doFetch, idToken, { jwksUri: `${base}/auth/keys`, issuers: [ISSUER], audience: clientId, nonce, now: now() });
			return claims && { subject: claims.sub, login: nameFrom(profile), email: claims.verifiedEmail };
		},
	};
}
