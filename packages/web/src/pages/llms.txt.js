import overview from "./_llms.txt?raw";
import { articles } from "./docs/_content.js";

export const GET = ({ site }) => {
	const links = articles.map(({ slug, title, description }) => `- [${title}](${new URL(`/docs/${slug}.md`, site)}): ${description}`);
	links.push(`- [All docs](${new URL("/llms-full.txt", site)}): All guides and references in one Markdown file.`);
	return new Response(overview.replace("<!-- docs -->", links.join("\n")));
};
