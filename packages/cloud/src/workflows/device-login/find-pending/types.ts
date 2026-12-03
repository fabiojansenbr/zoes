import type { TryingClient } from "../../shared/concerns/code-tries.concern.ts";

export namespace FindPendingDeviceUseCaseTypes {
	export type Input = TryingClient & { code: string };
	export type Output = { state: "pending"; name: string; kind: string; userCode: string; displayCode: string; requestedAt: Date } | { state: "expired" | "wrong" };
}
