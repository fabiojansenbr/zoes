import { type Context, Hono } from "hono";
import { setCookie } from "hono/cookie";
import { z } from "zod";
import { PROVIDER_NAMES } from "../../externals/identity-provider/identity-provider.ts";
import type { Deps } from "../../shared/deps.ts";
import { CODE_TTL_SECONDS } from "../../shared/time.ts";
import { StartWebSignInUseCase } from "../../workflows/auth/start-web-sign-in/usecase.ts";
import { ApproveDeviceUseCase } from "../../workflows/device-login/approve/usecase.ts";
import { DenyDeviceUseCase } from "../../workflows/device-login/deny/usecase.ts";
import { FindPendingDeviceUseCase } from "../../workflows/device-login/find-pending/usecase.ts";
import { PollDeviceLoginUseCase } from "../../workflows/device-login/poll/usecase.ts";
import { StartDeviceLoginUseCase } from "../../workflows/device-login/start/usecase.ts";
import { normalizeUserCode } from "../../workflows/shared/concerns/user-code.concern.ts";
import { clientIp, html, type PageStatus, unlessOutOfTries, waitingDevice } from "../shared/html-page.ts";
import { origin } from "../shared/origin.ts";
import type { AppEnv } from "../shared/require-api-token.ts";
import { cookieOptions, NONCE_COOKIE, nonceCookieOptions, readSession, SESSION_COOKIE } from "../shared/session.ts";
import { name, secret, valid } from "../shared/validate.ts";
import { approvalPage, type CodeProblem, deniedPage, donePage, enterCodePage, expiredCodePage, expiredSessionPage, providerPickPage, requestedAgo, type Signed, switchingPage } from "./pages.ts";

const PROBLEM_STATUS = { wrong: 404, expired: 410, limited: 429 } as const satisfies Record<CodeProblem, PageStatus>;

/** A form POST counts only with the csrf token that goes with its session. */
async function checkedPost(d: Deps, c: Context<AppEnv>) {
	const signedIn = await readSession(d, c);
	const form = await c.req.parseBody().catch(() => ({}) as Record<string, unknown>);
	const csrf = form.csrf;
	if (!signedIn || typeof csrf !== "string" || !(await d.sealer.check("csrf", signedIn.raw, csrf))) return null;
	return { who: { login: signedIn.session.login, csrf } satisfies Signed, userId: signedIn.session.uid, code: typeof form.user_code === "string" ? form.user_code : undefined };
}

export function deviceLoginRouter(d: Deps) {
	const router = new Hono<AppEnv>();

	/** What a code that isn't waiting looks like: a link to an old code gets the full page, a typed code the red boxes. */
	const notWaiting = (c: Context<AppEnv>, who: Signed, problem: CodeProblem, code: string | undefined, typed: boolean) =>
		problem === "expired" && !typed
			? html(c, (nonce) => expiredCodePage(nonce, who, d.appScheme), 410)
			: html(c, (nonce) => enterCodePage(nonce, who, { code, problem }), PROBLEM_STATUS[problem]);

	router.post("/device/code", valid("json", z.object({ kind: z.literal("desktop"), name })), async (c) =>
		c.json(await new StartDeviceLoginUseCase(d).execute({ origin: origin(c.req.url), name: c.req.valid("json").name })),
	);

	router.post("/device/token", valid("json", z.object({ device_code: secret })), async (c) =>
		c.json(await new PollDeviceLoginUseCase(d).execute({ deviceCode: c.req.valid("json").device_code })),
	);

	router.get("/device", valid("query", z.object({ provider: z.enum(PROVIDER_NAMES).optional() })), async (c) => {
		// pocketd only opens links on the api's own site, so its link lands here and moves to the web origin, where the session cookie lives.
		const url = new URL(c.req.url);
		if (d.webOrigin && url.origin !== d.webOrigin) return c.redirect(`${d.webOrigin}${url.pathname}${url.search}`, 302);
		const signedIn = await readSession(d, c);
		const raw = c.req.query("code");
		if (!signedIn) {
			const started = await new StartWebSignInUseCase(d).execute({ provider: c.req.valid("query").provider, origin: origin(c.req.url), code: raw, selectAccount: c.req.query("switch") !== undefined });
			if ("choose" in started) {
				const device = raw === undefined ? null : await waitingDevice(d, c, raw);
				return html(c, (nonce) => providerPickPage(nonce, { providers: started.choose, code: raw, device, switching: c.req.query("switch") !== undefined }));
			}
			setCookie(c, NONCE_COOKIE, started.nonce, nonceCookieOptions(d, started.provider, CODE_TTL_SECONDS));
			return c.redirect(started.url, 302);
		}
		const who = { login: signedIn.session.login, csrf: await d.sealer.mac("csrf", signedIn.raw) };
		if (raw === undefined) return html(c, (nonce) => enterCodePage(nonce, who, {}));
		const found = await unlessOutOfTries(() => new FindPendingDeviceUseCase(d).execute({ code: raw, userId: signedIn.session.uid, ip: clientIp(c) }));
		if (!found) return notWaiting(c, who, "limited", raw, true);
		if (found.state !== "pending") return notWaiting(c, who, found.state, raw, c.req.query("entered") !== undefined);
		return html(c, (nonce) => approvalPage(nonce, who, { ...found, requested: requestedAgo(d.now(), found.requestedAt) }));
	});

	router.post("/device", async (c) => {
		const posted = await checkedPost(d, c);
		if (!posted) return html(c, expiredSessionPage, 403);
		const { who, userId, code } = posted;
		const approved = await unlessOutOfTries(() => new ApproveDeviceUseCase(d).execute({ code, userId, ip: clientIp(c) }));
		if (!approved) return notWaiting(c, who, "limited", code, true);
		if (approved.state !== "approved") return notWaiting(c, who, approved.state, code, false);
		return html(c, (nonce) => donePage(nonce, { login: who.login, device: approved.name, appScheme: d.appScheme }));
	});

	router.post("/device/deny", async (c) => {
		const posted = await checkedPost(d, c);
		if (!posted) return html(c, expiredSessionPage, 403);
		const { who, userId, code } = posted;
		const denied = await unlessOutOfTries(() => new DenyDeviceUseCase(d).execute({ code, userId, ip: clientIp(c) }));
		if (!denied) return notWaiting(c, who, "limited", code, true);
		if (denied.state !== "denied") return notWaiting(c, who, denied.state, code, false);
		return html(c, deniedPage);
	});

	router.post("/device/switch", async (c) => {
		const posted = await checkedPost(d, c);
		if (!posted) return html(c, expiredSessionPage, 403);
		setCookie(c, SESSION_COOKIE, "", cookieOptions("/device", 0));
		const code = normalizeUserCode(posted.code);
		// The same login would sign the same account straight back in, so the next sign-in asks which one.
		// A redirect chain that began at a form post must stay within form-action 'self', and the next hop leaves for the provider, so this answers with a page.
		return html(c, (nonce) => switchingPage(nonce, code ? `/device?code=${code}&switch=1` : "/device?switch=1"));
	});

	return router;
}
