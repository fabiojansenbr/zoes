export namespace ApproveDeviceUseCaseTypes {
	export type Input = { userId: string; code: string | undefined };
	export type Output = { name: string } | null;
}
