import type { MiddlewareHandler } from "hono";
import type { ProviderName } from "../../externals/identity-provider/identity-provider.ts";
import type { Deps } from "../../shared/deps.ts";
import { Refusal } from "../../shared/errors.ts";
import { API_AUDIENCE, type Claims, verifyAccess } from "../../shared/jwt.ts";
import { deviceIsLive } from "../../workflows/shared/concerns/device-is-live.concern.ts";
import { issuer } from "./origin.ts";

export type AppEnv = { Variables: { claims: Claims; provider: ProviderName } };

export const requireApiToken =
	(d: Deps): MiddlewareHandler<AppEnv> =>
	async (c, next) => {
		const [scheme, token] = (c.req.header("Authorization") ?? "").split(" ");
		const claims = scheme === "Bearer" && token ? await verifyAccess(d.keys, token, { iss: issuer(d, c.req.url), aud: API_AUDIENCE, now: d.now() }) : null;
		if (!claims || !(await deviceIsLive(d, claims))) throw new Refusal(401, "invalid_token");
		c.set("claims", claims);
		await next();
	};
