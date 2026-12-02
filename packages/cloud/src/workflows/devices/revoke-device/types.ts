import type { Claims } from "../../../shared/jwt.ts";

export namespace RevokeDeviceUseCaseTypes {
	export type Input = { claims: Claims; deviceId: string };
	export type Output = void;
}
