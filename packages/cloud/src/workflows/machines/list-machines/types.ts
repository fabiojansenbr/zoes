import type { Claims } from "../../../shared/jwt.ts";

export namespace ListMachinesUseCaseTypes {
	export type Input = { claims: Claims };
	export type Output = {
		machines: {
			host_id: string;
			device_id: string;
			name: string;
			public_key: string;
			addresses: string[];
			updated_at: Date;
			os: string | null;
			last_seen_at: Date;
			route: "network" | "relay" | null;
		}[];
		relay: { used: number; limit: number };
	};
}
