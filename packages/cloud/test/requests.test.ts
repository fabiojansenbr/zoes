import { describe, expect, it } from "vitest";
import { world } from "./harness.ts";

describe("malformed requests", () => {
	it("answers invalid_request to a body that isn't JSON", async () => {
		const w = await world();
		const res = await w.call("POST", "/token", { raw: { body: "{", contentType: "application/json" } });
		expect(res.status).toBe(400);
		expect(await res.json()).toEqual({ error: "invalid_request" });
	});

	it("answers invalid_request to JSON sent without a JSON content type", async () => {
		const w = await world();
		const res = await w.call("POST", "/device/code", { raw: { body: JSON.stringify({ kind: "desktop", name: "x" }) } });
		expect(res.status).toBe(400);
		expect(await res.json()).toEqual({ error: "invalid_request" });
	});

	it("answers not_found to a route it doesn't have", async () => {
		const w = await world();
		const res = await w.call("GET", "/nope");
		expect(res.status).toBe(404);
		expect(await res.json()).toEqual({ error: "not_found" });
	});
});
