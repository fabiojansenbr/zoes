import { describe, expect, it } from "vitest";
import { b64url, fromB64url, sealer, sign, verify } from "../src/handle.ts";
import { go } from "./fake.ts";


const bytes = (b: number) => new Uint8Array(32).fill(b);
const fromStd = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
const utf8 = (s: string) => new TextEncoder().encode(s);

async function plaintext(handle: string, sealKey: Uint8Array<ArrayBuffer>) {
	const raw = fromB64url(handle)!;
	const key = await crypto.subtle.importKey("raw", sealKey, "AES-GCM", false, ["decrypt"]);
	return new TextDecoder().decode(await crypto.subtle.decrypt({ name: "AES-GCM", iv: raw.slice(0, 12) }, key, raw.slice(12)));
}

describe("handle", () => {
	it("a sealed handle opens to what it sealed", async () => {
		const s = await sealer(bytes(1), bytes(2));
		const want = { t: "abcd", k: "activity", e: "production", b: "dev.mingo.anywhere.dev", x: 1800000000 };
		expect(await s.open(await s.seal(want))).toEqual(want);
	});

	it("a handle tampered with or sealed under other keys does not open", async () => {
		const s = await sealer(bytes(1), bytes(2));
		const h = await s.seal({ t: "abcd", k: "alert", e: "production", x: 1 });
		const other = await sealer(bytes(3), bytes(2));
		const flipped = h.slice(0, h.length / 2) + (h[h.length / 2] === "A" ? "B" : "A") + h.slice(h.length / 2 + 1);
		for (const bad of ["", "!!", "AAAA", flipped, `${h}=`]) expect(await s.open(bad), bad).toBeNull();
		expect(await other.open(h)).toBeNull();
	});

	it("each handle has its own secret and only it signs for it", async () => {
		const s = await sealer(bytes(1), bytes(2));
		const a = await s.seal({ t: "a", k: "alert", e: "production", x: 1 });
		const b = await s.seal({ t: "a", k: "alert", e: "production", x: 1 });
		const [sa, sb] = [await s.secret(a), await s.secret(b)];
		expect(b64url(sa)).not.toBe(b64url(sb));
		const sig = await sign(sa, "100", utf8("{}"));
		expect(await verify(sa, "100", utf8("{}"), sig)).toBe(true);
		for (const [secret, ts, body, signature] of [
			[sb, "100", "{}", sig],
			[sa, "101", "{}", sig],
			[sa, "100", "{ }", sig],
			[sa, "100", "{}", "not base64!"],
		] as const) {
			expect(await verify(secret, ts, utf8(body), signature)).toBe(false);
		}
	});

	it("keys must be 32 bytes", async () => {
		await expect(sealer(new Uint8Array(16), bytes(2))).rejects.toThrow("32 bytes");
	});
});

describe("compatibility with the Go relay", () => {
	it("opens a handle the Go relay sealed and derives the same secret", async () => {
		const s = await sealer(fromStd(go.sealKey!), fromStd(go.macKey!));
		const { v: _, ...want } = go.handleOpens;
		expect(await s.open(go.handle!)).toEqual(want);
		expect(b64url(await s.secret(go.handle!))).toBe(go.handleSecret);
		expect(await s.open(go.legacyHandle!)).toEqual({ t: go.token, k: "alert", e: "production", x: 1800000000 });
		expect(b64url(await s.secret(go.legacyHandle!))).toBe(go.legacySecret);
	});

	it("signs a send as the Go relay and pocketd do", async () => {
		const secret = fromB64url(go.handleSecret!)! as Uint8Array<ArrayBuffer>;
		expect(await sign(secret, go.timestamp!, utf8(go.body!))).toBe(go.signature);
		expect(await verify(secret, go.timestamp!, utf8(go.body!), go.signature!)).toBe(true);
	});

	it("seals the same plaintext the Go relay does", async () => {
		const sealKey = fromStd(go.sealKey!);
		const s = await sealer(sealKey, fromStd(go.macKey!));
		const ours = await s.seal({ t: go.token!, k: "activity", e: "development", b: "dev.mingo.anywhere.dev", x: 1800000000 });
		expect(await plaintext(ours, sealKey)).toBe(await plaintext(go.handle!, sealKey));
		const legacy = await s.seal({ t: go.token!, k: "alert", e: "production", x: 1800000000 });
		expect(await plaintext(legacy, sealKey)).toBe(await plaintext(go.legacyHandle!, sealKey));
	});
});
