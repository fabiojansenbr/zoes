import { globSync, readFileSync, writeFileSync } from "node:fs";
import { join, posix } from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "astro/config";
import { optimize } from "svgo";

const flatten = (root, href) => readFileSync(join(root, href), "utf8")
	.replace(/\/\*[^]*?\*\//g, "")
	.replace(/\s*\n\s*/g, "\n")
	.replace(/@import url\("(.+?)"\);/g, (_, url) => flatten(root, posix.resolve(posix.dirname(href), url)));

// Classes a script file adds are invisible here, so pages that load one keep every rule.
const prune = (css, html) => {
	if (/<script[^>]*( src=|>\s*import)/.test(html)) return css;
	const words = new Set(html.match(/[\w-]+/g));
	const used = selector => (selector.match(/\.[a-z][\w-]*/gi) ?? []).every(name => words.has(name.slice(1)));
	return css.replace(/([^{}]+)\{[^{}]*\}/g, (rule, selectors) =>
		/[;(@]/.test(selectors) || selectors.split(",").some(used) ? rule : "");
};

// Skips the SVGs in Astro templates: svgo can't parse their valueless data-astro-cid.
const kitIcon = /<svg(?![^>]*data-astro-cid)[^]*?<\/svg>/g;
const shortened = new Map();
const shorten = (svg) => {
	if (!shortened.has(svg)) shortened.set(svg, optimize(svg, { floatPrecision: 2, plugins: ["convertPathData"] }).data);
	return shortened.get(svg);
};

// A stylesheet request, and each @import behind it, holds up a phone's first paint. So does HTML over about 43 KB compressed, by one more round trip.
const inlineStylesheets = {
	name: "inline-stylesheets",
	hooks: {
		"astro:build:done": ({ dir }) => {
			const root = fileURLToPath(dir);
			for (const page of globSync(join(root, "**/*.html"))) {
				const html = readFileSync(page, "utf8");
				writeFileSync(page, html.replace(/<link rel="stylesheet" href="(\/.+?)">/g,
					(_, href) => `<style>${prune(flatten(root, href), html)}</style>`)
					.replace(kitIcon, shorten));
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
