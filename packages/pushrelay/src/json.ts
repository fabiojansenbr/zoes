// Go's relay forwards json.Compact of the payload's own bytes; re-stringifying would rewrite escapes and numbers.

const space = new Set([" ", "\t", "\n", "\r"]);

/** `json` without the whitespace outside its strings, as Go's json.Compact writes it. `json` must be valid JSON. */
export function compact(json: string): string {
	let out = "";
	let inString = false;
	for (let i = 0; i < json.length; i++) {
		const c = json[i]!;
		if (inString) {
			out += c;
			if (c === "\\") out += json[++i];
			else if (c === '"') inString = false;
		} else if (!space.has(c)) {
			out += c;
			if (c === '"') inString = true;
		}
	}
	return out;
}

/** The source text of `key`'s value in a compact JSON object, the last when repeated as Go keeps it; undefined when absent. */
export function rawField(object: string, key: string): string | undefined {
	let found: string | undefined;
	let i = 1;
	while (i < object.length - 1) {
		const keyEnd = skip(object, i);
		const name = JSON.parse(object.slice(i, keyEnd)) as string;
		const end = skip(object, keyEnd + 1);
		if (name === key) found = object.slice(keyEnd + 1, end);
		i = end + 1;
	}
	return found;
}

/** The index just past the value starting at `i`. */
function skip(s: string, i: number): number {
	let depth = 0;
	let inString = false;
	for (; i < s.length; i++) {
		const c = s[i]!;
		if (inString) {
			if (c === "\\") i++;
			else if (c === '"') {
				inString = false;
				if (depth === 0) return i + 1;
			}
		} else if (c === '"') inString = true;
		else if (c === "{" || c === "[") depth++;
		else if (c === "}" || c === "]") {
			if (--depth === 0) return i + 1;
			if (depth < 0) return i;
		} else if (depth === 0 && c === ",") return i;
	}
	return i;
}
