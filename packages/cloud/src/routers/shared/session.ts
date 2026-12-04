import type { Context } from "hono";
import { getCookie } from "hono/cookie";
import type { ProviderName } from "../../externals/identity-provider/identity-provider.ts";
import type { Deps } from "../../shared/deps.ts";
import { identityProvider } from "../../workflows/shared/concerns/identity-provider.concern.ts";
import { callbackPath } from "../../workflows/shared/concerns/sign-in-state.concern.ts";
import { userExists } from "../../workflows/shared/concerns/user-exists.concern.ts";
import type { Session } from "../../workflows/shared/concerns/session.concern.ts";
import type { AppEnv } from "./require-api-token.ts";

export const SESSION_COOKIE = "zoes_session";
export const NONCE_COOKIE = "zoes_oauth";

export const cookieOptions = (path: string, maxAge: number) => ({ path, maxAge, httpOnly: true, secure: true, sameSite: "Lax" as const });

/** The browser sends a cross-site POST's cookies only when they are SameSite=None, so only a POST callback's cookie is. */
export const nonceCookieOptions = (d: Deps, provider: ProviderName, maxAge: number) => ({
	...cookieOptions(callbackPath(provider), maxAge),
	sameSite: identityProvider(d, provider).provider.callbackMethod === "POST" ? ("None" as const) : ("Lax" as const),
});

export const readSession = async (d: Deps, c: Context<AppEnv>): Promise<{ session: Session; raw: string } | null> => {
	const cookie = getCookie(c, SESSION_COOKIE);
	const s = cookie ? await d.sealer.open<Session>("session", cookie, d.now()) : null;
	return s && cookie && (await userExists(d, s.uid)) ? { session: s, raw: cookie } : null;
};
