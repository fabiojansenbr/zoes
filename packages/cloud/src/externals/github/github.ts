import type { IdentityProvider } from "../identity-provider/identity-provider.ts";

export interface GitHubUser {
	id: number;
	login: string;
	email: string | null;
}

export interface GitHub {
	authorizeUrl(redirectUri: string, state: string, selectAccount?: boolean): string;
	/** Returns null when GitHub refuses the code. */
	exchange(code: string, redirectUri: string): Promise<string | null>;
	user(accessToken: string): Promise<GitHubUser>;
}

interface GitHubConfig {
	clientId: string;
	clientSecret: string;
	oauthBase?: string;
	apiBase?: string;
}

const headers = { Accept: "application/json", "User-Agent": "zoes-api" };

export function gitHub({ clientId, clientSecret, oauthBase = "https://github.com", apiBase = "https://api.github.com" }: GitHubConfig): GitHub {
	return {
		authorizeUrl(redirectUri, state, selectAccount) {
			const q = new URLSearchParams({ client_id: clientId, redirect_uri: redirectUri, state });
			if (selectAccount) q.set("prompt", "select_account");
			return `${oauthBase}/login/oauth/authorize?${q}`;
		},
		async exchange(code, redirectUri) {
			const res = await fetch(`${oauthBase}/login/oauth/access_token`, {
				method: "POST",
				headers: { ...headers, "Content-Type": "application/json" },
				body: JSON.stringify({ client_id: clientId, client_secret: clientSecret, code, redirect_uri: redirectUri }),
			});
			const body = (await res.json()) as { access_token?: unknown };
			return res.ok && typeof body.access_token === "string" ? body.access_token : null;
		},
		async user(accessToken) {
			const res = await fetch(`${apiBase}/user`, { headers: { ...headers, Authorization: `Bearer ${accessToken}` } });
			if (!res.ok) throw new Error(`GitHub /user answered ${res.status}`);
			const u = (await res.json()) as { id: unknown; login: unknown; email: unknown };
			if (typeof u.id !== "number" || typeof u.login !== "string") throw new Error("GitHub /user gave no id");
			return { id: u.id, login: u.login, email: typeof u.email === "string" ? u.email : null };
		},
	};
}

export function gitHubProvider(github: GitHub): IdentityProvider {
	return {
		callbackMethod: "GET",
		authorizeUrl: ({ redirectUri, state, selectAccount }) => github.authorizeUrl(redirectUri, state, selectAccount),
		async identify({ code, redirectUri }) {
			const token = await github.exchange(code, redirectUri);
			if (!token) return null;
			const user = await github.user(token);
			return { subject: String(user.id), login: user.login, email: user.email };
		},
	};
}
