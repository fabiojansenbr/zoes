import { verifyWithJwks } from "hono/jwt";
import type { HonoJsonWebKey } from "hono/utils/jwt/jws";
import { z } from "zod";
import type { Fetch } from "./identity-provider.ts";

export interface IdTokenRules {
	jwksUri: string;
	issuers: string[];
	audience: string;
	nonce: string;
	now: Date;
}

export interface IdTokenClaims {
	sub: string;
	/** Only an address the provider says it verified. */
	email: string | null;
	name: string | null;
}

const flag = z.union([z.boolean(), z.enum(["true", "false"])]);
const claimsSchema = z.object({
	iss: z.string(),
	sub: z.string().min(1),
	aud: z.union([z.string(), z.array(z.string())]),
	exp: z.number(),
	nonce: z.string().optional(),
	email: z.string().optional(),
	email_verified: flag.optional(),
	name: z.string().optional(),
});

/** The form post to a token endpoint. Returns the ID token, or null when the endpoint refuses. */
export async function fetchIdToken(doFetch: Fetch, url: string, form: Record<string, string>): Promise<string | null> {
	const res = await doFetch(url, {
		method: "POST",
		headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" },
		body: new URLSearchParams(form),
	});
	if (!res.ok) return null;
	const body = (await res.json().catch(() => ({}))) as { id_token?: unknown };
	return typeof body.id_token === "string" ? body.id_token : null;
}

/**
 * Checks an RS256 ID token against the provider's current keys. Returns null when it fails a check.
 * @throws when the provider's keys can't be fetched, which is an outage and not a refusal.
 */
export async function verifyIdToken(doFetch: Fetch, token: string, rules: IdTokenRules): Promise<IdTokenClaims | null> {
	const res = await doFetch(rules.jwksUri, { headers: { Accept: "application/json" } });
	if (!res.ok) throw new Error(`JWKS answered ${res.status}`);
	const { keys } = (await res.json()) as { keys: HonoJsonWebKey[] };
	try {
		// hono/jwt checks the signature and the kid; its time, issuer and audience checks are off because the clock is injected and Google has two issuers.
		const payload = await verifyWithJwks(token, { keys, allowedAlgorithms: ["RS256"], verification: { exp: false, iat: false, nbf: false } });
		const c = claimsSchema.parse(payload);
		const audiences = typeof c.aud === "string" ? [c.aud] : c.aud;
		if (!rules.issuers.includes(c.iss) || !audiences.includes(rules.audience)) return null;
		if (c.exp * 1000 <= rules.now.getTime() || c.nonce !== rules.nonce) return null;
		const verified = c.email_verified === true || c.email_verified === "true";
		return { sub: c.sub, email: verified && c.email ? c.email : null, name: c.name ?? null };
	} catch {
		return null;
	}
}
