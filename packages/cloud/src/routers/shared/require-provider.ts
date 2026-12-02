import type { MiddlewareHandler } from "hono";
import { isProviderName } from "../../externals/identity-provider/identity-provider.ts";
import type { Deps } from "../../shared/deps.ts";
import { Refusal } from "../../shared/errors.ts";
import { callbackMethod } from "../../workflows/shared/concerns/sign-in-state.concern.ts";
import type { AppEnv } from "./require-api-token.ts";

/** Answers 404 for a provider that is unknown or has no secrets, before anything else about the request is read. */
export const requireProvider =
	(d: Deps, callback?: "GET" | "POST"): MiddlewareHandler<AppEnv> =>
	async (c, next) => {
		const name = c.req.param("provider");
		if (!isProviderName(name) || !d.providers[name] || (callback && callbackMethod(name) !== callback)) throw new Refusal(404, "not_found");
		c.set("provider", name);
		await next();
	};
