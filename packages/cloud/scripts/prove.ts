// Drives a running zoes-api (under `wrangler dev`, see prove.sh) through every flow PR 1 promises.
import { createLocalJWKSet, jwtVerify } from "jose";
import { pkceChallenge, randomSecret } from "../src/shared/secrets.ts";

const api = process.argv[2]!;
let failed = 0;

function check(what: string, ok: boolean, detail: unknown = "") {
	console.log(`${ok ? "ok  " : "FAIL"} ${what}${ok ? "" : ` ${JSON.stringify(detail)}`}`);
	if (!ok) failed++;
}

async function call(method: string, url: string, init: { body?: unknown; form?: Record<string, string>; token?: string; cookie?: string } = {}) {
	const headers: Record<string, string> = {};
	let body: string | undefined;
	if (init.body !== undefined) {
		headers["Content-Type"] = "application/json";
		body = JSON.stringify(init.body);
	}
	if (init.form) {
		headers["Content-Type"] = "application/x-www-form-urlencoded";
		body = new URLSearchParams(init.form).toString();
	}
	if (init.token) headers.Authorization = `Bearer ${init.token}`;
	if (init.cookie) headers.Cookie = init.cookie;
	return fetch(new URL(url, api), { method, headers, body, redirect: "manual" });
}

function cookieFrom(res: Response, name: string): string | null {
	for (const c of res.headers.getSetCookie()) if (c.startsWith(`${name}=`)) return c.split(";")[0]!;
	return null;
}

/** Follows redirects by hand, carrying one cookie, until a Location leaves http(s) or a page answers. */
async function follow(url: string, cookie?: string): Promise<{ res: Response; location: string | null; cookies: string[] }> {
	const cookies: string[] = cookie ? [cookie] : [];
	let next = new URL(url, api).toString();
	for (let hop = 0; hop < 6; hop++) {
		const res = await call("GET", next, { cookie: cookies.join("; ") || undefined });
		for (const c of res.headers.getSetCookie()) cookies.push(c.split(";")[0]!);
		const location = res.headers.get("Location");
		if (res.status !== 302 || !location) return { res, location: null, cookies };
		const target = new URL(location, next);
		if (!target.protocol.startsWith("http")) return { res, location, cookies };
		next = target.toString();
	}
	throw new Error("too many redirects");
}

const jwks = createLocalJWKSet(await (await call("GET", "/.well-known/jwks.json")).json());
const verify = (token: string, audience: string) => jwtVerify(token, jwks, { issuer: new URL(api).origin, audience, algorithms: ["EdDSA"] });

async function access(refresh: string, audience: string) {
	const res = await call("POST", "/token", { body: { refresh_token: refresh, audience } });
	return { status: res.status, token: res.ok ? ((await res.json()) as { access_token: string }).access_token : "" };
}

const verifier = randomSecret();
const q = new URLSearchParams({ kind: "desktop", name: "Proof Mac", challenge: await pkceChallenge(verifier) });
const signIn = await follow(`/auth/github?${q}`);
const appLink = signIn.location ? new URL(signIn.location) : null;
check("app sign-in returns to zoes://auth with a code", appLink?.protocol === "zoes:" && appLink.host === "auth" && !!appLink.searchParams.get("code"), signIn.location);
const code = appLink?.searchParams.get("code") ?? "";

const exchanged = await call("POST", "/auth/exchange", { body: { code, code_verifier: verifier } });
const app = (await exchanged.json()) as { refresh_token: string; device_id: string };
check("exchange gives a refresh token and device id", exchanged.status === 200 && !!app.refresh_token && !!app.device_id, app);
check("a second exchange of the code is refused", (await call("POST", "/auth/exchange", { body: { code, code_verifier: verifier } })).status === 400);

const apiToken = await access(app.refresh_token, "api");
const apiVerified = await verify(apiToken.token, "api").catch((e) => String(e));
check(
	"access token for api verifies with jose, signed by the first key",
	typeof apiVerified === "object" && apiVerified.protectedHeader.kid === "proof-new" && apiVerified.payload.dev === app.device_id && apiVerified.payload.kind === "desktop",
	apiVerified,
);

const machine = { name: "proof-host", public_key: "pk-proof", addresses: ["100.64.1.2", "192.168.7.7"] };
check("PUT /machines binds the host", (await call("PUT", "/machines/proof-host-1", { token: apiToken.token, body: machine })).status === 204);
check("a repeated PUT /machines changes nothing", (await call("PUT", "/machines/proof-host-1", { token: apiToken.token, body: machine })).status === 204);
const listed = (await (await call("GET", "/machines", { token: apiToken.token })).json()) as { machines: { host_id: string; addresses: string[] }[] };
check("GET /machines round-trips the addresses", JSON.stringify(listed.machines.map((m) => [m.host_id, m.addresses])) === JSON.stringify([["proof-host-1", machine.addresses]]), listed);

const hostToken = await access(app.refresh_token, "proof-host-1");
const hostClaims = await verify(hostToken.token, "proof-host-1").then((r) => r.payload).catch((e) => String(e));
check("access token for the owned host verifies with jose", typeof hostClaims === "object" && hostClaims.aud === "proof-host-1", hostClaims);
check("a token for a host the account doesn't own is refused", (await access(app.refresh_token, "someone-elses-host")).status === 403);

const dcRes = await call("POST", "/device/code", { body: { kind: "desktop", name: "proof-server" } });
const dc = (await dcRes.json()) as { device_code: string; user_code: string; verification_uri: string };
check("POST /device/code gives a device code and user code", dcRes.status === 200 && /^[A-Z]{3}-[A-Z]{3}$/.test(dc.user_code), dc);
const poll = async () => {
	const res = await call("POST", "/device/token", { body: { device_code: dc.device_code } });
	return { status: res.status, body: (await res.json()) as { error?: string; refresh_token?: string; device_id?: string } };
};
check("polling before approval answers authorization_pending", (await poll()).body.error === "authorization_pending");

const browser = await follow(dc.verification_uri);
const session = browser.cookies.find((c) => c.startsWith("zoes_session="));
check("/device signs the browser in through GitHub", browser.res.status === 200 && !!session, browser.cookies);
const pageRes = await call("GET", `/device?code=${dc.user_code}`, { cookie: session });
const page = await pageRes.text();
const csrf = /name="csrf" value="([^"]+)"/.exec(page)?.[1];
check("the page shows the pending device and a form", pageRes.status === 200 && page.includes("proof-server") && !!csrf, page.slice(0, 300));
check("the GET alone approved nothing", (await poll()).body.error === "authorization_pending");
check("POST /device approves", (await call("POST", "/device", { cookie: session, form: { user_code: dc.user_code, csrf: csrf ?? "" } })).status === 200);
const got = await poll();
check("polling after approval gives a refresh token", got.status === 200 && !!got.body.refresh_token, got);
check("polling again gives nothing", (await poll()).body.error === "invalid_grant");
const pocketd = { refresh_token: got.body.refresh_token ?? "", device_id: got.body.device_id ?? "" };
const pocketdToken = await access(pocketd.refresh_token, "api");
check("pocketd's refresh token works", pocketdToken.status === 200 && (await verify(pocketdToken.token, "api")).payload.dev === pocketd.device_id);

const raceVerifier = randomSecret();
const raceLink = await follow(`/auth/github?${new URLSearchParams({ kind: "phone", name: "Proof Phone", challenge: await pkceChallenge(raceVerifier) })}`);
const raceCode = raceLink.location ? new URL(raceLink.location).searchParams.get("code") ?? "" : "";
check("a wrong verifier leaves the code usable", (await call("POST", "/auth/exchange", { body: { code: raceCode, code_verifier: randomSecret() } })).status === 400);
const exchanges = await Promise.all(Array.from({ length: 10 }, () => call("POST", "/auth/exchange", { body: { code: raceCode, code_verifier: raceVerifier } })));
check("of 10 concurrent exchanges of one code, exactly one wins", exchanges.filter((r) => r.status === 200).length === 1, exchanges.map((r) => r.status));

const dc2 = (await (await call("POST", "/device/code", { body: { kind: "desktop", name: "proof-race" } })).json()) as { device_code: string; user_code: string; verification_uri_complete: string };
const landed = await follow(dc2.verification_uri_complete);
const csrf2 = /name="csrf" value="([^"]+)"/.exec(await landed.res.text())?.[1];
check("the complete link leads through GitHub to that code's approval form", !!csrf2);
const session2 = landed.cookies.find((c) => c.startsWith("zoes_session="));
await call("POST", "/device", { cookie: session2, form: { user_code: dc2.user_code, csrf: csrf2 ?? "" } });
const polls = await Promise.all(Array.from({ length: 10 }, () => call("POST", "/device/token", { body: { device_code: dc2.device_code } })));
check("of 10 concurrent polls of an approved code, exactly one gets a token", polls.filter((r) => r.status === 200).length === 1, polls.map((r) => r.status));

const dc3 = (await (await call("POST", "/device/code", { body: { kind: "desktop", name: "proof-revoke" } })).json()) as { device_code: string; user_code: string; verification_uri_complete: string };
const landed3 = await follow(dc3.verification_uri_complete);
const csrf3 = /name="csrf" value="([^"]+)"/.exec(await landed3.res.text())?.[1] ?? "";
await call("POST", "/device", { cookie: landed3.cookies.find((c) => c.startsWith("zoes_session=")), form: { user_code: dc3.user_code, csrf: csrf3 } });
const doomed = (await (await call("POST", "/device/token", { body: { device_code: dc3.device_code } })).json()) as { refresh_token: string; device_id: string };
const doomedToken = (await access(doomed.refresh_token, "api")).token;
const reports = Array.from({ length: 30 }, (_, i) => call("PUT", `/machines/race-${i}`, { token: doomedToken, body: { ...machine, name: `race-${i}` } }));
const revoke = call("DELETE", `/devices/${doomed.device_id}`, { token: apiToken.token });
await Promise.all([...reports, revoke]);
const afterRace = (await (await call("GET", "/machines", { token: apiToken.token })).json()) as { machines: { host_id: string }[] };
const stale = afterRace.machines.filter((m) => m.host_id.startsWith("race-")).length;
check("no machine outlives a sign-out that raced its reports", stale === 0, `${stale} stale`);

const burst = await Promise.all(Array.from({ length: 20 }, (_, i) => access(i % 2 ? pocketd.refresh_token : app.refresh_token, "api")));
check("20 concurrent /token requests all succeed", burst.every((r) => r.status === 200), burst.map((r) => r.status));
check("every concurrent token verifies with jose", (await Promise.all(burst.map((r) => verify(r.token, "api").then(() => true, () => false)))).every(Boolean));

const devices = (await (await call("GET", "/devices", { token: apiToken.token })).json()) as { devices: { id: string }[] };
check("GET /devices lists the four live devices", devices.devices.length === 4, devices);
check("DELETE /devices/:id signs pocketd out", (await call("DELETE", `/devices/${pocketd.device_id}`, { token: apiToken.token })).status === 204);
check("the signed-out device's refresh is refused", (await access(pocketd.refresh_token, "api")).status === 401);
check("the signed-out device's live access token is refused by the api", (await call("GET", "/devices", { token: pocketdToken.token })).status === 401);
check("the app still refreshes", (await access(app.refresh_token, "api")).status === 200);

console.log(failed ? `${failed} checks failed` : "every check passed");
process.exit(failed ? 1 : 0);
