import type { GitHub } from "../externals/github/github.ts";
import type { Db } from "../infra/database/db.ts";
import type { SigningKeys } from "./jwt.ts";
import type { Sealer } from "./secrets.ts";

export interface Deps {
	db: Db;
	now: () => Date;
	github: GitHub;
	keys: SigningKeys;
	sealer: Sealer;
}
