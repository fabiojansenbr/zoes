import { Hono } from "hono";
import { z } from "zod";
import type { Deps } from "../../shared/deps.ts";
import { Refusal } from "../../shared/errors.ts";
import { ListDevicesUseCase } from "../../workflows/devices/list-devices/usecase.ts";
import { RevokeDeviceUseCase } from "../../workflows/devices/revoke-device/usecase.ts";
import { type AppEnv, requireApiToken } from "../shared/require-api-token.ts";

export function devicesRouter(d: Deps) {
	const router = new Hono<AppEnv>();
	const auth = requireApiToken(d);

	router.get("/devices", auth, async (c) => c.json({ devices: await new ListDevicesUseCase(d).execute({ claims: c.get("claims") }) }));

	router.delete("/devices/:id", auth, async (c) => {
		const deviceId = c.req.param("id");
		if (!z.uuid().safeParse(deviceId).success) throw new Refusal(404, "not_found");
		await new RevokeDeviceUseCase(d).execute({ claims: c.get("claims"), deviceId });
		return c.body(null, 204);
	});

	return router;
}
