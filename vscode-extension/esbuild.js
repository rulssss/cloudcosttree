// Bundles both halves of the extension:
//   - src/extension.ts   -> dist/extension.js   (Node, runs in the extension host)
//   - media/main.ts      -> media/main.js       (browser, runs inside the webview)
//
// The webview bundle deliberately includes chart.js and html-to-image
// (bundled locally, no CDN) so the panel works fully offline, consistent
// with the rest of CloudCostTree's offline-first design.
const esbuild = require("esbuild");

const watch = process.argv.includes("--watch");
const production = process.argv.includes("--production");

const sharedOptions = {
  bundle: true,
  minify: production,
  sourcemap: !production,
  logLevel: "info",
};

async function build() {
  const extensionCtx = await esbuild.context({
    ...sharedOptions,
    entryPoints: ["src/extension.ts"],
    outfile: "dist/extension.js",
    platform: "node",
    format: "cjs",
    target: "node18",
    external: ["vscode"],
  });

  const webviewCtx = await esbuild.context({
    ...sharedOptions,
    entryPoints: ["media/main.ts"],
    outfile: "media/main.js",
    platform: "browser",
    format: "iife",
    target: "es2020",
  });

  if (watch) {
    await Promise.all([extensionCtx.watch(), webviewCtx.watch()]);
    console.log("watching for changes...");
  } else {
    await Promise.all([extensionCtx.rebuild(), webviewCtx.rebuild()]);
    await Promise.all([extensionCtx.dispose(), webviewCtx.dispose()]);
  }
}

build().catch((err) => {
  console.error(err);
  process.exit(1);
});
