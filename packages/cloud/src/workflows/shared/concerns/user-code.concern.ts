const USER_CODE_ALPHABET = "BCDFGHJKLMNPQRSTVWXZ";

export function newUserCode(): string {
	let code = "";
	while (code.length < 8) {
		for (const b of crypto.getRandomValues(new Uint8Array(16))) {
			// 240 is the largest multiple of the alphabet's 20 letters below 256, so every letter is equally likely.
			if (b < 240 && code.length < 8) code += USER_CODE_ALPHABET[b % USER_CODE_ALPHABET.length];
		}
	}
	return code;
}

export function normalizeUserCode(v: string | undefined): string | null {
	const code = (v ?? "").toUpperCase().replace(/[^A-Z]/g, "");
	return code.length === 8 ? code : null;
}

export function displayUserCode(code: string): string {
	return `${code.slice(0, 4)}-${code.slice(4)}`;
}
