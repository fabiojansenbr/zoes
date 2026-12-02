// A stand-in for github.com and api.github.com in the proof: it signs everyone in as one user.
import { createServer } from "node:http";

const user = { id: 4242, login: "octo", email: "octo@example.com" };

const server = createServer((req, res) => {
	const url = new URL(req.url ?? "/", "http://stub");
	const send = (status: number, body: unknown) => {
		res.writeHead(status, { "Content-Type": "application/json" });
		res.end(JSON.stringify(body));
	};
	if (req.headers["user-agent"] === undefined || !String(req.headers.accept ?? "").includes("json")) {
		if (url.pathname !== "/login/oauth/authorize") return send(400, { error: "needs User-Agent and Accept: application/json" });
	}
	if (req.method === "GET" && url.pathname === "/login/oauth/authorize") {
		const back = new URL(url.searchParams.get("redirect_uri")!);
		back.searchParams.set("code", `code-${Date.now()}`);
		back.searchParams.set("state", url.searchParams.get("state")!);
		res.writeHead(302, { Location: back.toString() });
		return res.end();
	}
	if (req.method === "POST" && url.pathname === "/login/oauth/access_token") {
		let raw = "";
		req.on("data", (c) => (raw += c));
		req.on("end", () => {
			const body = JSON.parse(raw) as { client_id?: string; client_secret?: string; code?: string };
			if (body.client_id !== process.env.GITHUB_CLIENT_ID || body.client_secret !== process.env.GITHUB_CLIENT_SECRET || !body.code) {
				return send(200, { error: "bad_verification_code" });
			}
			send(200, { access_token: `gho_${body.code}`, token_type: "bearer" });
		});
		return;
	}
	if (req.method === "GET" && url.pathname === "/user") {
		if (!String(req.headers.authorization ?? "").startsWith("Bearer gho_")) return send(401, { message: "Bad credentials" });
		return send(200, user);
	}
	send(404, { message: "Not Found" });
});

server.listen(0, "127.0.0.1", () => {
	const address = server.address();
	console.log(typeof address === "object" && address ? address.port : "");
});
