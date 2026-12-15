# Extension end-to-end tests (ExTester)

These specs drive the **packaged extension inside a real VS Code** (downloaded
by [ExTester](https://github.com/redhat-developer/vscode-extension-tester),
pinned to `1.95.3`) — clicking through the Settings UI, the command palette,
and the webview. They're the only automated coverage of the panel /
CLI-runner plumbing end to end; the fast `npm test` (vitest) suite only
exercises the webview module in jsdom.

## What runs

| script | specs | binary |
|---|---|---|
| `npm run test:e2e` | what-if, scenario, optimize, compare, cost score, consent modals, demo, IAM policy, Free file/snapshot generation, opening a saved org report | Free (`cloudcosttree-free`) |
| `npm run test:e2e:pro` | Roots file / snapshot generation, IAM policy ARN-scoping | Roots devtest build (`cloudcosttree-pro`) |

The Free suite makes **no network calls** — the Free binary never touches AWS.

## Running locally

1. Build the CLI binary the Free suite invokes into `<repo-root>/bin/` (where
   `compareSnapshots`' own `execFileSync` setup helper looks — `__dirname/../../bin`):

   ```sh
   mkdir -p bin
   (cd cli && go build -o ../bin/cloudcosttree-free ./cmd/cloudcosttree)
   ```

   The Roots suite (`test:e2e:pro`) needs a Roots-licensed build of the official
   CloudCostTree binary at `bin/cloudcosttree-pro`; the maintainers run it
   before a release.

   `npm run test:e2e` / `test:e2e:pro` first generate `settings.free.json` /
   `settings.pro.json` (gitignored) pointing `cloudcosttree.binaryPath` at
   those binaries. To use another folder:
   `node test-e2e/write-ci-settings.mjs <binDir>`.

2. Run it (macOS/Windows need no display; Linux needs `xvfb-run -a` in front):

   ```sh
   cd vscode-extension
   npm run test:e2e          # Free
   npm run test:e2e:pro      # Roots
   ```

### Gotcha: stale `media/main.js`

A gitignored `media/main.js` build artifact can shadow `media/main.ts` in
vitest's module resolution and make the `npm test` item-1–5 render specs fail
locally. If that happens: `rm vscode-extension/media/main.js`.

## Not part of the per-pull-request checks

This suite drives a real VS Code and takes minutes, so it isn't run on every
pull request. Run it before a release or after a change to the
panel/CLI-runner plumbing — `RUN_E2E=1 ./scripts/check.sh` runs it after the
regular checks, or follow "Running locally" above.

**Headless status:** under `xvfb` on Linux, the specs that open the
CloudCostTree webview editor tab and then look for it via `new EditorView()
.getOpenEditorTitles()` don't find it — an ExTester/headless
webview-discovery problem, not a config bug. All of them pass on a real
desktop (macOS/Windows, or Linux with a real display), so that's where this
suite gives real coverage. The known-good CI-style setup — binaries in
`<repo-root>/bin/`, `data/prices.json` copied next to them,
`workbench.startupEditor: "none"` in the settings files — is baked into
`write-ci-settings.mjs` and `scripts/check.sh`.

If you add a spec that shells the CLI directly, remember it needs `-prices`
or a catalog next to the binary.
