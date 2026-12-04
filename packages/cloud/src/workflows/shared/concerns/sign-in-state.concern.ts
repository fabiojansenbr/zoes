import type { ProviderName } from "../../../externals/identity-provider/identity-provider.ts";
import type { Kind } from "../../../shared/jwt.ts";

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
