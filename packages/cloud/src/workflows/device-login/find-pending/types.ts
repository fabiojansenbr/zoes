export namespace FindPendingDeviceUseCaseTypes {
	export type Input = { code: string };
	export type Output = { name: string; kind: string; userCode: string; displayCode: string } | null;
}
