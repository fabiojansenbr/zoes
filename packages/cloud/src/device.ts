import { and, eq, gt, isNotNull, isNull } from "drizzle-orm";
import { CODE_TTL_SECONDS, type Deps, later, Refusal } from "./deps.ts";
import { deviceCodes, devices } from "./schema.ts";
import { randomSecret, sha256Hex } from "./secrets.ts";
import type { Session } from "./signin.ts";

const USER_CODE_ALPHABET = "BCDFGHJKLMNPQRSTVWXZ";
const POLL_INTERVAL_SECONDS = 5;

function newUserCode(): string {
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

function displayUserCode(code: string): string {
	return `${code.slice(0, 4)}-${code.slice(4)}`;
}

export async function startDeviceLogin(d: Deps, origin: string, name: string) {
	const deviceCode = randomSecret();
	const deviceHash = await sha256Hex(deviceCode);
	for (let attempt = 0; attempt < 3; attempt++) {
		const userCode = newUserCode();
		const inserted = await d.db
			.insert(deviceCodes)
			.values({ deviceHash, userCode, kind: "desktop", name, expiresAt: later(d.now(), CODE_TTL_SECONDS) })
			.onConflictDoNothing({ target: deviceCodes.userCode })
			.returning({ userCode: deviceCodes.userCode });
		if (inserted.length) {
			return {
				device_code: deviceCode,
				user_code: displayUserCode(userCode),
				verification_uri: `${origin}/device`,
				verification_uri_complete: `${origin}/device?code=${displayUserCode(userCode)}`,
				interval: POLL_INTERVAL_SECONDS,
				expires_in: CODE_TTL_SECONDS,
			};
		}
	}
	throw new Refusal(503, "try_again");
}

export async function pollDeviceLogin(d: Deps, deviceCode: string): Promise<{ refresh_token: string; device_id: string }> {
	const refresh = randomSecret();
	const [deviceHash, refreshHash] = await Promise.all([sha256Hex(deviceCode), sha256Hex(refresh)]);
	const now = d.now();
	const device = await d.db.transaction(async (tx) => {
		const [approved] = await tx
			.delete(deviceCodes)
			.where(and(eq(deviceCodes.deviceHash, deviceHash), isNotNull(deviceCodes.userId), gt(deviceCodes.expiresAt, now)))
			.returning();
		if (!approved) return null;
		const [row] = await tx
			.insert(devices)
			.values({ userId: approved.userId!, kind: approved.kind, name: approved.name, refreshHash, createdAt: now, lastSeenAt: now })
			.returning({ id: devices.id });
		return row!;
	});
	if (device) return { refresh_token: refresh, device_id: device.id };
	const [pending] = await d.db.select({ expiresAt: deviceCodes.expiresAt }).from(deviceCodes).where(eq(deviceCodes.deviceHash, deviceHash));
	if (!pending) throw new Refusal(400, "invalid_grant");
	throw new Refusal(400, pending.expiresAt > now ? "authorization_pending" : "expired_token");
}

export async function pendingDevice(d: Deps, userCode: string): Promise<{ name: string; kind: string } | null> {
	const [row] = await d.db
		.select({ name: deviceCodes.name, kind: deviceCodes.kind })
		.from(deviceCodes)
		.where(and(eq(deviceCodes.userCode, userCode), isNull(deviceCodes.userId), gt(deviceCodes.expiresAt, d.now())));
	return row ?? null;
}

export async function approveDevice(d: Deps, session: Session, userCode: string): Promise<{ name: string } | null> {
	const [row] = await d.db
		.update(deviceCodes)
		.set({ userId: session.uid })
		.where(and(eq(deviceCodes.userCode, userCode), isNull(deviceCodes.userId), gt(deviceCodes.expiresAt, d.now())))
		.returning({ name: deviceCodes.name });
	return row ?? null;
}

export function codeForm(): string {
	return `<form method="get" action="/device">
		<label>Code shown by pocketd <input name="code" autocomplete="off" autocapitalize="characters" required></label>
		<button type="submit">Continue</button>
	</form>`;
}

export function approvalForm(pending: { name: string; kind: string }, userCode: string, csrf: string): string {
	return `<p>Sign in this device to your account?</p>
		<p><strong>${escapeHtml(pending.name)}</strong> (${escapeHtml(pending.kind)}), code ${displayUserCode(userCode)}</p>
		<form method="post" action="/device">
			<input type="hidden" name="user_code" value="${userCode}">
			<input type="hidden" name="csrf" value="${csrf}">
			<button type="submit">Approve</button>
		</form>`;
}

export function page(login: string | null, body: string): string {
	const who = login ? `<p>Signed in with GitHub as <strong>${escapeHtml(login)}</strong>.</p>` : "";
	return `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Zoes</title><h1>Sign in a device</h1>${who}${body}`;
}

export function escapeHtml(s: string): string {
	return s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}
