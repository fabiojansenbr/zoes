import { describe, expect, it } from "vitest";
import { compact, rawField } from "../src/json.ts";

describe("json", () => {
	it("compacting keeps strings, escapes and numbers byte for byte", () => {
		expect(compact(' { "a" : "x \\" y\\u003c" ,\n "b" : [ 1.0 , 1e3 ] } ')).toBe('{"a":"x \\" y\\u003c","b":[1.0,1e3]}');
	});

	it("a field's source text is found whatever comes before it, the last when repeated", () => {
		const o = '{"handle":"h,}","n":[{"x":"]"}],"payload":{"aps":{"alert":"a"}},"payload":{"aps":{}},"z":null}';
		expect(rawField(o, "payload")).toBe('{"aps":{}}');
		expect(rawField(o, "n")).toBe('[{"x":"]"}]');
		expect(rawField(o, "z")).toBe("null");
		expect(rawField('{"a":1}', "payload")).toBeUndefined();
		expect(rawField("{}", "payload")).toBeUndefined();
	});
});
