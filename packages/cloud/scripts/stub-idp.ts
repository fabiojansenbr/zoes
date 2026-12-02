// A stand-in for Google's and Apple's sign-in in the proof. Google redirects with a code; Apple answers with an
// auto-submitting form, as response_mode=form_post does. It signs ID tokens with a key it publishes, and checks
// the Apple client secret against the public half of the key the Worker holds.
import { createPublicKey, generateKeyPairSync, type KeyObject, sign as signRaw, verify as verifyRaw } from "node:crypto";
import { createServer } from "node:http";

const env = (name: string) => process.env[name] ?? "";
const appleKey: KeyObject = createPublicKey(env("STUB_APPLE_PUBLIC_KEY"));
const idpKey = generateKeyPairSync("rsa", { modulusLength: 2048 });
const kid = "stub-idp-1";
const people = {
	google: { iss: "https://accounts.google.com", sub: "google-sub-4242", extra: { email: "ada@example.com", email_verified: true, name: "Ada Lovelace" } },
	apple: { iss: "https://appleid.apple.com", sub: "apple-sub-4242", extra: { email: "ada@privaterelay.appleid.com", email_verified: "true" } },
};
type Provider = keyof typeof people;

const b64 = (v: Buffer | object) => Buffer.from(v instanceof Buffer ? v : JSON.stringify(v)).toString("base64url");
const codes = new Map<string, { provider: Provider; nonce: string; aud: string; redirectUri: string }>();
const appleSeen = new Set<string>();

function idToken(provider: Provider, aud: string, nonce: string): string {
	const { iss, sub, extra } = people[provider];
	const iat = Math.floor(Date.now() / 1000);
	const body = `${b64({ alg: "RS256", kid, typ: "JWT" })}.${b64({ iss, aud, sub, iat, exp: iat + 3600, nonce, ...extra })}`;
	return `${body}.${signRaw("sha256", Buffer.from(body), idpKey.privateKey).toString("base64url")}`;
}

function appleSecretIsValid(secret: string): boolean {
	const [h, c, s] = secret.split(".");
	if (!h || !c || !s) return false;
	const header = JSON.parse(Buffer.from(h, "base64url").toString());
	const claims = JSON.parse(Buffer.from(c, "base64url").toString());
	const signed = verifyRaw("sha256", Buffer.from(`${h}.${c}`), { key: appleKey, dsaEncoding: "ieee-p1363" }, Buffer.from(s, "base64url"));
	return (
		signed &&
		header.alg === "ES256" &&
		header.kid === env("APPLE_KEY_ID") &&
		claims.iss === env("APPLE_TEAM_ID") &&
		claims.sub === env("APPLE_CLIENT_ID") &&
		claims.aud === "https://appleid.apple.com" &&
		claims.exp > Date.now() / 1000
	);
}

const server = createServer((req, res) => {
	const url = new URL(req.url ?? "/", "http://stub");
	const reply = (status: number, type: string, body: string, headers: Record<string, string> = {}) => {
		res.writeHead(status, { "Content-Type": type, ...headers });
		res.end(body);
	};
	const json = (status: number, body: unknown) => reply(status, "application/json", JSON.stringify(body));
	const jwks = () => json(200, { keys: [{ ...idpKey.publicKey.export({ format: "jwk" }), kid, alg: "RS256", use: "sig" }] });

	if (req.method === "GET" && url.pathname === "/oauth2/v3/certs") return jwks();
	if (req.method === "GET" && url.pathname === "/auth/keys") return jwks();

	if (req.method === "GET" && (url.pathname === "/o/oauth2/v2/auth" || url.pathname === "/auth/authorize")) {
		const provider: Provider = url.pathname === "/auth/authorize" ? "apple" : "google";
		const q = url.searchParams;
		const clientId = provider === "google" ? env("GOOGLE_CLIENT_ID") : env("APPLE_CLIENT_ID");
		if (q.get("client_id") !== clientId || q.get("response_type") !== "code" || !q.get("state") || !q.get("nonce") || !q.get("redirect_uri")) return json(400, { error: "invalid_request" });
		const wantsForm = q.get("response_mode") === "form_post";
		if (wantsForm !== (provider === "apple")) return json(400, { error: "wrong response_mode" });
		const code = `${provider}-${Math.random().toString(36).slice(2)}${Date.now()}`;
		codes.set(code, { provider, nonce: q.get("nonce")!, aud: clientId, redirectUri: q.get("redirect_uri")! });
		const back = new URL(q.get("redirect_uri")!);
		if (provider === "google") {
			back.searchParams.set("code", code);
			back.searchParams.set("state", q.get("state")!);
			return reply(302, "text/plain", "", { Location: back.toString() });
		}
		const fields: Record<string, string> = { code, state: q.get("state")! };
		// Apple names the user only the first time.
		if (!appleSeen.has(people.apple.sub)) {
			appleSeen.add(people.apple.sub);
			fields.user = JSON.stringify({ name: { firstName: "Ada", lastName: "Lovelace" }, email: people.apple.extra.email });
		}
		const inputs = Object.entries(fields)
			.map(([k, v]) => `<input type="hidden" name="${k}" value="${v.replace(/"/g, "&quot;")}">`)
			.join("");
		return reply(200, "text/html", `<form method="post" action="${back}">${inputs}</form><script>document.forms[0].submit()</script>`);
	}

	if (req.method === "POST" && (url.pathname === "/token" || url.pathname === "/auth/token")) {
		let raw = "";
		req.on("data", (c) => (raw += c));
		req.on("end", () => {
			const f = new URLSearchParams(raw);
			const provider: Provider = url.pathname === "/token" ? "google" : "apple";
			const grant = codes.get(f.get("code") ?? "");
			const authenticated =
				provider === "google"
					? f.get("client_id") === env("GOOGLE_CLIENT_ID") && f.get("client_secret") === env("GOOGLE_CLIENT_SECRET")
					: f.get("client_id") === env("APPLE_CLIENT_ID") && appleSecretIsValid(f.get("client_secret") ?? "");
			if (!authenticated) return json(401, { error: "invalid_client" });
			if (!grant || grant.provider !== provider || f.get("grant_type") !== "authorization_code" || f.get("redirect_uri") !== grant.redirectUri) return json(400, { error: "invalid_grant" });
			codes.delete(f.get("code")!);
			json(200, { id_token: idToken(provider, grant.aud, grant.nonce), access_token: "unused", token_type: "Bearer" });
		});
		return;
	}
	json(404, { error: "not_found" });
});

server.listen(0, "127.0.0.1", () => {
	const address = server.address();
	console.log(typeof address === "object" && address ? address.port : "");
});
