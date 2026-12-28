export const repo = "https://github.com/usezoes/zoes";

const metadata = await fetch("https://api.github.com/repos/usezoes/zoes", { signal: AbortSignal.timeout(3000) })
	.then(response => response.ok ? response.json() : null)
	.catch(() => null);
export const stars = metadata?.stargazers_count?.toLocaleString("en-US");
