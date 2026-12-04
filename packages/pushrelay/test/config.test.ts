import { describe, expect, it } from "vitest";
import { configure } from "../src/config.ts";
import { memoryLimits, p8 } from "./fake.ts";

async function base() {
	const key = btoa(String.fromCharCode(...new Uint8Array(32)));
	return { APNS_KEY_P8: (await p8()).pem, APNS_KEY_ID: "K", APNS_TEAM_ID: "T", SEAL_KEY: key, MAC_KEY: key };
}

describe("config", () => {
	it("the relay configures from its environment", async () => {
		const env = await base();
		expect((await configure(env, memoryLimits())).bundles).toEqual(["dev.mingo.anywhere"]);
		await expect(configure({ ...env, MAC_KEY: "short" }, memoryLimits())).rejects.toThrow("MAC_KEY");
		await expect(configure({ ...env, APNS_KEY_P8: "nope" }, memoryLimits())).rejects.toThrow("APNS_KEY_P8");
		await expect(configure({ ...env, APNS_TEAM_ID: "" }, memoryLimits())).rejects.toThrow("APNS_TEAM_ID");
	});

	it("the bundles the relay pushes to come from BUNDLE_IDS or the old BUNDLE_ID", async () => {
		const env = await base();
		const cases: [string, string, string[]][] = [
			["a.b, a.b.dev", "", ["a.b", "a.b.dev"]],
			["a.b.dev", "a.b", ["a.b.dev"]],
			["", "a.b", ["a.b"]],
			[" , a.b ,, ", "", ["a.b"]],
			["", "", ["dev.mingo.anywhere"]],
		];
		for (const [ids, id, want] of cases) {
			expect((await configure({ ...env, BUNDLE_IDS: ids, BUNDLE_ID: id }, memoryLimits())).bundles, `${ids}|${id}`).toEqual(want);
		}
	});
});
