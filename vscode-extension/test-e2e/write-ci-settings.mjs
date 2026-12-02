// Writes test-e2e/settings.free.json and settings.pro.json — the VS Code
// settings the ExTester E2E suites run with — pointing
// cloudcosttree.binaryPath at binaries built in this checkout. They are
// generated (and gitignored), never committed: a committed absolute path
// would only ever match one developer's machine. `npm run test:e2e` and
// `test:e2e:pro` run this first (pretest scripts).
//
//   node test-e2e/write-ci-settings.mjs [binDir]
//
// binDir defaults to <repo-root>/bin — the same location compareSnapshots'
// own execFileSync setup helper resolves (__dirname/../../bin). The binaries
// must be named cloudcosttree-free and cloudcosttree-pro (.exe on Windows).

import { writeFileSync } from "node:fs";
import { join, resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url)); // <repo>/vscode-extension/test-e2e
const binDir = resolve(process.argv[2] ?? join(here, "..", "..", "bin"));
const exe = process.platform === "win32" ? ".exe" : "";

const base = {
  "git.openRepositoryInParentFolders": "never",
  "workbench.startupEditor": "none",
  "workbench.editor.enablePreview": false,
};

for (const [file, name, extra] of [
  ["settings.free.json", "cloudcosttree-free", {}],
  ["settings.pro.json", "cloudcosttree-pro", { "cloudcosttree.iamAccountId": "111122223333", "cloudcosttree.iamRegion": "us-east-1" }],
]) {
  const path = join(here, file);
  const cfg = { "cloudcosttree.binaryPath": join(binDir, name + exe), ...extra, ...base };
  writeFileSync(path, JSON.stringify(cfg, null, 2) + "\n");
  console.log(`${file} -> ${cfg["cloudcosttree.binaryPath"]}`);
}
