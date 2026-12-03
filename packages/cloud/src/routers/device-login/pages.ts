import type { ProviderName } from "../../externals/identity-provider/identity-provider.ts";

export const WRONG_CODE = `<p>That code doesn't match. Check it and try again.</p>`;
export const EXPIRED_CODE = `<p>That code expired. Start sign-in again in Zoes.</p>`;
export const TOO_MANY_TRIES = `<p>Too many wrong tries. Wait 10 minutes, then try again.</p>`;
export const DENIED = `<p>Nothing was signed in. You can close this page.</p>`;

export function codeForm(): string {
	return `<form method="get" action="/device">
		<label>Code shown by pocketd <input name="code" autocomplete="off" autocapitalize="characters" required></label>
		<button type="submit">Continue</button>
	</form>`;
}

export function approvalForm(pending: { name: string; kind: string; userCode: string; displayCode: string }, csrf: string): string {
	return `<p>Sign in this device to your account?</p>
		<p><strong>${escapeHtml(pending.name)}</strong> (${escapeHtml(pending.kind)}), code ${pending.displayCode}</p>
		<form method="post" action="/device">
			<input type="hidden" name="user_code" value="${pending.userCode}">
			<input type="hidden" name="csrf" value="${csrf}">
			<button type="submit">Approve</button>
		</form>
		<form method="post" action="/device/deny">
			<input type="hidden" name="user_code" value="${pending.userCode}">
			<input type="hidden" name="csrf" value="${csrf}">
			<button type="submit">This isn't my device</button>
		</form>`;
}

export function switchForm(userCode: string | null, csrf: string): string {
	return `<form method="post" action="/device/switch">
		<input type="hidden" name="user_code" value="${userCode ?? ""}">
		<input type="hidden" name="csrf" value="${csrf}">
		<button type="submit">Switch account</button>
	</form>`;
}

const PROVIDER_LABEL: Record<ProviderName, string> = { github: "GitHub", google: "Google", apple: "Apple" };

export function providerChoice(providers: ProviderName[], code: string | undefined): string {
	const suffix = code === undefined ? "" : `&code=${encodeURIComponent(code)}`;
	return `<p>Sign in with:</p><ul>${providers.map((p) => `<li><a href="/device?provider=${p}${suffix}">${PROVIDER_LABEL[p]}</a></li>`).join("")}</ul>`;
}

export function page(session: { login: string; provider: ProviderName } | null, body: string): string {
	const who = session ? `<p>Signed in with ${PROVIDER_LABEL[session.provider]} as <strong>${escapeHtml(session.login)}</strong>.</p>` : "";
	return `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Zoes</title><h1>Sign in a device</h1>${who}${body}`;
}

export function escapeHtml(s: string): string {
	return s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}
