import type { Db } from "../infra/database/db.ts";
import type { IdentityProvider, ProviderName } from "../externals/identity-provider/identity-provider.ts";
import type { SigningKeys } from "./jwt.ts";
import type { Sealer } from "./secrets.ts";

export interface Deps {
	db: Db;
	now: () => Date;
	providers: Partial<Record<ProviderName, IdentityProvider>>;
	keys: SigningKeys;
	sealer: Sealer;
}
