import { PAGES } from "./_nav.js";

const sources = import.meta.glob("./*.astro", { query: "?raw", import: "default", eager: true });

export const articles = PAGES.map((page) => {
	const source = sources[`./${page.slug}.astro`];
	// Skip the UI illustrations, which contain example conversations and controls.
	const html = source.match(/<article>([\s\S]*)<\/article>/)[1]
		.replace(/<figure\b[\s\S]*?<\/figure>|<Fragment [^>]*\/>/g, "")
		.replace(/<span class="callout-title">(.*?)<\/span>/g, "<strong>$1.</strong> ");
	return { ...page, html, description: source.match(/<Docs .*?description="([^"]+)"/)[1] };
});
