export namespace PollDeviceLoginUseCaseTypes {
	export type Input = { deviceCode: string };
	export type Output = { refresh_token: string; device_id: string };
}
