import { Hono } from "hono";
import type { Deps } from "../../shared/deps.ts";
import { DeleteAccountUseCase } from "../../workflows/account/delete/usecase.ts";
import { GetAccountUseCase } from "../../workflows/account/get/usecase.ts";
import { type AppEnv, requireApiToken } from "../shared/require-api-token.ts";

export function accountRouter(d: Deps) {
	const router = new Hono<AppEnv>();
	const auth = requireApiToken(d);

	router.get("/account", auth, async (c) => c.json(await new GetAccountUseCase(d).execute({ claims: c.get("claims") })));

	router.delete("/account", auth, async (c) => {
		await new DeleteAccountUseCase(d).execute({ claims: c.get("claims") });
		return c.body(null, 204);
	});

	return router;
}
