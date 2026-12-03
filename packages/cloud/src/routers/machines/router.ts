import { Hono } from "hono";
import { z } from "zod";
import type { Deps } from "../../shared/deps.ts";
import { Refusal } from "../../shared/errors.ts";
import { ListMachinesUseCase } from "../../workflows/machines/list-machines/usecase.ts";
import { SetRouteUseCase } from "../../workflows/machines/set-route/usecase.ts";
import { ReportMachineUseCase } from "../../workflows/machines/report-machine/usecase.ts";
import { type AppEnv, requireApiToken } from "../shared/require-api-token.ts";
import { hostOs, valid } from "../shared/validate.ts";

export function machinesRouter(d: Deps) {
	const router = new Hono<AppEnv>();
	const auth = requireApiToken(d);

	router.get("/machines", auth, async (c) => c.json(await new ListMachinesUseCase(d).execute({ claims: c.get("claims") })));

	router.put("/machines/:hostId/route", auth, valid("json", z.object({ route: z.enum(["network", "relay"]), from: z.string().min(1).max(128).optional() })), async (c) => {
		const claims = c.get("claims");
		const { route, from } = c.req.valid("json");
		await new SetRouteUseCase(d).execute({ claims, hostId: c.req.param("hostId"), route, from });
		return c.json(await new ListMachinesUseCase(d).execute({ claims }));
	});

	router.put(
		"/machines/:hostId",
		auth,
		valid("json", z.object({ name: z.string().min(1).max(200), public_key: z.string().min(1).max(1024), addresses: z.array(z.string().min(1).max(256)).max(32), os: hostOs.nullish() })),
		async (c) => {
			const hostId = c.req.param("hostId");
			if (!/^[A-Za-z0-9._-]{1,128}$/.test(hostId)) throw new Refusal(400, "invalid_host_id");
			const { name, public_key, addresses, os } = c.req.valid("json");
			await new ReportMachineUseCase(d).execute({ claims: c.get("claims"), hostId, name, publicKey: public_key, addresses, os: os ?? null });
			return c.body(null, 204);
		},
	);

	return router;
}
