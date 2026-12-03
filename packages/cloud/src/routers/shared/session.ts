import type { Context } from "hono";
import { getCookie } from "hono/cookie";
import type { Deps } from "../../shared/deps.ts";
import { userExists } from "../../workflows/shared/concerns/user-exists.concern.ts";
import type { Session } from "../../workflows/shared/concerns/session.concern.ts";
import type { AppEnv } from "./require-api-token.ts";

export const SESSION_COOKIE = "zoes_session";
export const NONCE_COOKIE = "zoes_oauth";

export const cookieOptions = (path: string, maxAge: number) => ({ path, maxAge, httpOnly: true, secure: true, sameSite: "Lax" as const });

export const readSession = async (d: Deps, c: Context<AppEnv>): Promise<{ session: Session; raw: string } | null> => {
	const cookie = getCookie(c, SESSION_COOKIE);
	const s = cookie ? await d.sealer.open<Session>("session", cookie, d.now()) : null;
	return s && cookie && (await userExists(d, s.uid)) ? { session: s, raw: cookie } : null;
};
