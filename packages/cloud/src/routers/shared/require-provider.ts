import type { MiddlewareHandler } from "hono";
import type { Deps } from "../../shared/deps.ts";
import { Refusal } from "../../shared/errors.ts";
import { identityProvider } from "../../workflows/shared/concerns/identity-provider.concern.ts";
import type { AppEnv } from "./require-api-token.ts";

export const requireProvider =
	(d: Deps, callback?: "GET" | "POST"): MiddlewareHandler<AppEnv> =>
	async (c, next) => {
		const { name, provider } = identityProvider(d, c.req.param("provider"));
		if (callback && provider.callbackMethod !== callback) throw new Refusal(404, "not_found");
		c.set("provider", name);
		await next();
	};
