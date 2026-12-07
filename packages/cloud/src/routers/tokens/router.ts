import { Hono } from "hono";
import { z } from "zod";
import type { Deps } from "../../shared/deps.ts";
import { IssueAccessUseCase } from "../../workflows/tokens/issue-access/usecase.ts";
import { issuer } from "../shared/origin.ts";
import type { AppEnv } from "../shared/require-api-token.ts";
import { secret, valid } from "../shared/validate.ts";

export function tokensRouter(d: Deps) {
	const router = new Hono<AppEnv>();

	router.post("/token", valid("json", z.object({ refresh_token: secret, audience: z.string().min(1).max(128) })), async (c) => {
		const { refresh_token, audience } = c.req.valid("json");
		return c.json(await new IssueAccessUseCase(d).execute({ issuer: issuer(d, c.req.url), refreshToken: refresh_token, audience }));
	});

	return router;
}
