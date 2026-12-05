import { describe, expect, it } from "vitest";
import { type World, world } from "./harness.ts";

const WRONG = "That code doesn't match. Check it and try again.";
const EXPIRED = "That code expired. Start sign-in again in Zoes.";

async function text(res: Response) {
	return { status: res.status, html: await res.text(), headers: res.headers };
}

async function signedIn(w: World, login = "ada") {
	w.github.add(login, 1);
	return w.browserSession(login);
}

async function csrfOf(w: World, cookie: string) {
	return /name="csrf" value="([^"]+)"/.exec(await (await w.call("GET", "/device", { cookie })).text())![1]!;
}

describe("the provider pick", () => {
	it("offers each provider, names the waiting device and explains what Zoes Cloud keeps", async () => {
		const w = await world({ providers: ["google", "apple"] });
		const dc = await w.deviceCode("Studio Mac");
		const { status, html } = await text(await w.call("GET", `/device?code=${dc.user_code}`));
		expect(status).toBe(200);
		expect(html).toContain("To sign in Studio Mac");
		expect(html).toContain("<h1 class=\"xl\">Sign in <span>to Zoes</span></h1>");
		for (const p of ["GitHub", "Google", "Apple"]) expect(html).toContain(`Continue with ${p}`);
		expect(html).toContain("New here? Continuing creates your account.");
		expect(html).toContain("Zoes Cloud keeps your account and machine list. Never projects, sessions or code.");
		expect(html).toContain('<a href="https://zoes.dev/privacy">Privacy</a>');
		expect(html).toContain('<a class="docs" href="https://zoes.dev/docs/">Docs</a>');
	});

	it("names no device for a code that isn't waiting, or when the IP is out of tries", async () => {
		const w = await world({ providers: ["google"] });
		const dc = await w.deviceCode("Studio Mac");
		expect((await text(await w.call("GET", "/device?code=BCD-FGH"))).html).not.toContain("To sign in");
		w.advance(10 * 60);
		expect((await text(await w.call("GET", `/device?code=${dc.user_code}`))).html).not.toContain("To sign in");
		const fresh = await w.deviceCode("Studio Mac");
		for (let i = 0; i < 10; i++) await w.call("GET", "/device?code=BCD-FGH", { ip: "198.51.100.1" });
		const limited = await text(await w.call("GET", `/device?code=${fresh.user_code}`, { ip: "198.51.100.1" }));
		expect(limited.status).toBe(200);
		expect(limited.html).not.toContain("To sign in");
		expect((await text(await w.call("GET", `/device?code=${fresh.user_code}`, { ip: "198.51.100.2" }))).html).toContain("To sign in Studio Mac");
	});
});

describe("Switch account with several providers", () => {
	it("keeps asking for a choice of account through the provider pick, and only after a switch", async () => {
		const w = await world({ providers: ["google", "apple"] });
		const pick = await (await w.call("GET", "/device?switch=1&code=BCD-FGH")).text();
		for (const p of ["github", "google", "apple"]) expect(pick).toContain(`href="/device?provider=${p}&code=BCD-FGH&switch=1"`);
		const prompt = async (path: string) => new URL((await w.call("GET", path)).headers.get("Location")!).searchParams.get("prompt");
		expect(await prompt("/device?provider=google&switch=1")).toBe("select_account");
		expect(await prompt("/device?provider=github&switch=1")).toBe("select_account");
		expect(await prompt("/device?provider=apple&switch=1")).toBeNull();
		expect(await prompt("/device?provider=google")).toBeNull();
	});
});

describe("the pages' security headers and markup", () => {
	it("allows only this response's inline style and script, and no framing", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const first = await text(await w.call("GET", "/device", { cookie }));
		const second = await text(await w.call("GET", "/device", { cookie }));
		const csp = first.headers.get("Content-Security-Policy")!;
		const nonce = /style-src 'nonce-([^']+)'/.exec(csp)![1]!;
		expect(csp).toContain("default-src 'none'");
		expect(csp).toContain(`script-src 'nonce-${nonce}'`);
		expect(csp).toContain("frame-ancestors 'none'");
		expect(csp).not.toContain("unsafe-inline");
		expect(first.html).toContain(`<style nonce="${nonce}">`);
		expect(first.html).toContain(`<script nonce="${nonce}">`);
		expect(second.headers.get("Content-Security-Policy")).not.toContain(nonce);
		expect(first.html).not.toMatch(/\sstyle=|\son[a-z]+=/);
		expect(first.html.match(/<script/g)).toHaveLength(1);
		expect(first.headers.get("X-Frame-Options")).toBe("DENY");
	});
});

describe("Is this your device?", () => {
	it("shows who is signed in, the device, how long it has waited and the six letters", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const dc = await w.deviceCode("Studio Mac");
		w.advance(2 * 60);
		const { status, html } = await text(await w.call("GET", `/device?code=${dc.user_code}`, { cookie }));
		expect(status).toBe(200);
		expect(html).toContain("Confirm device");
		expect(html).toContain("<h1 class=\"l\">Is this <span>your device?</span></h1>");
		expect(html).toContain("Signed in as <strong>@ada</strong>");
		expect(html).toContain("Not you? Switch account");
		expect(html).toContain("Studio Mac · Desktop");
		expect(html).toContain("waiting · requested 2m ago");
		expect(html).toContain("Code shown in Zoes");
		const letters = [...html.matchAll(/<span class="box">([A-Z])<\/span>/g)].map((m) => m[1]).join("");
		expect(letters).toBe(dc.user_code.replace("-", ""));
		expect(html).toContain("Sign in this device");
		expect(html).toContain("This isn't my device");
		expect(html).toContain('action="/device/deny"');
	});

	it("says just now for a request under a minute old", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const dc = await w.deviceCode();
		expect((await text(await w.call("GET", `/device?code=${dc.user_code}`, { cookie }))).html).toContain("requested just now");
	});
});

describe("who is signed in", () => {
	it("puts an @ only before a handle, not before a name or an email", async () => {
		const w = await world();
		for (const [i, login] of ["lena-okafor", "Ada Lovelace", "ada@example.com"].entries()) {
			w.github.add(login, i + 1);
			const { html } = await text(await w.call("GET", "/device", { cookie: await w.browserSession(login) }));
			expect(html).toContain(`Signed in as <strong>${i === 0 ? "@" : ""}${login}</strong>`);
		}
	});
});

describe("Enter the code shown on the machine", () => {
	it("has six boxes with the dash between, a plain input for a browser without scripts, and Continue", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const { status, html } = await text(await w.call("GET", "/device", { cookie }));
		expect(status).toBe(200);
		expect(html).toContain("Sign in a machine");
		expect(html).toContain("<h1>Enter the code shown <span>on the machine</span></h1>");
		expect(html).toContain("<code>pocketd login</code> printed a link and a 6-character code. Type the code to sign that machine in to @ada.");
		expect(html).toContain("6-character code");
		expect(html.match(/<input class="box"/g)).toHaveLength(6);
		expect(html).toMatch(/class="boxes six">(<input[^>]+>){3}<span class="dash">-<\/span>(<input[^>]+>){3}</);
		expect(html).toMatch(/<input class="single" id="code" name="code"[^>]* required/);
		expect(html).toContain('<form method="get" action="/device" data-code-form>');
		expect(html).toContain("Continue");
		expect(html).toContain("Signed in as <strong>@ada</strong>");
		expect(html).toContain("Switch account");
	});

	it("hands the script what it needs for typing, Backspace and paste", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const { html } = await text(await w.call("GET", "/device", { cookie }));
		for (const needle of ['"Backspace"', '"paste"', "letters(", 'go.disabled = v.length < 6']) expect(html).toContain(needle);
	});

	it("shows a wrong code in red boxes under the message, with Continue ready", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const { status, html } = await text(await w.call("GET", "/device?code=WDJ-MJH&entered=1", { cookie }));
		expect(status).toBe(404);
		expect(html).toContain(`<p class="err" data-err>${WRONG}</p>`);
		expect(html.match(/<input class="box bad"/g)).toHaveLength(6);
		expect(html).toContain('value="WDJMJH"');
		expect(html).not.toMatch(/<form[^>]*data-stale/);
	});

	it("shows a code that expired as typed in red boxes, with Continue held until the code changes", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const dc = await w.deviceCode();
		w.advance(10 * 60);
		const { status, html } = await text(await w.call("GET", `/device?code=${dc.user_code}&entered=1`, { cookie }));
		expect(status).toBe(410);
		expect(html).toContain(`<p class="err" data-err>${EXPIRED}</p>`);
		expect(html.match(/<input class="box bad"/g)).toHaveLength(6);
		expect(html).toMatch(/<form[^>]*data-stale/);
	});

	it("tells someone out of tries to wait, without red boxes", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		for (let i = 0; i < 10; i++) await w.call("GET", "/device?code=BCD-FGH", { cookie });
		const { status, html } = await text(await w.call("GET", "/device?code=BCD-FGH", { cookie }));
		expect(status).toBe(429);
		expect(html).toContain("Too many wrong tries. Wait 10 minutes, then try again.");
		expect(html).not.toContain("box bad");
	});
});

describe("No device is waiting for this code", () => {
	it("explains an expired link, offers the app, and takes a new code", async () => {
		const w = await world();
		const dc = await w.deviceCode();
		const cookie = await signedIn(w);
		w.advance(10 * 60);
		const { status, html } = await text(await w.call("GET", `/device?code=${dc.user_code}`, { cookie }));
		expect(status).toBe(410);
		expect(html).toContain("Code expired");
		expect(html).toContain("<h1>No device is waiting <span>for this code</span></h1>");
		expect(html).toContain("It expired or was already used. Codes last 10 minutes. Nothing was signed in.");
		expect(html).toContain("Start again from the app");
		expect(html).toContain('<div class="or">OR</div>');
		expect(html).toContain("Enter the new 6-character code shown on the machine");
		expect(html.match(/<input class="box"/g)).toHaveLength(6);
	});

	it("sends an expired link's app button to the app this api serves", async () => {
		for (const [appScheme, href] of [["zoes", 'href="zoes://"'], ["zoes-dev", 'href="zoes-dev://"']] as const) {
			const w = await world({ appScheme });
			const dc = await w.deviceCode();
			const cookie = await signedIn(w);
			w.advance(10 * 60);
			const { html } = await text(await w.call("GET", `/device?code=${dc.user_code}`, { cookie }));
			expect(html).toContain(`${href}>Start again from the app`);
		}
	});

	it("shows the same page when approving a code that expired meanwhile", async () => {
		const w = await world();
		const dc = await w.deviceCode();
		const cookie = await signedIn(w);
		const form = await w.approvalForm(cookie, dc.user_code);
		w.advance(10 * 60);
		const { status, html } = await text(await w.call("POST", "/device", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } }));
		expect(status).toBe(410);
		expect(html).toContain("No device is waiting <span>for this code</span>");
	});
});

describe("signed in", () => {
	it("says the device is signed in and that the tab can close", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const dc = await w.deviceCode("Studio Mac");
		const form = await w.approvalForm(cookie, dc.user_code);
		const { status, html } = await text(await w.call("POST", "/device", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } }));
		expect(status).toBe(200);
		expect(html).toContain("signed in · @ada");
		expect(html).toContain("<h1 class=\"xl\">Studio Mac <span>is signed in.</span></h1>");
		expect(html).toContain("You can close this tab and go back to Zoes.");
	});

	it("opens the app that asked, and offers a button if the browser holds back", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const dc = await w.deviceCode("Studio Mac");
		const form = await w.approvalForm(cookie, dc.user_code);
		const { html } = await text(await w.call("POST", "/device", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } }));
		expect(html).toContain('<meta http-equiv="refresh" content="0;url=zoes://signed-in">');
		expect(html).toContain('<a class="btn primary" href="zoes://signed-in">Open Zoes</a>');
	});

	it("says nothing was signed in after This isn't my device", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const dc = await w.deviceCode();
		const form = await w.approvalForm(cookie, dc.user_code);
		const { status, html } = await text(await w.call("POST", "/device/deny", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } }));
		expect(status).toBe(200);
		expect(html).toContain("Nothing was <span>signed in</span>");
	});

	it("shows a wrong code on approve as the enter-code page", async () => {
		const w = await world();
		const cookie = await signedIn(w);
		const { status, html } = await text(await w.call("POST", "/device", { cookie, form: { user_code: "BCD-FGH", csrf: await csrfOf(w, cookie) } }));
		expect(status).toBe(404);
		expect(html).toContain(WRONG);
	});
});

describe("Nothing was signed in", () => {
	async function webStart(w: World, path: string) {
		const start = await w.call("GET", path);
		return {
			nonce: /zoes_oauth=([^;]+)/.exec(start.headers.get("Set-Cookie") ?? "")![1]!,
			state: new URL(start.headers.get("Location")!).searchParams.get("state")!,
		};
	}

	it("answers a cancelled sign-in with the page, the waiting device and a way back to the same code", async () => {
		const w = await world();
		const dc = await w.deviceCode("Studio Mac");
		const { nonce, state } = await webStart(w, `/device?code=${dc.user_code}`);
		const res = await text(await w.call("GET", `/auth/github/callback?${new URLSearchParams({ error: "access_denied", state })}`, { cookie: `zoes_oauth=${nonce}` }));
		expect(res.status).toBe(400);
		expect(res.html).toContain("Sign-in didn't finish");
		expect(res.html).toContain("<h1 class=\"xl\">Nothing was <span>signed in</span></h1>");
		expect(res.html).toContain("Sign-in with GitHub was cancelled, or GitHub didn't answer. Studio Mac is still waiting — try again to finish.");
		expect(res.html).toContain(`<a class="btn primary" href="/device?code=${dc.user_code.replace("-", "")}">Try again</a>`);
		expect(res.html).toContain("github · access_denied");
		expect(res.headers.get("Set-Cookie")).not.toContain("zoes_session=");
		expect(res.headers.get("Set-Cookie")).toMatch(/zoes_oauth=;.*Max-Age=0/);
	});

	it("answers a sign-in the provider refused the same way", async () => {
		const w = await world();
		const { nonce, state } = await webStart(w, "/device");
		const res = await text(await w.call("GET", `/auth/github/callback?${new URLSearchParams({ code: "nobody", state })}`, { cookie: `zoes_oauth=${nonce}` }));
		expect(res.status).toBe(400);
		expect(res.html).toContain("Nothing was <span>signed in</span>");
		expect(res.html).toContain("Try again to finish.");
		expect(res.html).toContain('href="/device"');
		expect(res.html).toContain("github · refused");
	});

	it("answers Apple's cancelled form post and escapes what it sends", async () => {
		const w = await world({ providers: ["apple"] });
		const { nonce, state } = await (async () => {
			const start = await w.call("GET", "/device?provider=apple");
			return { nonce: /zoes_oauth=([^;]+)/.exec(start.headers.get("Set-Cookie") ?? "")![1]!, state: new URL(start.headers.get("Location")!).searchParams.get("state")! };
		})();
		const res = await text(await w.call("POST", "/auth/apple/callback", { form: { error: "<script>x</script>", state }, cookie: `zoes_oauth=${nonce}` }));
		expect(res.status).toBe(400);
		expect(res.html).toContain("Sign-in with Apple was cancelled");
		expect(res.html).not.toContain("<script>x");
		expect(res.html).toContain("apple · failed");
	});

	it("keeps an app sign-in's refusal as it was, and refuses a browser that didn't start the sign-in", async () => {
		const w = await world();
		const verifier = "a".repeat(43);
		const start = await w.call("GET", `/auth/github?kind=desktop&name=Mac&challenge=${verifier}`);
		const state = new URL(start.headers.get("Location")!).searchParams.get("state")!;
		const app = await w.call("GET", `/auth/github/callback?${new URLSearchParams({ error: "access_denied", state })}`);
		expect(app.status).toBe(400);
		expect(await app.json()).toEqual({ error: "github_refused" });
		const web = await webStart(w, "/device");
		const other = await w.call("GET", `/auth/github/callback?${new URLSearchParams({ error: "access_denied", state: web.state })}`);
		expect(other.status).toBe(400);
		expect(await other.json()).toEqual({ error: "invalid_state" });
	});
});
