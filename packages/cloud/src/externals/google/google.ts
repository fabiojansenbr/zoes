import { fetchIdToken, verifyIdToken } from "../identity-provider/id-token.ts";
import { type Fetch, globalFetch, type IdentityProvider } from "../identity-provider/identity-provider.ts";

interface GoogleConfig {
	clientId: string;
	clientSecret: string;
	base?: string;
	now?: () => Date;
	fetch?: Fetch;
}

const ISSUERS = ["https://accounts.google.com", "accounts.google.com"];

export function google({ clientId, clientSecret, base, now = () => new Date(), fetch: doFetch = globalFetch }: GoogleConfig): IdentityProvider {
	const url = base
		? { authorize: `${base}/o/oauth2/v2/auth`, token: `${base}/token`, jwks: `${base}/oauth2/v3/certs` }
		: { authorize: "https://accounts.google.com/o/oauth2/v2/auth", token: "https://oauth2.googleapis.com/token", jwks: "https://www.googleapis.com/oauth2/v3/certs" };
	return {
		callbackMethod: "GET",
		authorizeUrl({ redirectUri, state, nonce, selectAccount }) {
			const q = new URLSearchParams({ client_id: clientId, redirect_uri: redirectUri, response_type: "code", scope: "openid email profile", state, nonce });
			if (selectAccount) q.set("prompt", "select_account");
			return `${url.authorize}?${q}`;
		},
		async identify({ code, redirectUri, nonce }) {
			const idToken = await fetchIdToken(doFetch, url.token, { client_id: clientId, client_secret: clientSecret, code, redirect_uri: redirectUri, grant_type: "authorization_code" });
			if (!idToken) return null;
			const claims = await verifyIdToken(doFetch, idToken, { jwksUri: url.jwks, issuers: ISSUERS, audience: clientId, nonce, now: now() });
			return claims && { subject: claims.sub, login: claims.verifiedEmail ?? claims.name, email: claims.verifiedEmail };
		},
	};
}
