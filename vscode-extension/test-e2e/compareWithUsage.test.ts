import * as fs from "fs";
import * as path from "path";
import { By, CheckboxSetting, EditorView, ModalDialog, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real, button-driven E2E for the "diff --with-usage" bug this session
// fixed: cmd/cloudcosttree/cli.go's parseDiffCLI never recognized
// -with-usage at all (a hard "unknown flag" CLI error, not a soft
// degrade), even though cliRunner.ts's compareFiles has passed it whenever
// cloudcosttree.withUsage is on since before this fix existed — so any Roots
// user with the setting enabled got a raw CLI error instead of a diff every
// time they used Compare. Runs against the Free binary only
// (settings.free.json), same reasoning as withUsageConsent.test.ts: Free
// never makes a real AWS call (fetchUsageRecommendations/
// withUsagePreEstimateHooks both gate on license.IsPro() before touching
// the network), so this needs no AWS credentials — it's purely confirming
// the flag reaches a real `diff` invocation and the run completes instead
// of erroring.
describe("CloudCostTree webview — Compare with Baseline, with --with-usage enabled", function () {
  this.timeout(180000);

  const fixtureDir = path.join(__dirname, "..", "test-e2e", "fixtures");
  const baseline = path.join(fixtureDir, "webapp.yaml");
  const current = path.join(fixtureDir, "webapp-current-with-usage-e2e.yaml");

  let browser: VSBrowser;

  // Same retry as withUsageConsent.test.ts's own helper — findSettingByID
  // can race the Settings tree's first load.
  async function withUsageCheckbox(): Promise<CheckboxSetting> {
    const settings = await new Workbench().openSettings();
    for (let attempt = 0; attempt < 5; attempt++) {
      const setting = (await settings.findSettingByID("cloudcosttree.withUsage")) as CheckboxSetting | undefined;
      if (setting) return setting;
      await new Promise((r) => setTimeout(r, 1000));
    }
    throw new Error("cloudcosttree.withUsage setting never appeared in the Settings UI");
  }

  before(async () => {
    const baselineContent = fs.readFileSync(baseline, "utf8");
    const modified = baselineContent.replace("instance_type: t3.medium", "instance_type: m5.large");
    expect(modified).to.not.equal(baselineContent, "expected the t3.medium -> m5.large replacement to actually match");
    fs.writeFileSync(current, modified, "utf8");
    browser = VSBrowser.instance;

    // Same ordering as withUsageConsent.test.ts's own before(): an editor
    // has to actually be open and the window settled before
    // Workbench.openSettings()'s command-palette input box is interactable
    // — calling it as the very first thing after VSBrowser.instance (no
    // file open yet) throws ElementNotInteractableError.
    await browser.openResources(baseline);
    await browser.driver.sleep(1000);

    const checkbox = await withUsageCheckbox();
    if (!(await checkbox.getValue())) {
      await checkbox.setValue(true);
      await browser.driver.sleep(1000);
      await new ModalDialog().pushButton("Enable");
      await browser.driver.sleep(500);
    }
  });

  after(async () => {
    fs.rmSync(current, { force: true });
    try {
      const checkbox = await withUsageCheckbox();
      if (await checkbox.getValue()) {
        await checkbox.setValue(false);
        // Without this, closeAllEditors() below can hit
        // ElementNotInteractableError on the Settings tab's close button —
        // the checkbox's own change handler (writing settings.json,
        // possibly re-rendering the settings list) hasn't settled yet.
        await browser.driver.sleep(500);
      }
    } catch {
      // already off, or the settings tab isn't in a state to check — fine.
    }
    try {
      // Best-effort, same as the checkbox block above: unlike
      // compare.test.ts's own after() (2 plain-file tabs), this test can
      // leave 3-4 tabs open (baseline, current, the CloudCostTree
      // comparison webview, sometimes Settings) — VS Code only renders a
      // background tab's own close (x) on hover, and closeAllEditors()
      // walking through them without one can hit
      // ElementNotInteractableError on whichever tab wasn't focused. Worth
      // retrying, but never worth failing the suite over: every assertion
      // this test cares about already ran inside it() above.
      await new EditorView().closeAllEditors();
    } catch {
      // A leftover tab here is a pre-existing risk in this suite already —
      // every other spec's own before()/it() opens (or reuses) whatever
      // file it needs via browser.openResources() rather than assuming a
      // clean slate, so this doesn't introduce a new failure mode for
      // whichever spec runs next in the same VS Code session.
    }
  });

  it("compares with --with-usage on and renders a real diff instead of the CLI's old 'unknown flag' error", async () => {
    const workbench = new Workbench();

    await browser.openResources(baseline);
    await browser.driver.sleep(1000);
    await workbench.executeCommand("CloudCostTree: Select as Baseline for Compare");
    await browser.driver.sleep(500);

    await browser.openResources(current);
    await browser.driver.sleep(1000);
    await workbench.executeCommand("CloudCostTree: Compare with Baseline");
    await browser.driver.sleep(6000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle, `expected a CloudCostTree comparison tab, got: ${titles.join(", ")}`).to.not.be.undefined;
    await editorView.openEditor(cctTitle!);

    const view = new WebView();
    await view.switchToFrame();
    try {
      // The pre-fix regression: parseDiffCLI's "unknown flag" error surfaced
      // as this exact error banner instead of a report — if the fix
      // regresses, this is what would come back.
      const errorBanners = await view.findWebElements(By.className("cct-error"));
      expect(errorBanners, "expected no error banner — diff --with-usage used to hard-fail here").to.have.lengthOf(0);

      const tileLabels = await view.findWebElements(By.className("cct-tile-label"));
      const labelTexts = await Promise.all(tileLabels.map((e) => e.getText().then((t) => t.toLowerCase())));
      expect(labelTexts).to.include("baseline");
      expect(labelTexts).to.include("current");
      expect(labelTexts).to.include("delta");

      // Proves -with-usage actually reached runDiff (rather than being
      // silently dropped): Free's real upgrade note, from
      // withUsagePreEstimateHooks/fetchUsageRecommendations gating on
      // license.IsPro(), same text withUsageConsent.test.ts asserts for
      // "analyze".
      const notice = await view.findWebElement(By.className("cct-notice"));
      const noticeText = await notice.getText();
      // Official build on Free: "--with-usage requires CloudCostTree Roots";
      // a build from source: "--with-usage reads live data ... part of
      // CloudCostTree Roots (official build)".
      expect(noticeText).to.match(/--with-usage\s+(requires|reads\s+live\s+data\s+from\s+your\s+own\s+AWS\s+account,\s+which\s+is\s+part\s+of)\s+CloudCostTree\s+Roots/);

      const pills = await view.findWebElements(By.className("cct-usage-pill"));
      expect(pills, "expected exactly one plan-tier pill").to.have.lengthOf(1);
      const pillText = await pills[0].getText();
      expect(pillText.trim(), "Free never actually calls AWS, so the pill must read Free, not Roots").to.equal("Free");
    } finally {
      await view.switchBack();
    }
  });
});
