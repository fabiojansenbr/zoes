import TurndownService from "turndown";
import { tables } from "turndown-plugin-gfm";
import { PAGES } from "./_nav.js";

const files = new Map(PAGES.map(({ href, slug }) => [href, `/docs/${slug}.md`]));
const converter = new TurndownService({ headingStyle: "atx", codeBlockStyle: "fenced", bulletListMarker: "-" });
converter.use(tables);
// Shell pipelines and CLI placeholders like <name|path> must stay inside one table cell.
converter.addRule("tableCell", {
	filter: ["td", "th"],
	replacement: (content, node) => (node.previousSibling ? " " : "| ") + content.replaceAll("|", "\\|") + " |",
});

export function markdown({ html, href }, site) {
	// Keep fragment links on the HTML page, where the original heading IDs exist.
	const source = new URL(href, site);
	const article = html
		.replace(/href="([#/][^"]*)"/g, (_, path) => `href="${new URL(files.get(path) ?? path, source)}"`)
		.replace(/<(\/?)kbd>/g, "<$1code>");
	return converter.turndown(article).replace(/^(# .+)$/m, `$1\n\nSource: ${source}`) + "\n";
}
