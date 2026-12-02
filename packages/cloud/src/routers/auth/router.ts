import { Hono } from "hono";
import { getCookie, setCookie } from "hono/cookie";
import { z } from "zod";
import type { Deps } from "../../shared/deps.ts";
import { ExchangeCodeUseCase } from "../../workflows/auth/exchange-code/usecase.ts";
import { HandleGithubCallbackUseCase } from "../../workflows/auth/handle-github-callback/usecase.ts";
import { StartAppSignInUseCase } from "../../workflows/auth/start-app-sign-in/usecase.ts";
import { SESSION_TTL_SECONDS } from "../../workflows/shared/concerns/session.concern.ts";
import { GITHUB_CALLBACK_PATH } from "../../workflows/shared/concerns/sign-in-state.concern.ts";
import { origin } from "../shared/origin.ts";
import type { AppEnv } from "../shared/require-api-token.ts";
import { cookieOptions, NONCE_COOKIE, SESSION_COOKIE } from "../shared/session.ts";
import { kind, name, secret, valid } from "../shared/validate.ts";

export function authRouter(d: Deps) {
	const router = new Hono<AppEnv>();

	router.get("/auth/github", valid("query", z.object({ kind, name, challenge: z.string().regex(/^[A-Za-z0-9_-]{43}$/) })), async (c) =>
		c.redirect(await new StartAppSignInUseCase(d).execute({ origin: origin(c.req.url), ...c.req.valid("query") }), 302),
	);

	router.get(GITHUB_CALLBACK_PATH, valid("query", z.object({ code: z.string().min(1), state: z.string().min(1) })), async (c) => {
		const { code, state } = c.req.valid("query");
		const landing = await new HandleGithubCallbackUseCase(d).execute({ origin: origin(c.req.url), code, state, nonce: getCookie(c, NONCE_COOKIE) });
		if (landing.flow === "app") return c.redirect(landing.location, 302);
		setCookie(c, SESSION_COOKIE, landing.session, cookieOptions("/device", SESSION_TTL_SECONDS));
		setCookie(c, NONCE_COOKIE, "", cookieOptions(GITHUB_CALLBACK_PATH, 0));
		return c.redirect(landing.code ? `/device?code=${landing.code}` : "/device", 302);
	});

	router.post("/auth/exchange", valid("json", z.object({ code: secret, code_verifier: z.string().regex(/^[A-Za-z0-9._~-]{43,128}$/) })), async (c) => {
		const { code, code_verifier } = c.req.valid("json");
		return c.json(await new ExchangeCodeUseCase(d).execute({ code, verifier: code_verifier }));
	});

	return router;
}
