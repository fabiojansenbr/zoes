export const NO_SUCH_CODE = `<p>No device is waiting for that code. It may have expired.</p>`;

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
		</form>`;
}

export function page(login: string | null, body: string): string {
	const who = login ? `<p>Signed in with GitHub as <strong>${escapeHtml(login)}</strong>.</p>` : "";
	return `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Zoes</title><h1>Sign in a device</h1>${who}${body}`;
}

export function escapeHtml(s: string): string {
	return s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}
