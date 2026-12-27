import { globSync, readFileSync, writeFileSync } from "node:fs";
import { join, posix } from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "astro/config";

const flatten = (root, href) => readFileSync(join(root, href), "utf8")
	.replace(/\/\*[^]*?\*\//g, "")
	.replace(/\s*\n\s*/g, "\n")
	.replace(/@import url\("(.+?)"\);/g, (_, url) => flatten(root, posix.resolve(posix.dirname(href), url)));

// A stylesheet request, and each @import behind it, holds up a phone's first paint.
const inlineStylesheets = {
	name: "inline-stylesheets",
	hooks: {
		"astro:build:done": ({ dir }) => {
			const root = fileURLToPath(dir);
			for (const page of globSync(join(root, "**/*.html"))) {
				const html = readFileSync(page, "utf8");
				writeFileSync(page, html.replace(/<link rel="stylesheet" href="(\/.+?)">/g,
					(_, href) => `<style>${flatten(root, href)}</style>`));
			}
		},
	},
};

export default defineConfig({
	site: "https://zoes.dev",
	// Emit docs/hosts.html, not docs/hosts/index.html: Cloudflare serves it at /docs/hosts, the canonical URL.
	build: { format: "preserve" },
	compressHTML: false,
	integrations: [inlineStylesheets],
});
