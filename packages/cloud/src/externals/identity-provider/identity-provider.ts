export const PROVIDER_NAMES = ["github", "google", "apple"] as const;
export type ProviderName = (typeof PROVIDER_NAMES)[number];

export function isProviderName(v: unknown): v is ProviderName {
	return PROVIDER_NAMES.some((name) => name === v);
}

export interface Identity {
	/** The provider's stable id for the person, never a login or an email, which can change hands. */
	subject: string;
	login: string | null;
	email: string | null;
}

export interface IdentityProvider {
	/** Apple answers with a form post, which a browser sends as a cross-site request; the others redirect with a query. */
	readonly callbackMethod: "GET" | "POST";
	/** `selectAccount` asks the provider to offer a choice of account, where it has a way to ask. */
	authorizeUrl(a: { redirectUri: string; state: string; nonce: string; selectAccount?: boolean }): string;
	/**
	 * Returns null when the provider refuses the code or its ID token fails a check.
	 */
	identify(a: { code: string; redirectUri: string; nonce: string; profile?: string }): Promise<Identity | null>;
}

export type Fetch = typeof fetch;

/** Workers refuse a `fetch` called as a method of another object, so config can't hold the global itself. */
export const globalFetch: Fetch = (input, init) => fetch(input, init);
