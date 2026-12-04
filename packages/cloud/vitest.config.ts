import { defineConfig } from "vitest/config";

// PGlite boots and migrates per test file, which takes seconds on a busy runner.
export default defineConfig({ test: { testTimeout: 30_000 } });
