import { sign, verifyWithJwks } from "hono/jwt";
import type { HonoJsonWebKey } from "hono/utils/jwt/jws";
import { z } from "zod";

export type Kind = "desktop" | "phone";

export const API_AUDIENCE = "api";
export const ACCESS_TTL_SECONDS = 15 * 60;

const claimsSchema = z.object({
	iss: z.string(),
	sub: z.string(),
	dev: z.string(),
	kind: z.enum(["desktop", "phone"]),
	aud: z.string(),
	iat: z.number(),
	exp: z.number(),
});
export type Claims = z.infer<typeof claimsSchema>;

interface PublicJwk {
	kty: "OKP";
	crv: "Ed25519";
	x: string;
	kid: string;
	alg: "EdDSA";
	use: "sig";
}

export interface SigningKeys {
	signing: HonoJsonWebKey;
	jwks: { keys: PublicJwk[] };
}

const privateJwk = z.object({ kty: z.literal("OKP"), crv: z.literal("Ed25519"), x: z.string().min(1), d: z.string().min(1), kid: z.string().min(1) });

/** @throws when `SIGNING_KEYS` isn't a non-empty JSON array of Ed25519 private JWKs with distinct `kid`s. */
export function loadSigningKeys(json: string): SigningKeys {
	const list = z.array(privateJwk).min(1).parse(JSON.parse(json));
	if (new Set(list.map((k) => k.kid)).size !== list.length) throw new Error("SIGNING_KEYS has a repeated kid");
	const [first] = list;
	return {
		// hono/jwt's `sign` reads the algorithm and the header's kid from the JWK itself.
		signing: { kty: first!.kty, crv: first!.crv, x: first!.x, d: first!.d, kid: first!.kid, alg: "EdDSA" },
		jwks: { keys: list.map(({ kty, crv, x, kid }) => ({ kty, crv, x, kid, alg: "EdDSA", use: "sig" })) },
	};
}

export function signAccess(keys: SigningKeys, claims: Claims): Promise<string> {
	return sign(claims, keys.signing, "EdDSA");
}

/** hono/jwt's time checks read the wall clock, so they're off and `exp` is checked against the injected one. */
export async function verifyAccess(keys: SigningKeys, token: string, want: { iss: string; aud: string; now: Date }): Promise<Claims | null> {
	try {
		const payload = await verifyWithJwks(token, {
			keys: keys.jwks.keys,
			allowedAlgorithms: ["EdDSA"],
			verification: { iss: want.iss, aud: want.aud, exp: false, iat: false, nbf: false },
		});
		const claims = claimsSchema.parse(payload);
		return claims.exp * 1000 > want.now.getTime() ? claims : null;
	} catch {
		return null;
	}
}
