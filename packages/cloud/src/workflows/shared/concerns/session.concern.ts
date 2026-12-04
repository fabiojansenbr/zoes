import type { ProviderName } from "../../../externals/identity-provider/identity-provider.ts";

export const SESSION_TTL_SECONDS = 30 * 60;

export interface Session {
	uid: string;
	login: string;
	provider: ProviderName;
	exp: number;
}
