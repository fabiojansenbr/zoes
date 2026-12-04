export namespace StartDeviceLoginUseCaseTypes {
	export type Input = { origin: string; name: string };
	export type Output = {
		device_code: string;
		user_code: string;
		verification_uri: string;
		verification_uri_complete: string;
		interval: number;
		expires_in: number;
	};
}
