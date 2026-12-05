import type { AppScheme } from "../../shared/app-scheme.ts";
import type { ProviderName } from "../../externals/identity-provider/identity-provider.ts";

export const PROVIDER_LABEL: Record<ProviderName, string> = { github: "GitHub", google: "Google", apple: "Apple" };

const PROVIDER_ICON: Record<ProviderName, string> = {
	github: `<svg width="18" height="18" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true"><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38v-1.33c-2.23.48-2.7-1.07-2.7-1.07-.36-.92-.89-1.17-.89-1.17-.73-.5.05-.49.05-.49.8.06 1.23.83 1.23.83.71 1.22 1.87.87 2.33.66.07-.52.28-.87.5-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82a7.6 7.6 0 0 1 4 0c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48v2.2c0 .21.15.46.55.38A8 8 0 0 0 16 8c0-4.42-3.58-8-8-8z"/></svg>`,
	google: `<svg width="18" height="18" viewBox="0 0 48 48" aria-hidden="true"><path fill="#EA4335" d="M24 9.5c3.5 0 6.6 1.2 9.1 3.6l6.8-6.8C35.8 2.4 30.3 0 24 0 14.6 0 6.5 5.4 2.6 13.2l7.9 6.2C12.4 13.7 17.7 9.5 24 9.5z"/><path fill="#4285F4" d="M46.5 24.5c0-1.6-.1-3.1-.4-4.5H24v9h12.7c-.6 3-2.3 5.5-4.8 7.2l7.6 5.9c4.4-4.1 7-10.1 7-17.6z"/><path fill="#FBBC05" d="M10.5 28.6a14.5 14.5 0 0 1 0-9.2l-7.9-6.2a24 24 0 0 0 0 21.6l7.9-6.2z"/><path fill="#34A853" d="M24 48c6.5 0 11.9-2.1 15.9-5.8l-7.6-5.9c-2.1 1.4-4.9 2.3-8.3 2.3-6.3 0-11.6-4.2-13.5-9.9l-7.9 6.2C6.5 42.6 14.6 48 24 48z"/></svg>`,
	apple: `<svg width="18" height="18" viewBox="0 0 384 512" fill="currentColor" aria-hidden="true"><path d="M318.7 268.7c-.2-36.7 16.4-64.4 50-84.8-18.8-26.9-47.2-41.7-84.7-44.6-35.5-2.8-74.3 20.7-88.5 20.7-15 0-49.4-19.7-76.4-19.7C63.3 141.2 4 184.8 4 273.5q0 39.3 14.4 81.2c12.8 36.7 59 126.7 107.2 125.2 25.2-.6 43-17.9 75.8-17.9 31.8 0 48.3 17.9 76.4 17.9 48.6-.7 90.4-82.5 102.6-119.3-65.2-30.7-61.7-90-61.7-91.9zm-56.6-164.2c27.3-32.4 24.8-61.9 24-72.5-24.1 1.4-52 16.4-67.9 34.9-17.5 19.8-27.8 44.3-25.6 71.9 26.1 2 49.9-11.4 69.5-34.3z"/></svg>`,
};

const LOGO = `<svg width="24" height="24" viewBox="0 0 24 24" aria-hidden="true"><rect width="24" height="24" rx="6" fill="#6b57b8"/><path d="M12 7.2c-3.3 0-5.6 2.4-5.6 5.6 0 1.7.5 3.3 1.5 4.2.7.6 1.2-.4 2-.4s1.2.7 2.1.7 1.4-.7 2.1-.7 1.3 1 2 .4c1-.9 1.5-2.5 1.5-4.2 0-3.2-2.3-5.6-5.6-5.6z" fill="#111"/><rect x="9.3" y="10.2" width="1.9" height="3.6" rx=".95" fill="#fff"/><rect x="12.8" y="10.2" width="1.9" height="3.6" rx=".95" fill="#fff"/><path d="M13.4 7.2l1.2-2.2" stroke="#111" stroke-width="1" stroke-linecap="round"/><circle cx="14.9" cy="4.6" r="1" fill="#7be0c0"/></svg>`;

const LAPTOP = `<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="#9a9a9a" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="4" y="5" width="16" height="11" rx="1.5"/><path d="M2 19h20"/></svg>`;

const CSS = `
:root{color-scheme:dark}
*{box-sizing:border-box}
html,body{margin:0;min-height:100%}
body{background:#0f0f0f;color:#ececec;font:16px/1.5 Inter,-apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;-webkit-font-smoothing:antialiased;position:relative;overflow-x:hidden}
.bg{position:fixed;inset:0;pointer-events:none;background:radial-gradient(ellipse 40% 30% at 0 0,#3a2a1f26,transparent),radial-gradient(ellipse 35% 40% at 100% 0,#34348033,transparent)}
.bg::before,.bg::after{content:"";position:absolute;top:50px;width:36%;height:340px;background-image:radial-gradient(circle,#ffffff2e .8px,transparent 1.3px);background-size:6px 6px;-webkit-mask-image:radial-gradient(ellipse at center,#000,transparent 72%);mask-image:radial-gradient(ellipse at center,#000,transparent 72%)}
.bg::before{left:0}
.bg::after{right:0}
header{position:relative;display:flex;justify-content:space-between;align-items:center;padding:20px 60px}
.brand{display:flex;align-items:center;gap:10px;color:#ececec;font-weight:600;text-decoration:none}
.docs{color:#9a9a9a;text-decoration:none;font-size:14px}
main{position:relative;width:min(428px,100% - 40px);margin:0 auto;padding:88px 0 64px;text-align:center}
.eyebrow{display:flex;justify-content:center;align-items:center;gap:7px;margin:0 0 20px;font:11px/1 ui-monospace,SFMono-Regular,Menlo,monospace;letter-spacing:.1em;text-transform:uppercase;color:#a0a0a0}
.eyebrow.plain{text-transform:none;letter-spacing:.04em;font-size:12px}
.dot{width:6px;height:6px;border-radius:50%;background:#777}
.dot.green{background:#4ade80}
.dot.amber{background:#f5b942}
.dot.red{background:#f0525a}
h1{margin:0 -60px 28px;font-size:clamp(30px,9vw,44px);line-height:1.08;letter-spacing:-.045em;font-weight:700;color:#f1f1f1;text-wrap:balance}
h1.l{font-size:clamp(34px,10vw,50px)}
h1.xl{margin-bottom:32px;font-size:clamp(36px,11vw,58px)}
h1 span{color:#777}
.lead{margin:0 0 28px;color:#9a9a9a}
.lead.tight{margin-bottom:22px}
code{font:13px ui-monospace,SFMono-Regular,Menlo,monospace;background:#1c1c1c;padding:2px 6px;border-radius:4px;color:#ddd}
.btn{display:flex;align-items:center;justify-content:center;gap:10px;width:100%;height:46px;margin:0 0 10px;border-radius:7px;border:1px solid #2b2b2b;background:#191919;color:#ececec;font:500 15px/1 inherit;font-family:inherit;text-decoration:none;cursor:pointer}
.btn:hover{background:#202020}
.btn.primary{background:#ebebeb;border-color:#ebebeb;color:#111}
.btn.primary:hover{background:#fff}
.btn:disabled{background:#5f5f5f;border-color:#5f5f5f;color:#222;cursor:not-allowed}
.btn.gap{margin-top:22px}
.link{background:none;border:0;padding:0;color:#9a9a9a;font:inherit;text-decoration:underline;cursor:pointer}
.link:hover{color:#ddd}
form.inline{display:inline;margin:0}
.fine{margin:22px 0 0;color:#7d7d7d;font-size:14px;line-height:1.6}
.fine a{color:#9a9a9a}
.note{margin:18px 0 0;color:#ddd}
.foot{margin:18px 0 0;color:#8a8a8a;font-size:14px}
.foot strong,.who strong{color:#ddd;font-weight:500}
.who{margin:0 0 24px;color:#9a9a9a;font-size:15px}
.card{display:flex;align-items:center;gap:14px;margin:0 0 28px;padding:14px 18px;text-align:left;border:1px solid #2b2b2b;border-radius:8px;background:#161616}
.card b{display:block;font-weight:500;font-size:15px}
.card small{display:flex;align-items:center;gap:7px;margin-top:3px;font:12px/1.4 ui-monospace,SFMono-Regular,Menlo,monospace;color:#8a8a8a}
.label{margin:0 0 12px;font:11px/1 ui-monospace,SFMono-Regular,Menlo,monospace;letter-spacing:.1em;text-transform:uppercase;color:#a0a0a0}
.boxes{display:flex;justify-content:center;align-items:center;gap:10px;margin:0 0 14px}
.box{flex:0 1 58px;min-width:0;aspect-ratio:1;display:flex;align-items:center;justify-content:center;padding:0;border-radius:8px;border:1px solid #2b2b2b;background:#191919;color:#f1f1f1;font:500 26px ui-monospace,SFMono-Regular,Menlo,monospace;text-align:center}
.box:focus{outline:0;border-color:#e6e6e6;box-shadow:0 0 0 2px #ffffff33}
.box.bad{border-color:#d4535a;background:#1d1214;color:#f08a8f}
.dash{flex:0 0 20px;text-align:center;color:#777}
.single{width:100%;height:58px;margin:0 0 14px;padding:0 12px;border-radius:8px;border:1px solid #2b2b2b;background:#191919;color:#f1f1f1;font:500 26px ui-monospace,SFMono-Regular,Menlo,monospace;letter-spacing:.3em;text-align:center;text-transform:uppercase}
.single.bad{border-color:#d4535a;background:#1d1214;color:#f08a8f}
.six{display:none}
.js .six{display:flex}
.js .single{position:absolute;width:1px;height:1px;opacity:0;pointer-events:none}
.err{margin:0 0 18px;color:#f08a8f;font-size:14px}
.or{display:flex;align-items:center;gap:14px;margin:22px 0;font:11px/1 ui-monospace,SFMono-Regular,Menlo,monospace;letter-spacing:.1em;color:#777}
.or::before,.or::after{content:"";flex:1;height:1px;background:#262626}
.reason{margin:4px 0 0;font:12px/1.4 ui-monospace,SFMono-Regular,Menlo,monospace;color:#7d7d7d}
@media(max-width:560px){header{padding:16px 20px}main{padding:56px 0 40px}h1{margin-inline:0}}
`;

const SCRIPT = `
document.documentElement.classList.add("js");
addEventListener("DOMContentLoaded", function () {
	var form = document.querySelector("[data-code-form]");
	if (!form) return;
	var real = form.querySelector(".single");
	var boxes = [].slice.call(form.querySelectorAll("input.box"));
	var go = form.querySelector("button[type=submit]");
	var err = form.querySelector("[data-err]");
	var stale = form.hasAttribute("data-stale");
	function letters(s) { return s.toUpperCase().replace(/[^A-Z]/g, ""); }
	function sync() {
		var v = boxes.map(function (b) { return b.value; }).join("");
		real.value = v;
		go.disabled = v.length < 6 || stale;
	}
	function edited() {
		stale = false;
		boxes.forEach(function (b) { b.classList.remove("bad"); });
		if (err) err.hidden = true;
	}
	function fill(text, from) {
		var t = letters(text);
		for (var i = 0; i < t.length && from + i < 6; i++) boxes[from + i].value = t[i];
		return t.length;
	}
	boxes.forEach(function (b, i) {
		b.addEventListener("focus", function () { b.select(); });
		b.addEventListener("input", function () {
			edited();
			var t = letters(b.value);
			b.value = t.slice(0, 1);
			if (t.length > 1) fill(t, i);
			sync();
			if (t.length) boxes[Math.min(i + t.length, 5)].focus();
		});
		b.addEventListener("keydown", function (e) {
			if (e.key === "Backspace" && !b.value && i > 0) {
				e.preventDefault();
				edited();
				boxes[i - 1].value = "";
				boxes[i - 1].focus();
				sync();
			} else if (e.key === "ArrowLeft" && i > 0) {
				boxes[i - 1].focus();
			} else if (e.key === "ArrowRight" && i < 5) {
				boxes[i + 1].focus();
			}
		});
		b.addEventListener("paste", function (e) {
			e.preventDefault();
			edited();
			boxes.forEach(function (x) { x.value = ""; });
			var n = fill((e.clipboardData || window.clipboardData).getData("text"), 0);
			sync();
			boxes[Math.min(n, 5)].focus();
		});
	});
	fill(real.value, 0);
	sync();
	if (!form.hasAttribute("data-no-focus")) {
		var next = boxes.filter(function (b) { return !b.value; })[0];
		(next || boxes[5]).focus();
	}
	form.addEventListener("submit", sync);
});
`;

export interface Signed {
	login: string;
	csrf: string;
}

export function escapeHtml(s: string): string {
	return s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}

/** The nonce is new for every response, so only these two inline blocks run; nothing else on the page can. */
export const contentSecurityPolicy = (nonce: string) =>
	`default-src 'none'; style-src 'nonce-${nonce}'; script-src 'nonce-${nonce}'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'`;

function shell(nonce: string, body: string, head = ""): string {
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="dark"><title>Zoes</title>${head}<style nonce="${nonce}">${CSS}</style><script nonce="${nonce}">${SCRIPT}</script></head><body><div class="bg"></div><header><a class="brand" href="https://zoes.dev/">${LOGO}<span>Zoes</span></a><a class="docs" href="https://zoes.dev/docs/">Docs</a></header><main>${body}</main></body></html>`;
}

const headline = (first: string, rest: string, size = "") => `<h1${size ? ` class="${size}"` : ""}>${first} <span>${rest}</span></h1>`;

const hidden = (name: string, value: string) => `<input type="hidden" name="${name}" value="${escapeHtml(value)}">`;

function switchAccount(s: Signed, userCode: string | null, label: string): string {
	return `<form class="inline" method="post" action="/device/switch">${hidden("user_code", userCode ?? "")}${hidden("csrf", s.csrf)}<button class="link" type="submit">${label}</button></form>`;
}

const handle = (login: string) => (/^[\w.-]+$/.test(login) ? `@${login}` : login);

const letters = (code: string) => code.toUpperCase().replace(/[^A-Z]/g, "").slice(0, 6);

function displayBoxes(code: string): string {
	const cells = [...letters(code)].map((l) => `<span class="box">${l}</span>`);
	return `<div class="boxes">${cells.slice(0, 3).join("")}<span class="dash">-</span>${cells.slice(3).join("")}</div>`;
}

function codeBoxes(code: string, bad: boolean): string {
	const value = letters(code);
	const cls = bad ? " bad" : "";
	const box = (i: number) =>
		`<input class="box${cls}" type="text" inputmode="text" autocapitalize="characters" autocomplete="off" spellcheck="false" aria-label="Character ${i + 1}"${value[i] ? ` value="${value[i]}"` : ""}>`;
	const six = [0, 1, 2, 3, 4, 5].map(box);
	return `<input class="single${cls}" id="code" name="code" type="text" autocapitalize="characters" autocomplete="off" spellcheck="false" aria-label="6-character code" required value="${value}">
		<div class="boxes six">${six.slice(0, 3).join("")}<span class="dash">-</span>${six.slice(3).join("")}</div>`;
}

export type CodeProblem = "wrong" | "expired" | "limited";

const PROBLEM_TEXT: Record<CodeProblem, string> = {
	wrong: "That code doesn't match. Check it and try again.",
	expired: "That code expired. Start sign-in again in Zoes.",
	limited: "Too many wrong tries. Wait 10 minutes, then try again.",
};

export function providerPickPage(nonce: string, o: { providers: ProviderName[]; code: string | undefined; device: string | null; switching: boolean }): string {
	const suffix = `${o.code === undefined ? "" : `&code=${encodeURIComponent(o.code)}`}${o.switching ? "&switch=1" : ""}`;
	const buttons = o.providers
		.map((p) => `<a class="btn" href="/device?provider=${p}${suffix}">${PROVIDER_ICON[p]}Continue with ${PROVIDER_LABEL[p]}</a>`)
		.join("");
	const eyebrow = o.device ? `<p class="eyebrow plain"><span class="dot green"></span>To sign in ${escapeHtml(o.device)}</p>` : "";
	return shell(
		nonce,
		`${eyebrow}${headline("Sign in", "to Zoes", "xl")}${buttons}<p class="note">New here? Continuing creates your account.</p><p class="fine">Zoes Cloud keeps your account and machine list. Never projects, sessions or code. <a href="https://zoes.dev/privacy">Privacy</a></p>`,
	);
}

export function requestedAgo(now: Date, at: Date): string {
	const minutes = Math.floor((now.getTime() - at.getTime()) / 60_000);
	return minutes < 1 ? "just now" : `${minutes}m ago`;
}

export function approvalPage(nonce: string, s: Signed, p: { name: string; kind: string; userCode: string; requested: string }): string {
	const kind = p.kind.charAt(0).toUpperCase() + p.kind.slice(1);
	return shell(
		nonce,
		`<p class="eyebrow">Confirm device</p>${headline("Is this", "your device?", "l")}
		<div class="who">Signed in as <strong>${escapeHtml(handle(s.login))}</strong> · ${switchAccount(s, p.userCode, "Not you? Switch account")}</div>
		<div class="card">${LAPTOP}<div><b>${escapeHtml(p.name)} · ${escapeHtml(kind)}</b><small><span class="dot amber"></span>waiting · requested ${p.requested}</small></div></div>
		<p class="label">Code shown in Zoes</p>${displayBoxes(p.userCode)}
		<form method="post" action="/device">${hidden("user_code", p.userCode)}${hidden("csrf", s.csrf)}<button class="btn primary gap" type="submit">Sign in this device</button></form>
		<form method="post" action="/device/deny">${hidden("user_code", p.userCode)}${hidden("csrf", s.csrf)}<button class="link" type="submit">This isn't my device</button></form>`,
	);
}

export function enterCodePage(nonce: string, s: Signed, o: { code?: string; problem?: CodeProblem }): string {
	const bad = o.problem === "wrong" || o.problem === "expired";
	const err = o.problem ? `<p class="err" data-err>${PROBLEM_TEXT[o.problem]}</p>` : "";
	return shell(
		nonce,
		`<p class="eyebrow">Sign in a machine</p>${headline("Enter the code shown", "on the machine")}
		<p class="lead tight"><code>pocketd login</code> printed a link and a 6-character code. Type the code to sign that machine in to ${escapeHtml(handle(s.login))}.</p>
		<form method="get" action="/device" data-code-form${o.problem === "expired" ? " data-stale" : ""}${o.problem === "limited" ? " data-no-focus" : ""}>
			<p class="label"><label for="code">6-character code</label></p>
			${hidden("entered", "1")}${codeBoxes(o.code ?? "", bad)}${err}
			<button class="btn primary" type="submit">Continue</button>
		</form>
		<div class="foot">Signed in as <strong>${escapeHtml(handle(s.login))}</strong> · ${switchAccount(s, null, "Switch account")}</div>`,
	);
}

export function expiredCodePage(nonce: string, s: Signed, appScheme: AppScheme): string {
	return shell(
		nonce,
		`<p class="eyebrow"><span class="dot amber"></span>Code expired</p>${headline("No device is waiting", "for this code")}
		<p class="lead">It expired or was already used. Codes last 10 minutes. Nothing was signed in.</p>
		<a class="btn" href="${appScheme}://">Start again from the app</a>
		<div class="or">OR</div>
		<form method="get" action="/device" data-code-form data-no-focus>
			<p class="label"><label for="code">Enter the new 6-character code shown on the machine</label></p>
			${hidden("entered", "1")}${codeBoxes("", false)}
			<button class="btn primary" type="submit">Continue</button>
		</form>
		<div class="foot">Signed in as <strong>${escapeHtml(handle(s.login))}</strong> · ${switchAccount(s, null, "Switch account")}</div>`,
	);
}

export function donePage(nonce: string, o: { login: string; device: string; appScheme: AppScheme }): string {
	const open = `${o.appScheme}://signed-in`;
	return shell(
		nonce,
		`<p class="eyebrow plain"><span class="dot green"></span>signed in · ${escapeHtml(handle(o.login))}</p>${headline(escapeHtml(o.device), "is signed in.", "xl")}
		<p class="lead">You can close this tab and go back to Zoes.</p>
		<a class="btn primary" href="${open}">Open Zoes</a>`,
		`<meta http-equiv="refresh" content="0;url=${open}">`,
	);
}

export function deniedPage(nonce: string): string {
	return shell(
		nonce,
		`<p class="eyebrow plain"><span class="dot amber"></span>request cancelled</p>${headline("Nothing was", "signed in", "xl")}
		<p class="lead">You said that isn't your device. You can close this tab.</p>`,
	);
}

export function signInFailedPage(nonce: string, o: { provider: ProviderName; device: string | null; reason: string; retry: string }): string {
	const label = PROVIDER_LABEL[o.provider];
	const waiting = o.device ? ` ${escapeHtml(o.device)} is still waiting — try again to finish.` : " Try again to finish.";
	return shell(
		nonce,
		`<p class="eyebrow"><span class="dot red"></span>Sign-in didn't finish</p>${headline("Nothing was", "signed in", "xl")}
		<p class="lead">Sign-in with ${label} was cancelled, or ${label} didn't answer.${waiting}</p>
		<a class="btn primary" href="${escapeHtml(o.retry)}">Try again</a>
		<p class="reason">${o.provider} · ${escapeHtml(o.reason)}</p>`,
	);
}

export function expiredSessionPage(nonce: string): string {
	return shell(nonce, `<p class="eyebrow"><span class="dot amber"></span>Page expired</p>${headline("This page", "expired", "xl")}<p class="lead">Open the link again.</p>`);
}

export function switchingPage(nonce: string, next: string): string {
	return shell(
		nonce,
		`<p class="eyebrow"><span class="dot amber"></span>Switching account</p>${headline("Pick another", "account", "xl")}<a class="btn primary" href="${next}">Continue</a>`,
		`<meta http-equiv="refresh" content="0;url=${next}">`,
	);
}
