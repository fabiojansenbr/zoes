import { apple } from "../../externals/apple/apple.ts";
import { gitHub, gitHubProvider } from "../../externals/github/github.ts";
import { google } from "../../externals/google/google.ts";
import type { Deps } from "../../shared/deps.ts";

export interface ProviderEnv {
	GITHUB_CLIENT_ID?: string;
	GITHUB_CLIENT_SECRET?: string;
	GITHUB_OAUTH_BASE?: string;
	GITHUB_API_BASE?: string;
	GOOGLE_CLIENT_ID?: string;
	GOOGLE_CLIENT_SECRET?: string;
	GOOGLE_BASE?: string;
	APPLE_CLIENT_ID?: string;
	APPLE_TEAM_ID?: string;
	APPLE_KEY_ID?: string;
	APPLE_PRIVATE_KEY?: string;
	APPLE_BASE?: string;
}

/** A provider with any of its secrets missing is left out, and its routes answer 404. */
export function providersFromEnv(env: ProviderEnv, now: () => Date): Deps["providers"] {
	const { GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET, GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, APPLE_CLIENT_ID, APPLE_TEAM_ID, APPLE_KEY_ID, APPLE_PRIVATE_KEY } = env;
	return {
		github:
			GITHUB_CLIENT_ID && GITHUB_CLIENT_SECRET
				? gitHubProvider(gitHub({ clientId: GITHUB_CLIENT_ID, clientSecret: GITHUB_CLIENT_SECRET, oauthBase: env.GITHUB_OAUTH_BASE, apiBase: env.GITHUB_API_BASE }))
				: undefined,
		google: GOOGLE_CLIENT_ID && GOOGLE_CLIENT_SECRET ? google({ clientId: GOOGLE_CLIENT_ID, clientSecret: GOOGLE_CLIENT_SECRET, base: env.GOOGLE_BASE, now }) : undefined,
		apple:
			APPLE_CLIENT_ID && APPLE_TEAM_ID && APPLE_KEY_ID && APPLE_PRIVATE_KEY
				? apple({ clientId: APPLE_CLIENT_ID, teamId: APPLE_TEAM_ID, keyId: APPLE_KEY_ID, privateKey: APPLE_PRIVATE_KEY, base: env.APPLE_BASE, now })
				: undefined,
	};
}
