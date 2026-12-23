import { articles } from "./docs/_content.js";
import { markdown } from "./docs/_markdown.js";

export const GET = ({ site }) => new Response(articles.map((page) => markdown(page, site)).join("\n---\n\n"));
