import { execFileSync } from "child_process";
import * as fs from "fs";
import * as path from "path";
import { By, EditorView, InputBox, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real, QuickPick-driven E2E for "CloudCostTree: Compare History Snapshots"
// (extension.ts's runCompareSnapshotsFlow + panel.ts's
// createOrShowHistoryComparison). Unlike every other spec in this
// directory, this command never opens a file first and has no webview
// trigger button — it's command-palette-only, driving three native
// QuickPicks (before/after/tag) the same way applyWhatIf.test.ts drives the
// instance-type picker (see that file's own comment on switching out of the
// webview iframe to reach a native QuickPick).
describe("CloudCostTree webview — Compare History Snapshots", function () {
  this.timeout(180000);

  // Distinctive, timestamped names so this can never collide with a real
  // snapshot already saved on this machine, and so cleanup in after() is
  // unambiguous even if a previous run of this same spec crashed mid-test.
  const runId = Date.now();
  const nameBefore = `cct-e2e-before-${runId}`;
  const nameAfter = `cct-e2e-after-${runId}`;

  const fixtureDir = path.join(__dirname, "..", "test-e2e", "fixtures");
  const fixtureFile = path.join(fixtureDir, `compare-snapshots-e2e-${runId}.yaml`);

  // The same binary this suite's settings.free.json points
  // cloudcosttree.binaryPath at — invoked directly here purely as setup, to
  // get two real, differently-tagged snapshots into ~/.cloudcosttree/history
  // before the QuickPick flow under test ever runs. There's no need to also
  // drive "Save Snapshot" through the UI to get there; that flow already has
  // its own dedicated spec (saveSnapshotFree.test.ts).
  const binaryPath = path.join(__dirname, "..", "..", "bin", "cloudcosttree-free");

  function save(name: string, yaml: string): void {
    fs.writeFileSync(fixtureFile, yaml, "utf8");
    execFileSync(binaryPath, ["history", "save", name, fixtureFile, "-force"]);
  }

  let browser: VSBrowser;

  before(() => {
    browser = VSBrowser.instance;
    // "before": web-server (t2.large) + staging-worker, both tagged
    // team=platform.
    save(
      nameBefore,
      [
        "name: cct-e2e-compare-snapshots",
        "provider: aws",
        "region: us-east-1",
        "resources:",
        "  - type: ec2",
        "    name: web-server",
        "    instance_type: t2.large",
        "    tags:",
        "      team: platform",
        "  - type: ec2",
        "    name: staging-worker",
        "    instance_type: t3.small",
        "    tags:",
        "      team: platform",
      ].join("\n")
    );
    // "after": web-server resized (config change), staging-worker removed,
    // batch-worker added — same team=platform tag on everything, so
    // grouping by "team" below has real Added/Removed/Changed to show, all
    // in the one "platform" group (Moved stays empty, which is fine — the
    // point of this spec is that the flow works end to end, not covering
    // every TagGroupCompareResult branch; the null-array edge case for an
    // empty list is already covered by the jsdom-level "history comparison
    // mode" describe block in test/main.test.ts).
    save(
      nameAfter,
      [
        "name: cct-e2e-compare-snapshots",
        "provider: aws",
        "region: us-east-1",
        "resources:",
        "  - type: ec2",
        "    name: web-server",
        "    instance_type: t3.large",
        "    tags:",
        "      team: platform",
        "  - type: ec2",
        "    name: batch-worker",
        "    instance_type: t3.small",
        "    tags:",
        "      team: platform",
      ].join("\n")
    );
  });

  after(async () => {
    for (const name of [nameBefore, nameAfter]) {
      try {
        execFileSync(binaryPath, ["history", "delete", name]);
      } catch {
        // Best-effort: a failed run above may have already deleted these,
        // or never got far enough to create them.
      }
    }
    fs.rmSync(fixtureFile, { force: true });
    await new EditorView().closeAllEditors();
  });

  it("picks before/after snapshots and a tag key from real saved snapshots, then renders the flat before/after comparison", async () => {
    const workbench = new Workbench();

    // Same first-activation "Run Demo" toast concern as applyWhatIf.test.ts
    // (extension.ts's ensureWelcomeShown, async off onStartupFinished) —
    // left undismissed, it can steal focus from the very next interaction.
    // Every other spec here gets a free multi-second warm-up before its own
    // dismiss-loop runs (browser.openResources + a sleep, since their
    // command needs a file open first) — long enough for the toast to have
    // actually rendered by the time they dismiss it. This command needs no
    // open file, so without an explicit wait here the dismiss-loop below
    // used to run before the toast had appeared at all, leaving it free to
    // pop up moments later and swallow the command-palette keystrokes below
    // — confirmed live: InputBox.create()'s default 5000ms wait timed out
    // with no quick input ever located, meaning the command palette itself
    // never actually opened/registered the typed command.
    await browser.driver.sleep(3000);
    for (const n of await workbench.getNotifications()) {
      await n.dismiss();
    }
    await browser.driver.sleep(500);

    await workbench.executeCommand("CloudCostTree: Compare History Snapshots");
    await browser.driver.sleep(1500);

    // Belt-and-suspenders: if the toast still rendered late (e.g. a slower
    // CI machine), a second dismiss-pass here can't hurt — the command has
    // already been dispatched by this point either way.
    for (const n of await workbench.getNotifications()) {
      await n.dismiss();
    }

    // QuickPick 1/3: "before" snapshot.
    let picker = await InputBox.create();
    await picker.setText(nameBefore);
    await browser.driver.sleep(300);
    await picker.selectQuickPick(nameBefore);
    await browser.driver.sleep(500);

    // QuickPick 2/3: "after" snapshot.
    picker = await InputBox.create();
    await picker.setText(nameAfter);
    await browser.driver.sleep(300);
    await picker.selectQuickPick(nameAfter);
    await browser.driver.sleep(500);

    // QuickPick 3/3: group by the real "team" tag key both snapshots share
    // — proves availableTagKeys (extension.ts) actually found it from the
    // `history list` JSON, not just that "No grouping"/"Other tag key…"
    // are present.
    picker = await InputBox.create();
    await picker.selectQuickPick("team");

    // The panel opens as a new editor tab and runs a real `history compare`
    // subprocess — give it time the same way every other spec here does
    // after triggering a CLI-backed panel.
    await browser.driver.sleep(5000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle, `expected a CloudCostTree history-comparison tab, got: ${titles.join(", ")}`).to.not.be.undefined;
    expect(cctTitle).to.include(nameBefore);
    expect(cctTitle).to.include(nameAfter);
    await editorView.openEditor(cctTitle!);

    const view = new WebView();
    await view.switchToFrame();
    try {
      // Lowercased on both sides throughout this block: .cct-tile-label and
      // .cct-section-title are `text-transform: uppercase` in main.css, and
      // Selenium's WebElement.getText() returns the rendered (post-CSS)
      // text, not the raw DOM textContent — confirmed live (a first attempt
      // asserting exact-case text here failed even though the panel had
      // rendered correctly, screenshot showing "BEFORE (CCT-E2E-...)" in
      // caps for data that's genuinely lowercase everywhere else, e.g. in
      // the editor tab title).
      const tileLabels = await view.findWebElements(By.className("cct-tile-label"));
      const labelTexts = await Promise.all(tileLabels.map((e) => e.getText().then((t) => t.toLowerCase())));
      expect(labelTexts.some((t) => t.includes(nameBefore))).to.equal(true, `expected a "Before (${nameBefore})" tile`);
      expect(labelTexts.some((t) => t.includes(nameAfter))).to.equal(true, `expected an "After (${nameAfter})" tile`);
      expect(labelTexts).to.include("delta");
      expect(labelTexts).to.include("cost score");

      const sectionTitles = await view.findWebElements(By.className("cct-section-title"));
      const sectionTexts = await Promise.all(sectionTitles.map((e) => e.getText().then((t) => t.toLowerCase())));
      expect(sectionTexts.some((t) => t.startsWith("cost by type"))).to.equal(true);
      expect(sectionTexts.some((t) => t.startsWith("added"))).to.equal(true);
      expect(sectionTexts.some((t) => t.startsWith("removed"))).to.equal(true);
      expect(sectionTexts.some((t) => t.startsWith("changed"))).to.equal(true);
      // Proves --group-by-tag actually reached the CLI and rendered: the
      // allocation-by-tag section only ever appears when by_tag is present
      // (see buildHistoryComparisonView in media/main.ts).
      expect(sectionTexts).to.include("allocation by tag: team");

      // This mode has no resource tree/toolbar/what-if panel at all (see
      // media/main.ts's early-return branch for state.historyComparison) —
      // confirm it actually took that path rather than silently falling
      // back to the plain-analysis layout.
      expect(await view.findWebElements(By.className("cct-toolbar"))).to.have.length(0);
      expect(await view.findWebElements(By.className("cct-node"))).to.have.length(0);
    } finally {
      await view.switchBack();
    }
  });
});
