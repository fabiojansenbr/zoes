import { gitHub, gitHubProvider } from "../../externals/github/github.ts";
import type { Deps } from "../../shared/deps.ts";

export interface ProviderEnv {
	GITHUB_CLIENT_ID?: string;
	GITHUB_CLIENT_SECRET?: string;
	GITHUB_OAUTH_BASE?: string;
	GITHUB_API_BASE?: string;
}

/** A provider with any of its secrets missing is left out, and its routes answer 404. */
export function providersFromEnv(env: ProviderEnv): Deps["providers"] {
	const { GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET } = env;
	return {
		github:
			GITHUB_CLIENT_ID && GITHUB_CLIENT_SECRET
				? gitHubProvider(gitHub({ clientId: GITHUB_CLIENT_ID, clientSecret: GITHUB_CLIENT_SECRET, oauthBase: env.GITHUB_OAUTH_BASE, apiBase: env.GITHUB_API_BASE }))
				: undefined,
	};
}
