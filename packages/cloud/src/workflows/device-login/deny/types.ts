import type { TryingClient } from "../../shared/concerns/code-tries.concern.ts";

export namespace DenyDeviceUseCaseTypes {
	export type Input = TryingClient & { code: string | undefined };
	export type Output = { state: "denied" } | { state: "expired" | "wrong" };
}
