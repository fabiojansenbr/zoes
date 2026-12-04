import { configure, type Config } from "./config.ts";
import { type Bucket as State, fullAt, type Limits, Rates, type Scope, take } from "./limit.ts";
import { relay } from "./relay.ts";

interface DurableObjectStorage {
	get<T>(key: string): Promise<T | undefined>;
	put(key: string, value: unknown): Promise<void>;
	setAlarm(at: number): Promise<void>;
	deleteAll(): Promise<void>;
}

interface DurableObjectNamespace {
	idFromName(name: string): unknown;
	get(id: unknown): { fetch(url: string, init: RequestInit): Promise<Response> };
}

interface Env extends Config {
	BUCKETS: DurableObjectNamespace;
}

/**
 * One rate bucket per scope and key. Isolates come and go, so buckets in memory would limit nothing; a Durable Object is
 * the one place a key's bucket lives, kept in its storage until it is full again.
 */
export class Bucket {
	constructor(private readonly state: { storage: DurableObjectStorage }) {}

	async fetch(req: Request): Promise<Response> {
		const { scope, now } = (await req.json()) as { scope: Scope; now: number };
		const rate = Rates[scope];
		const r = take(await this.state.storage.get<State>("b"), rate, now);
		await this.state.storage.put("b", r.bucket);
		await this.state.storage.setAlarm(fullAt(r.bucket, rate));
		return Response.json({ resetsAt: r.resetsAt ?? null });
	}

	async alarm(): Promise<void> {
		await this.state.storage.deleteAll();
	}
}

function durableLimits(ns: DurableObjectNamespace): Limits {
	return async (scope, key, now) => {
		const stub = ns.get(ns.idFromName(`${scope}:${key}`));
		const res = await stub.fetch("https://bucket/take", { method: "POST", body: JSON.stringify({ scope, now }) });
		const { resetsAt } = (await res.json()) as { resetsAt: number | null };
		return resetsAt ?? undefined;
	};
}

// One relay per isolate, so its JWT is reused across requests.
let app: Promise<ReturnType<typeof relay>> | undefined;

export default {
	async fetch(req: Request, env: Env): Promise<Response> {
		app ??= configure(env, durableLimits(env.BUCKETS)).then(relay);
		app.catch(() => (app = undefined));
		return (await app).fetch(req);
	},
};
