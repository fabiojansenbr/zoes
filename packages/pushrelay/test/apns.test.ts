import { describe, expect, it } from "vitest";
import { apns, parseKey } from "../src/apns.ts";
import { fakeAPNs, go, p8, verifyJWT } from "./fake.ts";

describe("apns", () => {
	it("the JWT is ES256 with a raw signature verifiable with the public key", async () => {
		const { pem, publicKey } = await p8();
		const c = apns({ keyId: "ABC123DEFG", teamId: "TEAM123456", key: await parseKey(pem), now: () => 1761300000_000 });
		const { head, claims } = await verifyJWT(await c.token(), publicKey);
		expect(head).toEqual({ alg: "ES256", kid: "ABC123DEFG" });
		expect(claims).toEqual({ iss: "TEAM123456", iat: 1761300000 });
	});

	it("the JWT carries the same header and claims, byte for byte, as the Go relay's", async () => {
		const pub = await crypto.subtle.importKey("spki", Uint8Array.from(atob(go.publicKey!), (c) => c.charCodeAt(0)), { name: "ECDSA", namedCurve: "P-256" }, false, ["verify"]);
		await verifyJWT(go.jwt!, pub);
		const c = apns({ keyId: "ABC123DEFG", teamId: "TEAM123456", key: await parseKey(go.p8!), now: () => 1761300000_000 });
		const ours = await c.token();
		expect(ours.split(".").slice(0, 2)).toEqual(go.jwt!.split(".").slice(0, 2));
		await verifyJWT(ours, pub);
	});

	it("the JWT is reused for forty minutes then signed anew", async () => {
		const { pem } = await p8();
		let now = 1761300000_000;
		const c = apns({ keyId: "K", teamId: "T", key: await parseKey(pem), now: () => now });
		const first = await c.token();
		now += 39 * 60_000;
		expect(await c.token()).toBe(first);
		now += 60_000;
		expect(await c.token()).not.toBe(first);
	});

	it("a key that is not a p8 is refused", async () => {
		const { pem } = await p8({ name: "Ed25519" });
		for (const bad of ["nope", pem]) await expect(parseKey(bad)).rejects.toThrow();
	});

	it("a send is one POST with the headers APNs reads", async () => {
		const { pem } = await p8();
		const f = fakeAPNs();
		const c = apns({ keyId: "K", teamId: "T", key: await parseKey(pem), fetch: f.fetch, hosts: { development: "https://fake" } });
		const res = await c.send({ token: "beef", env: "development", topic: "dev.mingo.anywhere", pushType: "alert", priority: 10,
			expiration: 1761303600, collapseId: "c1", payload: '{"aps":{}}' });
		expect(res.status).toBe(200);
		const [p] = f.pushes;
		expect(p!.url).toBe("https://fake/3/device/beef");
		expect(p!.body).toBe('{"aps":{}}');
		const h = p!.headers;
		expect([h.get("apns-topic"), h.get("apns-push-type"), h.get("apns-priority"), h.get("apns-expiration"), h.get("apns-collapse-id")])
			.toEqual(["dev.mingo.anywhere", "alert", "10", "1761303600", "c1"]);
		expect(h.get("authorization")).toMatch(/^bearer /);
		const id = h.get("apns-id")!;
		expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
		expect(res.id).toBe(id);
	});

	it("the production and development hosts are Apple's", async () => {
		const { pem } = await p8();
		const f = fakeAPNs();
		const c = apns({ keyId: "K", teamId: "T", key: await parseKey(pem), fetch: f.fetch });
		for (const env of ["production", "development"]) await c.send({ token: "t", env, topic: "x", pushType: "alert", priority: 10, expiration: 0, payload: "{}" });
		expect(f.pushes.map((p) => p.url)).toEqual(["https://api.push.apple.com/3/device/t", "https://api.sandbox.push.apple.com/3/device/t"]);
		await expect(c.send({ token: "t", env: "staging", topic: "x", pushType: "alert", priority: 10, expiration: 0, payload: "{}" })).rejects.toThrow();
	});

	it("an expired provider token is signed anew on the next send", async () => {
		const { pem } = await p8();
		const f = fakeAPNs();
		f.answer = (n) => (n === 1 ? [403, "ExpiredProviderToken"] : [200, ""]);
		let now = 1761300000_000;
		const c = apns({ keyId: "K", teamId: "T", key: await parseKey(pem), fetch: f.fetch, now: () => now, hosts: { production: "https://fake" } });
		const push = { token: "t", env: "production", topic: "x", pushType: "alert", priority: 10, expiration: 0, payload: "{}" };
		expect(await c.send(push)).toMatchObject({ status: 403, reason: "ExpiredProviderToken" });
		now += 1000;
		await c.send(push);
		const auths = f.pushes.map((p) => p.headers.get("authorization"));
		expect(auths).toHaveLength(2);
		expect(auths[0]).not.toBe(auths[1]);
	});
});
