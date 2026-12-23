import { articles } from "./_content.js";
import { markdown } from "./_markdown.js";

export const getStaticPaths = () => articles.map((page) => ({ params: { slug: page.slug }, props: page }));

export const GET = ({ props, site }) => new Response(markdown(props, site), {
	headers: { "Content-Type": "text/markdown; charset=utf-8" },
});
