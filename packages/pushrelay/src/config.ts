import { apns, parseKey } from "./apns.ts";
import { sealer } from "./handle.ts";
import type { Limits } from "./limit.ts";
import { type Deps } from "./relay.ts";

/** The Worker's vars and secrets. */
export interface Config {
	APNS_KEY_P8?: string;
	APNS_KEY_ID?: string;
	APNS_TEAM_ID?: string;
	BUNDLE_IDS?: string;
	BUNDLE_ID?: string;
	SEAL_KEY?: string;
	MAC_KEY?: string;
}

/** The relay's dependencies from its environment; throws naming what is missing or malformed. */
export async function configure(env: Config, limits: Limits): Promise<Deps> {
	let key: CryptoKey;
	try {
		key = await parseKey(env.APNS_KEY_P8 ?? "");
	} catch (e) {
		throw new Error(`APNS_KEY_P8: ${(e as Error).message}`);
	}
	if (!env.APNS_KEY_ID || !env.APNS_TEAM_ID) throw new Error("APNS_KEY_ID and APNS_TEAM_ID are required");
	const seal = secret(env.SEAL_KEY);
	const mac = secret(env.MAC_KEY);
	if (!seal || !mac) throw new Error("SEAL_KEY and MAC_KEY: want base64 of 32 bytes (openssl rand -base64 32)");
	return {
		bundles: bundles(env.BUNDLE_IDS || env.BUNDLE_ID || ""),
		sealer: await sealer(seal, mac),
		apns: apns({ keyId: env.APNS_KEY_ID, teamId: env.APNS_TEAM_ID, key }),
		limits,
	};
}

/** A comma-separated list of bundle ids, blanks dropped; none is dev.mingo.anywhere. */
function bundles(list: string): string[] {
	const ids = list.split(",").map((id) => id.trim()).filter(Boolean);
	return ids.length ? ids : ["dev.mingo.anywhere"];
}

function secret(b64 = ""): Uint8Array<ArrayBuffer> | null {
	if (!/^[A-Za-z0-9+/]{43}=$/.test(b64)) return null;
	return Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
}
