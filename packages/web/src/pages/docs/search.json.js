import { articles } from "./_content.js";
import { headingId } from "./_nav.js";

const decode = (s) => s.replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, "&");
const text = (html) => decode(html.replace(/<[^>]+>/g, " ")).replace(/\s+/g, " ").trim();

export const GET = () => {
	const index = articles.flatMap(({ href, title, html }) => {
		const [intro, ...sections] = html.split(/(?=<h[23]\b)/);
		return [
			{ href, title, heading: "", text: text(intro) },
			...sections.map((section) => {
				const [, attrs, inner, body] = section.match(/^<h[23]([^>]*)>(.*?)<\/h[23]>([\s\S]*)/);
				const heading = text(inner);
				return { href: href + "#" + headingId(attrs, heading), title, heading, text: text(body) };
			}),
		];
	});
	return Response.json(index);
};
