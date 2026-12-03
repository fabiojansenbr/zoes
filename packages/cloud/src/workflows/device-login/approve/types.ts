import type { TryingClient } from "../../shared/concerns/code-tries.concern.ts";

export namespace ApproveDeviceUseCaseTypes {
	export type Input = TryingClient & { code: string | undefined };
	export type Output = { state: "approved"; name: string } | { state: "expired" | "wrong" };
}
