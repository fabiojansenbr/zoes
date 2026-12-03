import type { Claims } from "../../../shared/jwt.ts";

export namespace SetRouteUseCaseTypes {
	export type Input = { claims: Claims; hostId: string; route: "network" | "relay"; from: string | undefined };
	export type Output = void;
}
