export const PROVIDER_NAMES = ["github", "google", "apple"] as const;
export type ProviderName = (typeof PROVIDER_NAMES)[number];

export function isProviderName(v: unknown): v is ProviderName {
	return PROVIDER_NAMES.some((name) => name === v);
}

export interface Identity {
	/** The provider's stable id for the person, never a login or an email, which can change hands. */
	subject: string;
	/** Null when the provider gave no display name this time. */
	login: string | null;
	email: string | null;
}

export interface IdentityProvider {
	/** `nonce` ties an OpenID Connect ID token to this sign-in; providers without ID tokens ignore it. */
	authorizeUrl(a: { redirectUri: string; state: string; nonce: string }): string;
	/**
	 * Returns null when the provider refuses the code or its ID token fails a check.
	 * `profile` is the extra field some providers post to the callback beside the code.
	 */
	identify(a: { code: string; redirectUri: string; nonce: string; profile?: string }): Promise<Identity | null>;
}

export type Fetch = typeof fetch;

/** Workers refuse a `fetch` called as a method of another object, so config can't hold the global itself. */
export const globalFetch: Fetch = (input, init) => fetch(input, init);
