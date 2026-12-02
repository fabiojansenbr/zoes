import { type Context, Hono } from "hono";
import { setCookie } from "hono/cookie";
import { z } from "zod";
import { PROVIDER_NAMES } from "../../externals/identity-provider/identity-provider.ts";
import type { Deps } from "../../shared/deps.ts";
import { CODE_TTL_SECONDS } from "../../shared/time.ts";
import { StartWebSignInUseCase } from "../../workflows/auth/start-web-sign-in/usecase.ts";
import { ApproveDeviceUseCase } from "../../workflows/device-login/approve/usecase.ts";
import { FindPendingDeviceUseCase } from "../../workflows/device-login/find-pending/usecase.ts";
import { PollDeviceLoginUseCase } from "../../workflows/device-login/poll/usecase.ts";
import { StartDeviceLoginUseCase } from "../../workflows/device-login/start/usecase.ts";
import { origin } from "../shared/origin.ts";
import type { AppEnv } from "../shared/require-api-token.ts";
import { NONCE_COOKIE, nonceCookieOptions, readSession } from "../shared/session.ts";
import { name, secret, valid } from "../shared/validate.ts";
import { approvalForm, codeForm, escapeHtml, NO_SUCH_CODE, page, providerChoice } from "./pages.ts";

const html = (c: Context<AppEnv>, body: string, status: 200 | 403 | 404 = 200) => {
	c.header("X-Frame-Options", "DENY");
	c.header("Content-Security-Policy", "default-src 'none'; form-action 'self'");
	return c.html(body, status);
};

export function deviceLoginRouter(d: Deps) {
	const router = new Hono<AppEnv>();

	router.post("/device/code", valid("json", z.object({ kind: z.literal("desktop"), name })), async (c) =>
		c.json(await new StartDeviceLoginUseCase(d).execute({ origin: origin(c.req.url), name: c.req.valid("json").name })),
	);

	router.post("/device/token", valid("json", z.object({ device_code: secret })), async (c) =>
		c.json(await new PollDeviceLoginUseCase(d).execute({ deviceCode: c.req.valid("json").device_code })),
	);

	router.get("/device", valid("query", z.object({ provider: z.enum(PROVIDER_NAMES).optional() })), async (c) => {
		const signedIn = await readSession(d, c);
		const raw = c.req.query("code");
		if (!signedIn) {
			const started = await new StartWebSignInUseCase(d).execute({ provider: c.req.valid("query").provider, origin: origin(c.req.url), code: raw });
			if ("choose" in started) return html(c, page(null, providerChoice(started.choose, raw)));
			setCookie(c, NONCE_COOKIE, started.nonce, nonceCookieOptions(d, started.provider, CODE_TTL_SECONDS));
			return c.redirect(started.url, 302);
		}
		const who = signedIn.session;
		if (raw === undefined) return html(c, page(who, codeForm()));
		const pending = await new FindPendingDeviceUseCase(d).execute({ code: raw });
		if (!pending) return html(c, page(who, NO_SUCH_CODE + codeForm()), 404);
		return html(c, page(who, approvalForm(pending, await d.sealer.mac("csrf", signedIn.raw))));
	});

	router.post("/device", async (c) => {
		const signedIn = await readSession(d, c);
		const form = await c.req.parseBody().catch(() => ({}) as Record<string, unknown>);
		const csrf = form.csrf;
		if (!signedIn || typeof csrf !== "string" || !(await d.sealer.check("csrf", signedIn.raw, csrf))) {
			return html(c, page(null, "<p>This page expired. Open the link again.</p>"), 403);
		}
		const code = typeof form.user_code === "string" ? form.user_code : undefined;
		const approved = await new ApproveDeviceUseCase(d).execute({ userId: signedIn.session.uid, code });
		const who = signedIn.session;
		if (!approved) return html(c, page(who, NO_SUCH_CODE + codeForm()), 404);
		return html(c, page(who, `<p><strong>${escapeHtml(approved.name)}</strong> is signed in. You can close this page.</p>`));
	});

	return router;
}
