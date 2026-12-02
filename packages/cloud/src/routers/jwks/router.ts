import { Hono } from "hono";
import type { Deps } from "../../shared/deps.ts";
import type { AppEnv } from "../shared/require-api-token.ts";

export function jwksRouter(d: Deps) {
	const router = new Hono<AppEnv>();

	router.get("/.well-known/jwks.json", (c) => {
		c.header("Cache-Control", "public, max-age=300");
		return c.json(d.keys.jwks);
	});

	return router;
}
