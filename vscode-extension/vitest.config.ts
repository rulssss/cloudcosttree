import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    environment: "jsdom",
    include: ["test/**/*.test.ts"],
  },
  resolve: {
    // The webview module under test is TypeScript source (media/main.ts).
    // esbuild.js ALSO emits media/main.js — an IIFE bundle with no named
    // exports, for the packaged extension. Vite's default extension order
    // resolves ".js" before ".ts", so once `npm run compile` has run (as it
    // does in scripts/check.sh, right before the tests), `import("../media/
    // main")` picks up that bundle instead of the source and every named
    // export the tests reach for (truncateChartLabel, …) is undefined.
    // Prefer ".ts" so the tests always drive the real source.
    extensions: [".ts", ".mts", ".mjs", ".js", ".tsx", ".jsx", ".json"],
  },
});
