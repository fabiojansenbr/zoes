import type { Kind } from "../../../shared/jwt.ts";

export const GITHUB_CALLBACK_PATH = "/auth/github/callback";

export type SignInState =
	| { flow: "app"; kind: Kind; name: string; challenge: string; exp: number }
	| { flow: "web"; nonce: string; code: string | null; exp: number };

export function callbackUrl(origin: string): string {
	return `${origin}${GITHUB_CALLBACK_PATH}`;
}
