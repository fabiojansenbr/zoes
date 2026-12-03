import { type Context, Hono } from "hono";
import { getCookie, setCookie } from "hono/cookie";
import { z } from "zod";
import type { Deps } from "../../shared/deps.ts";
import { ExchangeCodeUseCase } from "../../workflows/auth/exchange-code/usecase.ts";
import { HandleSignInCallbackUseCase } from "../../workflows/auth/handle-sign-in-callback/usecase.ts";
import { StartAppSignInUseCase } from "../../workflows/auth/start-app-sign-in/usecase.ts";
import { SESSION_TTL_SECONDS } from "../../workflows/shared/concerns/session.concern.ts";
import { signInFailedPage } from "../device-login/pages.ts";
import { html, waitingDevice } from "../shared/html-page.ts";
import { origin } from "../shared/origin.ts";
import type { AppEnv } from "../shared/require-api-token.ts";
import { requireProvider } from "../shared/require-provider.ts";
import { cookieOptions, NONCE_COOKIE, nonceCookieOptions, SESSION_COOKIE } from "../shared/session.ts";
import { kind, name, secret, valid } from "../shared/validate.ts";

const callbackFields = { code: z.string().min(1).optional(), error: z.string().max(200).optional(), state: z.string().min(1) };

export function authRouter(d: Deps) {
	const router = new Hono<AppEnv>();

	/** `redirect` is 303 after a POST, so the browser follows it with a GET. */
	async function land(c: Context<AppEnv>, fields: { code?: string; error?: string; state: string; user?: string }, redirect: 302 | 303) {
		const provider = c.get("provider");
		const landing = await new HandleSignInCallbackUseCase(d).execute({
			provider,
			origin: origin(c.req.url),
			code: fields.code,
			error: fields.error,
			state: fields.state,
			nonce: getCookie(c, NONCE_COOKIE),
			profile: fields.user,
		});
		if (landing.flow === "app") return c.redirect(landing.location, redirect);
		if (landing.flow === "failed") {
			setCookie(c, NONCE_COOKIE, "", nonceCookieOptions(d, provider, 0));
			const device = landing.code ? await waitingDevice(d, c, landing.code) : null;
			return html(c, (nonce) => signInFailedPage(nonce, { provider, device, reason: landing.reason, retry: landing.code ? `/device?code=${landing.code}` : "/device" }), 400);
		}
		setCookie(c, SESSION_COOKIE, landing.session, cookieOptions("/device", SESSION_TTL_SECONDS));
		setCookie(c, NONCE_COOKIE, "", nonceCookieOptions(d, provider, 0));
		return c.redirect(landing.code ? `/device?code=${landing.code}` : "/device", redirect);
	}

	router.get("/auth/:provider", requireProvider(d), valid("query", z.object({ kind, name, challenge: z.string().regex(/^[A-Za-z0-9_-]{43}$/) })), async (c) =>
		c.redirect(await new StartAppSignInUseCase(d).execute({ provider: c.get("provider"), origin: origin(c.req.url), ...c.req.valid("query") }), 302),
	);

	router.get("/auth/:provider/callback", requireProvider(d, "GET"), valid("query", z.object(callbackFields)), (c) => land(c, c.req.valid("query"), 302));

	router.post("/auth/:provider/callback", requireProvider(d, "POST"), valid("form", z.object({ ...callbackFields, user: z.string().max(4096).optional() })), (c) =>
		land(c, c.req.valid("form"), 303),
	);

	router.post("/auth/exchange", valid("json", z.object({ code: secret, code_verifier: z.string().regex(/^[A-Za-z0-9._~-]{43,128}$/) })), async (c) => {
		const { code, code_verifier } = c.req.valid("json");
		return c.json(await new ExchangeCodeUseCase(d).execute({ code, verifier: code_verifier }));
	});

	return router;
}
