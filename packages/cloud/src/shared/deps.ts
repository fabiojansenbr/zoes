import type { Db } from "../infra/database/db.ts";
import type { IdentityProvider, ProviderName } from "../externals/identity-provider/identity-provider.ts";
import type { SigningKeys } from "./jwt.ts";
import type { Sealer } from "./secrets.ts";

export interface Deps {
	db: Db;
	now: () => Date;
	/** A provider without secrets is absent, and its routes answer 404. */
	providers: Partial<Record<ProviderName, IdentityProvider>>;
	keys: SigningKeys;
	sealer: Sealer;
}
