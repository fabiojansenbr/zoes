import { createApp } from "./app.ts";
import { connect } from "./infra/database/db.ts";
import { gitHub } from "./externals/github/github.ts";
import { loadSigningKeys, type SigningKeys } from "./shared/jwt.ts";
import { type Sealer, sealer } from "./shared/secrets.ts";

interface Env {
	HYPERDRIVE: { connectionString: string };
	GITHUB_CLIENT_ID: string;
	GITHUB_CLIENT_SECRET: string;
	SIGNING_KEYS: string;
	STATE_KEY: string;
	GITHUB_OAUTH_BASE?: string;
	GITHUB_API_BASE?: string;
}

interface ExecutionContext {
	waitUntil(p: Promise<unknown>): void;
}

let secrets: { raw: string; keys: SigningKeys; sealer: Promise<Sealer> } | undefined;

function loadSecrets(env: Env) {
	const raw = `${env.SIGNING_KEYS}\n${env.STATE_KEY}`;
	if (secrets?.raw !== raw) {
		if (!env.STATE_KEY) throw new Error("STATE_KEY is not set");
		secrets = { raw, keys: loadSigningKeys(env.SIGNING_KEYS), sealer: sealer(env.STATE_KEY) };
	}
	return secrets;
}

export default {
	async fetch(req: Request, env: Env, ctx: ExecutionContext): Promise<Response> {
		const s = loadSecrets(env);
		// The public keys come from the secret alone, so serving them never waits on Postgres.
		if (new URL(req.url).pathname === "/.well-known/jwks.json") return Response.json(s.keys.jwks, { headers: { "Cache-Control": "public, max-age=300" } });
		const { db, close } = await connect(env.HYPERDRIVE.connectionString);
		try {
			const app = createApp({
				db,
				now: () => new Date(),
				github: gitHub({ clientId: env.GITHUB_CLIENT_ID, clientSecret: env.GITHUB_CLIENT_SECRET, oauthBase: env.GITHUB_OAUTH_BASE, apiBase: env.GITHUB_API_BASE }),
				keys: s.keys,
				sealer: await s.sealer,
			});
			return await app.fetch(req);
		} finally {
			ctx.waitUntil(close().catch(() => {}));
		}
	},
};
