import type { ProviderName } from "../../../externals/identity-provider/identity-provider.ts";
import type { Kind } from "../../../shared/jwt.ts";

/** `nonce` ties the callback to the browser (web) and the ID token to this sign-in (OpenID Connect). */
export type SignInState = { provider: ProviderName; nonce: string; exp: number } & (
	| { flow: "app"; kind: Kind; name: string; challenge: string }
	| { flow: "web"; code: string | null }
);

export function callbackPath(provider: ProviderName): string {
	return `/auth/${provider}/callback`;
}

export function callbackUrl(origin: string, provider: ProviderName): string {
	return `${origin}${callbackPath(provider)}`;
}

/** Apple answers with a form post, which a browser sends as a cross-site request; the others redirect with a query. */
export function callbackMethod(provider: ProviderName): "GET" | "POST" {
	return provider === "apple" ? "POST" : "GET";
}
