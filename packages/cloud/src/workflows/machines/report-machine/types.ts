import type { Claims } from "../../../shared/jwt.ts";

export namespace ReportMachineUseCaseTypes {
	export type Input = { claims: Claims; hostId: string; name: string; publicKey: string; addresses: string[]; os: string | null };
	export type Output = void;
}
