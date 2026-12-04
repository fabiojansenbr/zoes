import { describe, expect, it } from "vitest";
import { appScheme } from "../src/shared/app-scheme.ts";

describe("the app's sign-in scheme", () => {
	it("is zoes for production and zoes-dev for the dev app", () => {
		expect(appScheme("zoes")).toBe("zoes");
		expect(appScheme("zoes-dev")).toBe("zoes-dev");
	});

	it.each([undefined, "", "anywhere", "ZOES", "zoes://", "https", "javascript", "zoes-dev "])("refuses %j rather than redirect to it", (value) => {
		expect(() => appScheme(value)).toThrow(/APP_SCHEME/);
	});
});
