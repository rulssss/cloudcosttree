// Flat ESLint config.
//
// tsconfig.json already runs `strict` + noUnusedLocals + noUnusedParameters,
// so eslint's job here is only the things tsc can't see. The full
// recommendedTypeChecked set is too noisy for this codebase (it passes
// plain CLI JSON around, so no-unsafe-* / restrict-template-expressions
// fire constantly), so instead: eslint's plain `recommended` +
// typescript-eslint's non-type-checked `recommended`, plus a hand-picked
// set of type-aware rules that catch actual bugs.
//
// Run: npm run lint   (scripts/check.sh runs it too)

const js = require("@eslint/js");
const tseslint = require("typescript-eslint");

module.exports = tseslint.config(
  {
    ignores: [
      "dist/**",
      "out/**",
      "out-e2e/**",
      "media/*.js",
      "media/*.js.map",
      // Build / tool config files — not part of any tsconfig's `include`,
      // and not worth their own lint pass.
      "esbuild.js",
      "eslint.config.js",
      "vitest.config.ts",
      ".mocharc-e2e.js",
      "**/*.mjs",
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    languageOptions: {
      parserOptions: {
        projectService: true,
        tsconfigRootDir: __dirname,
      },
    },
    rules: {
      // tsc's noUnusedLocals/noUnusedParameters already covers this, and
      // handles the `_`-prefixed "intentionally unused" convention.
      "@typescript-eslint/no-unused-vars": "off",
      // The webview and CLI-runner code passes plain CLI JSON around;
      // banning `any` outright just pushes people to `unknown` + casts.
      "@typescript-eslint/no-explicit-any": "off",

      // Type-aware rules worth the extra parse — each catches a real bug
      // class tsc's own checks miss.
      "@typescript-eslint/no-floating-promises": "error",
      "@typescript-eslint/no-misused-promises": "error",
      "@typescript-eslint/await-thenable": "error",
      "@typescript-eslint/no-unnecessary-type-assertion": "error",
      "@typescript-eslint/no-base-to-string": "error",
      eqeqeq: ["error", "always", { null: "ignore" }],
    },
  },
  {
    // Test files: chai's `expect(x).to.be.true` is a bare property access by
    // design, and a test that forgets an await fails loudly in the runner.
    files: ["test/**/*.ts", "test-e2e/**/*.ts"],
    rules: {
      "@typescript-eslint/no-unused-expressions": "off",
      "@typescript-eslint/no-floating-promises": "off",
      "@typescript-eslint/require-await": "off",
    },
  },
);
