import { createLocalJWKSet, jwtVerify, SignJWT, importJWK } from "jose";
import { describe, expect, it } from "vitest";
import { BASE, forge, privateJwk, type World, world } from "./harness.ts";

async function verifyWithJose(w: World, token: string, audience: string) {
	const jwks = await (await w.call("GET", "/.well-known/jwks.json")).json();
	const { payload, protectedHeader } = await jwtVerify(token, createLocalJWKSet(jwks), { issuer: BASE, audience, algorithms: ["EdDSA"], currentDate: w.clock.t });
	return { payload, protectedHeader };
}

describe("tokens", () => {
	it("gives an access token for the api that jose verifies against the published keys", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { refresh, deviceId } = await w.signIn("ada");
		const token = await w.access(refresh);
		const { payload, protectedHeader } = await verifyWithJose(w, token, "api");
		expect(protectedHeader).toMatchObject({ alg: "EdDSA", kid: "k1" });
		expect(payload).toMatchObject({ iss: BASE, dev: deviceId, kind: "desktop", aud: "api" });
		expect(payload.exp! - payload.iat!).toBe(15 * 60);
		const [user] = (await w.pg.query<{ user_id: string }>("SELECT user_id FROM devices WHERE id = $1", [deviceId])).rows;
		expect(payload.sub).toBe(user!.user_id);
	});

	it("signs a token whose header and claims read as the plan says, by hand and with jose against the public keys", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { refresh, deviceId } = await w.signIn("ada");
		const token = await w.access(refresh);
		const [h, p] = token.split(".");
		const header = JSON.parse(Buffer.from(h!, "base64url").toString());
		const claims = JSON.parse(Buffer.from(p!, "base64url").toString());
		expect(header).toEqual({ alg: "EdDSA", typ: "JWT", kid: "k1" });
		expect(Object.keys(claims).sort()).toEqual(["aud", "dev", "exp", "iat", "iss", "kind", "sub"]);
		expect(claims).toMatchObject({ iss: BASE, aud: "api", dev: deviceId, kind: "desktop", iat: Math.floor(w.clock.t.getTime() / 1000) });
		expect(claims.exp - claims.iat).toBe(900);
		const jwks = (await (await w.call("GET", "/.well-known/jwks.json")).json()) as { keys: Record<string, unknown>[] };
		expect(jwks.keys).toEqual([{ kty: "OKP", crv: "Ed25519", x: w.jwks[0]!.x, kid: "k1", alg: "EdDSA", use: "sig" }]);
		const { payload } = await jwtVerify(token, createLocalJWKSet(jwks as never), { issuer: BASE, audience: "api", algorithms: ["EdDSA"], currentDate: w.clock.t });
		expect(payload).toEqual(claims);
	});

	it("gives an access token for a machine the account owns", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { refresh } = await w.signIn("ada");
		expect((await w.putMachine(await w.access(refresh), "host-1")).status).toBe(204);
		const { payload } = await verifyWithJose(w, await w.access(refresh, "host-1"), "host-1");
		expect(payload.aud).toBe("host-1");
	});

	it("refuses a token for a machine the account doesn't own", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		const ada = await w.signIn("ada");
		const bob = await w.signIn("bob");
		await w.putMachine(await w.access(bob.refresh), "bobs-host");
		const res = await w.call("POST", "/token", { body: { refresh_token: ada.refresh, audience: "bobs-host" } });
		expect(res.status).toBe(403);
		const unknown = await w.call("POST", "/token", { body: { refresh_token: ada.refresh, audience: "no-such-host" } });
		expect(unknown.status).toBe(403);
	});

	it("refuses a refresh token it never issued", async () => {
		const w = await world();
		const res = await w.call("POST", "/token", { body: { refresh_token: "x".repeat(43), audience: "api" } });
		expect(res.status).toBe(401);
	});

	it("marks when the device last refreshed", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { refresh, deviceId } = await w.signIn("ada");
		w.advance(3600);
		await w.access(refresh);
		const [row] = (await w.pg.query<{ last_seen_at: Date }>("SELECT last_seen_at FROM devices WHERE id = $1", [deviceId])).rows;
		expect(row!.last_seen_at.toISOString()).toBe(w.clock.t.toISOString());
	});

	it("publishes every key but signs with the first, so a key can rotate", async () => {
		const next = await privateJwk("k2");
		const old = await privateJwk("k1");
		const w = await world({ keys: [next, old] });
		w.github.add("ada", 1);
		const { refresh } = await w.signIn("ada");
		const jwks = (await (await w.call("GET", "/.well-known/jwks.json")).json()) as { keys: Record<string, unknown>[] };
		expect(jwks.keys.map((k) => k.kid)).toEqual(["k2", "k1"]);
		expect(jwks.keys.every((k) => !("d" in k))).toBe(true);
		const { protectedHeader } = await verifyWithJose(w, await w.access(refresh), "api");
		expect(protectedHeader.kid).toBe("k2");
		const claims = JSON.parse(Buffer.from((await w.access(refresh)).split(".")[1]!, "base64url").toString());
		const oldToken = await new SignJWT(claims).setProtectedHeader({ alg: "EdDSA", kid: "k1" }).sign(await importJWK({ ...old, kid: undefined }, "EdDSA"));
		await expect(verifyWithJose(w, oldToken, "api")).resolves.toBeTruthy();
		expect((await w.call("GET", "/devices", { token: oldToken })).status).toBe(200);
	});
});

describe("access tokens on the api's own endpoints", () => {
	async function signedIn() {
		const w = await world();
		w.github.add("ada", 1);
		const { refresh, deviceId } = await w.signIn("ada");
		const token = await w.access(refresh);
		const claims = JSON.parse(Buffer.from(token.split(".")[1]!, "base64url").toString());
		return { w, refresh, deviceId, token, claims };
	}

	it("accepts its own access token", async () => {
		const { w, token } = await signedIn();
		expect((await w.call("GET", "/devices", { token })).status).toBe(200);
	});

	it("refuses a request without a token", async () => {
		const { w } = await signedIn();
		expect((await w.call("GET", "/devices")).status).toBe(401);
	});

	it("refuses an unsigned token with alg none", async () => {
		const { w, claims } = await signedIn();
		const token = forge({ alg: "none", kid: "k1" }, claims);
		expect((await w.call("GET", "/devices", { token })).status).toBe(401);
	});

	it("refuses an HS256 token keyed with the published public key", async () => {
		const { w, claims } = await signedIn();
		const unsigned = forge({ alg: "HS256", kid: "k1" }, claims).slice(0, -1);
		const key = await crypto.subtle.importKey("raw", Buffer.from(w.jwks[0]!.x!, "base64url"), { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
		const mac = Buffer.from(await crypto.subtle.sign("HMAC", key, new TextEncoder().encode(unsigned))).toString("base64url");
		expect((await w.call("GET", "/devices", { token: `${unsigned}.${mac}` })).status).toBe(401);
	});

	it("refuses a token whose kid it doesn't know, even signed by its own key", async () => {
		const { w, claims } = await signedIn();
		const token = await new SignJWT(claims).setProtectedHeader({ alg: "EdDSA", kid: "k9" }).sign(await importJWK({ ...w.jwks[0]!, kid: undefined }, "EdDSA"));
		expect((await w.call("GET", "/devices", { token })).status).toBe(401);
	});

	it("refuses a token signed by another key under a known kid", async () => {
		const { w, claims } = await signedIn();
		const stranger = await privateJwk("k1");
		const token = await new SignJWT(claims).setProtectedHeader({ alg: "EdDSA", kid: "k1" }).sign(await importJWK({ ...stranger, kid: undefined }, "EdDSA"));
		expect((await w.call("GET", "/devices", { token })).status).toBe(401);
	});

	it("refuses a token another issuer signed with the same key", async () => {
		const { w, claims } = await signedIn();
		const token = await new SignJWT({ ...claims, iss: "https://elsewhere.test" })
			.setProtectedHeader({ alg: "EdDSA", kid: "k1" })
			.sign(await importJWK({ ...w.jwks[0]!, kid: undefined }, "EdDSA"));
		expect((await w.call("GET", "/devices", { token })).status).toBe(401);
	});

	it("refuses a token for a machine", async () => {
		const { w, refresh, token } = await signedIn();
		await w.putMachine(token, "host-1");
		const hostToken = await w.access(refresh, "host-1");
		expect((await w.call("GET", "/devices", { token: hostToken })).status).toBe(401);
	});

	it("refuses a token after its 15 minutes", async () => {
		const { w, token } = await signedIn();
		w.advance(15 * 60);
		expect((await w.call("GET", "/devices", { token })).status).toBe(401);
	});

	it("issues and accepts tokens as the api origin on every host the api serves", async () => {
		const w = await world({ apiOrigin: BASE });
		w.github.add("ada", 1);
		const { refresh } = await w.signIn("ada");
		const res = await w.call("POST", "/token", { base: "https://app.test", body: { refresh_token: refresh, audience: "api" } });
		const token = ((await res.json()) as { access_token: string }).access_token;
		expect((await verifyWithJose(w, token, "api")).payload.iss).toBe(BASE);
		expect((await w.call("GET", "/devices", { token })).status).toBe(200);
		expect((await w.call("GET", "/devices", { base: "https://app.test", token })).status).toBe(200);
	});
});
