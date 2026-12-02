import { zValidator } from "@hono/zod-validator";
import { type Context, Hono, type MiddlewareHandler } from "hono";
import { getCookie, setCookie } from "hono/cookie";
import { HTTPException } from "hono/http-exception";
import { z } from "zod";
import { deviceIsLive, issueAccess, listDevices, listMachines, reportMachine, revokeDevice } from "./account.ts";
import { type Deps, CODE_TTL_SECONDS, Refusal } from "./deps.ts";
import { approvalForm, approveDevice, codeForm, escapeHtml, normalizeUserCode, page, pendingDevice, pollDeviceLogin, startDeviceLogin } from "./device.ts";
import { API_AUDIENCE, type Claims, verifyAccess } from "./jwt.ts";
import { appSignInUrl, exchangeCode, githubCallback, type Session, SESSION_TTL_SECONDS, webSignIn } from "./signin.ts";

export type { Deps } from "./deps.ts";

const SESSION_COOKIE = "zoes_session";
const NONCE_COOKIE = "zoes_oauth";
const CALLBACK_PATH = "/auth/github/callback";

type AppEnv = { Variables: { claims: Claims } };

const kind = z.enum(["desktop", "phone"]);
const name = z
	.string()
	.trim()
	.min(1)
	.max(100)
	.regex(/^[^\p{Cc}\u061C\u200E\u200F\u2028\u2029\u202A-\u202E\u2066-\u2069]+$/u);
const secret = z.string().min(1).max(64);

const valid = <T extends z.ZodType>(target: "json" | "query", schema: T) =>
	zValidator(target, schema, (result, c) => {
		if (!result.success) return c.json({ error: "invalid_request" }, 400);
	});

const cookieOptions = (path: string, maxAge: number) => ({ path, maxAge, httpOnly: true, secure: true, sameSite: "Lax" as const });

const origin = (url: string) => new URL(url).origin;

const NO_SUCH_CODE = `<p>No device is waiting for that code. It may have expired.</p>`;

export function createApp(d: Deps) {
	const app = new Hono<AppEnv>();

	app.onError((err, c) => {
		if (err instanceof Refusal) return c.json({ error: err.code }, err.status);
		// hono/validator throws a 400 for a body it can't parse, before the schema's hook runs.
		if (err instanceof HTTPException && err.status === 400) return c.json({ error: "invalid_request" }, 400);
		throw err;
	});

	app.use("*", async (c, next) => {
		await next();
		c.header("Cache-Control", c.res.headers.get("Cache-Control") ?? "no-store");
	});

	const requireApiToken: MiddlewareHandler<AppEnv> = async (c, next) => {
		const [scheme, token] = (c.req.header("Authorization") ?? "").split(" ");
		const claims = scheme === "Bearer" && token ? await verifyAccess(d.keys, token, { iss: origin(c.req.url), aud: API_AUDIENCE, now: d.now() }) : null;
		if (!claims || !(await deviceIsLive(d, claims))) throw new Refusal(401, "invalid_token");
		c.set("claims", claims);
		await next();
	};

	const session = async (cookie: string | undefined): Promise<{ session: Session; raw: string } | null> => {
		const s = cookie ? await d.sealer.open<Session>("session", cookie, d.now()) : null;
		return s && cookie ? { session: s, raw: cookie } : null;
	};

	const html = (c: Context<AppEnv>, body: string, status: 200 | 403 | 404 = 200) => {
		c.header("X-Frame-Options", "DENY");
		c.header("Content-Security-Policy", "default-src 'none'; form-action 'self'");
		return c.html(body, status);
	};

	app.get("/.well-known/jwks.json", (c) => {
		c.header("Cache-Control", "public, max-age=300");
		return c.json(d.keys.jwks);
	});

	app.get("/auth/github", valid("query", z.object({ kind, name, challenge: z.string().regex(/^[A-Za-z0-9_-]{43}$/) })), async (c) =>
		c.redirect(await appSignInUrl(d, origin(c.req.url), c.req.valid("query")), 302),
	);

	app.get(CALLBACK_PATH, valid("query", z.object({ code: z.string().min(1), state: z.string().min(1) })), async (c) => {
		const { code, state } = c.req.valid("query");
		const landing = await githubCallback(d, origin(c.req.url), { code, state, nonce: getCookie(c, NONCE_COOKIE) });
		if (landing.flow === "app") return c.redirect(landing.location, 302);
		setCookie(c, SESSION_COOKIE, landing.session, cookieOptions("/device", SESSION_TTL_SECONDS));
		setCookie(c, NONCE_COOKIE, "", cookieOptions(CALLBACK_PATH, 0));
		return c.redirect(landing.code ? `/device?code=${landing.code}` : "/device", 302);
	});

	app.post("/auth/exchange", valid("json", z.object({ code: secret, code_verifier: z.string().regex(/^[A-Za-z0-9._~-]{43,128}$/) })), async (c) => {
		const { code, code_verifier } = c.req.valid("json");
		return c.json(await exchangeCode(d, code, code_verifier));
	});

	app.post("/token", valid("json", z.object({ refresh_token: secret, audience: z.string().min(1).max(128) })), async (c) => {
		const { refresh_token, audience } = c.req.valid("json");
		return c.json(await issueAccess(d, origin(c.req.url), refresh_token, audience));
	});

	app.post("/device/code", valid("json", z.object({ kind: z.literal("desktop"), name })), async (c) =>
		c.json(await startDeviceLogin(d, origin(c.req.url), c.req.valid("json").name)),
	);

	app.post("/device/token", valid("json", z.object({ device_code: secret })), async (c) => c.json(await pollDeviceLogin(d, c.req.valid("json").device_code)));

	app.get("/device", async (c) => {
		const signedIn = await session(getCookie(c, SESSION_COOKIE));
		const raw = c.req.query("code");
		if (!signedIn) {
			const { url, nonce } = await webSignIn(d, origin(c.req.url), normalizeUserCode(raw));
			setCookie(c, NONCE_COOKIE, nonce, cookieOptions(CALLBACK_PATH, CODE_TTL_SECONDS));
			return c.redirect(url, 302);
		}
		const who = signedIn.session.login;
		if (raw === undefined) return html(c, page(who, codeForm()));
		const userCode = normalizeUserCode(raw);
		const pending = userCode ? await pendingDevice(d, userCode) : null;
		if (!pending || !userCode) return html(c, page(who, NO_SUCH_CODE + codeForm()), 404);
		return html(c, page(who, approvalForm(pending, userCode, await d.sealer.mac("csrf", signedIn.raw))));
	});

	app.post("/device", async (c) => {
		const signedIn = await session(getCookie(c, SESSION_COOKIE));
		const form = await c.req.parseBody().catch(() => ({}) as Record<string, unknown>);
		const csrf = form.csrf;
		if (!signedIn || typeof csrf !== "string" || !(await d.sealer.check("csrf", signedIn.raw, csrf))) {
			return html(c, page(null, "<p>This page expired. Open the link again.</p>"), 403);
		}
		const userCode = normalizeUserCode(typeof form.user_code === "string" ? form.user_code : undefined);
		const approved = userCode ? await approveDevice(d, signedIn.session, userCode) : null;
		const who = signedIn.session.login;
		if (!approved) return html(c, page(who, NO_SUCH_CODE + codeForm()), 404);
		return html(c, page(who, `<p><strong>${escapeHtml(approved.name)}</strong> is signed in. You can close this page.</p>`));
	});

	app.get("/devices", requireApiToken, async (c) => c.json({ devices: await listDevices(d, c.get("claims")) }));

	app.delete("/devices/:id", requireApiToken, async (c) => {
		const id = c.req.param("id");
		if (!z.uuid().safeParse(id).success) throw new Refusal(404, "not_found");
		await revokeDevice(d, c.get("claims"), id);
		return c.body(null, 204);
	});

	app.get("/machines", requireApiToken, async (c) => c.json({ machines: await listMachines(d, c.get("claims")) }));

	app.put(
		"/machines/:hostId",
		requireApiToken,
		valid("json", z.object({ name: z.string().min(1).max(200), public_key: z.string().min(1).max(1024), addresses: z.array(z.string().min(1).max(256)).max(32) })),
		async (c) => {
			const hostId = c.req.param("hostId");
			if (!/^[A-Za-z0-9._-]{1,128}$/.test(hostId) || hostId === API_AUDIENCE) throw new Refusal(400, "invalid_host_id");
			await reportMachine(d, c.get("claims"), hostId, c.req.valid("json"));
			return c.body(null, 204);
		},
	);

	app.notFound((c) => c.json({ error: "not_found" }, 404));

	return app;
}
