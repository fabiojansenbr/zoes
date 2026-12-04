import type { Claims } from "../../../shared/jwt.ts";

export namespace ListDevicesUseCaseTypes {
	export type Input = { claims: Claims };
	export type Output = { id: string; kind: string; name: string; created_at: Date; last_seen_at: Date; current: boolean }[];
}
