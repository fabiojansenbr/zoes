import { type Context, Hono } from "hono";
import { setCookie } from "hono/cookie";
import { z } from "zod";
import type { Deps } from "../../shared/deps.ts";
import { Refusal } from "../../shared/errors.ts";
import { CODE_TTL_SECONDS } from "../../shared/time.ts";
import { StartWebSignInUseCase } from "../../workflows/auth/start-web-sign-in/usecase.ts";
import { ApproveDeviceUseCase } from "../../workflows/device-login/approve/usecase.ts";
import { DenyDeviceUseCase } from "../../workflows/device-login/deny/usecase.ts";
import { FindPendingDeviceUseCase } from "../../workflows/device-login/find-pending/usecase.ts";
import { PollDeviceLoginUseCase } from "../../workflows/device-login/poll/usecase.ts";
import { StartDeviceLoginUseCase } from "../../workflows/device-login/start/usecase.ts";
import { normalizeUserCode } from "../../workflows/shared/concerns/user-code.concern.ts";
import { GITHUB_CALLBACK_PATH } from "../../workflows/shared/concerns/sign-in-state.concern.ts";
import { origin } from "../shared/origin.ts";
import type { AppEnv } from "../shared/require-api-token.ts";
import { cookieOptions, NONCE_COOKIE, readSession, SESSION_COOKIE } from "../shared/session.ts";
import { name, secret, valid } from "../shared/validate.ts";
import { approvalForm, codeForm, DENIED, escapeHtml, EXPIRED_CODE, page, switchForm, TOO_MANY_TRIES, WRONG_CODE } from "./pages.ts";

type Status = 200 | 403 | 404 | 410 | 429;

const html = (c: Context<AppEnv>, body: string, status: Status = 200) => {
	c.header("X-Frame-Options", "DENY");
	c.header("Content-Security-Policy", "default-src 'none'; form-action 'self'");
	return c.html(body, status);
};

const FAILURES = { wrong: [WRONG_CODE, 404], expired: [EXPIRED_CODE, 410] } as const;

/** A 429 is the only refusal these pages answer themselves; they show it as a page, not as JSON. */
async function unlessOutOfTries<T>(run: () => Promise<T>): Promise<T | null> {
	try {
		return await run();
	} catch (e) {
		if (e instanceof Refusal && e.status === 429) return null;
		throw e;
	}
}

const clientIp = (c: Context<AppEnv>) => c.req.header("CF-Connecting-IP") ?? null;

/** A form POST counts only with the csrf token that goes with its session. */
async function checkedPost(d: Deps, c: Context<AppEnv>) {
	const signedIn = await readSession(d, c);
	const form = await c.req.parseBody().catch(() => ({}) as Record<string, unknown>);
	const csrf = form.csrf;
	if (!signedIn || typeof csrf !== "string" || !(await d.sealer.check("csrf", signedIn.raw, csrf))) return null;
	return { signedIn, csrf, code: typeof form.user_code === "string" ? form.user_code : undefined };
}

export function deviceLoginRouter(d: Deps) {
	const router = new Hono<AppEnv>();

	router.post("/device/code", valid("json", z.object({ kind: z.literal("desktop"), name })), async (c) =>
		c.json(await new StartDeviceLoginUseCase(d).execute({ origin: origin(c.req.url), name: c.req.valid("json").name })),
	);

	router.post("/device/token", valid("json", z.object({ device_code: secret })), async (c) =>
		c.json(await new PollDeviceLoginUseCase(d).execute({ deviceCode: c.req.valid("json").device_code })),
	);

	router.get("/device", async (c) => {
		const signedIn = await readSession(d, c);
		const raw = c.req.query("code");
		if (!signedIn) {
			const { url, nonce } = await new StartWebSignInUseCase(d).execute({ origin: origin(c.req.url), code: raw, selectAccount: c.req.query("switch") !== undefined });
			setCookie(c, NONCE_COOKIE, nonce, cookieOptions(GITHUB_CALLBACK_PATH, CODE_TTL_SECONDS));
			return c.redirect(url, 302);
		}
		const csrf = await d.sealer.mac("csrf", signedIn.raw);
		const show = (body: string, status?: Status) => html(c, page(signedIn.session.login, body + switchForm(normalizeUserCode(raw), csrf)), status);
		if (raw === undefined) return show(codeForm());
		const found = await unlessOutOfTries(() => new FindPendingDeviceUseCase(d).execute({ code: raw, userId: signedIn.session.uid, ip: clientIp(c) }));
		if (!found) return show(TOO_MANY_TRIES, 429);
		if (found.state !== "pending") return show(FAILURES[found.state][0] + codeForm(), FAILURES[found.state][1]);
		return html(c, page(signedIn.session.login, approvalForm(found, csrf) + switchForm(found.userCode, csrf)));
	});

	router.post("/device", async (c) => {
		const posted = await checkedPost(d, c);
		if (!posted) return html(c, page(null, "<p>This page expired. Open the link again.</p>"), 403);
		const { signedIn, csrf, code } = posted;
		const show = (body: string, status?: Status) => html(c, page(signedIn.session.login, body), status);
		const approved = await unlessOutOfTries(() => new ApproveDeviceUseCase(d).execute({ code, userId: signedIn.session.uid, ip: clientIp(c) }));
		if (!approved) return show(TOO_MANY_TRIES + switchForm(normalizeUserCode(code), csrf), 429);
		if (approved.state !== "approved") return show(FAILURES[approved.state][0] + codeForm() + switchForm(null, csrf), FAILURES[approved.state][1]);
		return show(`<p><strong>${escapeHtml(approved.name)}</strong> is signed in. You can close this page.</p>`);
	});

	router.post("/device/deny", async (c) => {
		const posted = await checkedPost(d, c);
		if (!posted) return html(c, page(null, "<p>This page expired. Open the link again.</p>"), 403);
		const { signedIn, csrf, code } = posted;
		const show = (body: string, status?: Status) => html(c, page(signedIn.session.login, body), status);
		const denied = await unlessOutOfTries(() => new DenyDeviceUseCase(d).execute({ code, userId: signedIn.session.uid, ip: clientIp(c) }));
		if (!denied) return show(TOO_MANY_TRIES + switchForm(normalizeUserCode(code), csrf), 429);
		if (denied.state !== "denied") return show(FAILURES[denied.state][0] + codeForm() + switchForm(null, csrf), FAILURES[denied.state][1]);
		return show(DENIED);
	});

	router.post("/device/switch", async (c) => {
		const posted = await checkedPost(d, c);
		if (!posted) return html(c, page(null, "<p>This page expired. Open the link again.</p>"), 403);
		setCookie(c, SESSION_COOKIE, "", cookieOptions("/device", 0));
		const code = normalizeUserCode(posted.code);
		// The same GitHub login would sign the same account straight back in, so the next sign-in asks which one.
		// A redirect chain that began at a form post must stay within form-action 'self', and the next hop leaves for GitHub, so this answers with a page.
		const next = code ? `/device?code=${code}&switch=1` : "/device?switch=1";
		return html(c, page(null, `<meta http-equiv="refresh" content="0;url=${next}"><p><a href="${next}">Continue</a></p>`));
	});

	return router;
}
