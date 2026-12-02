import * as path from "path";
import { By, CheckboxSetting, EditorView, ModalDialog, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real, button-driven E2E for the --with-usage consent flow (extension.ts's
// ensureUsageConsent) and the resulting notice banner (media/main.ts's
// buildNoticeBanner) — opens the packaged extension in an actual VS Code
// window, flips the real Settings UI checkbox (not settings.json by hand,
// so onDidChangeConfiguration fires exactly the way a real user's click
// would), and asserts against the real modal dialog and the real webview
// DOM. Runs against the Free binary only (settings.free.json) — no AWS
// credentials needed, since license_gate.go's fetchUsageRecommendations
// returns before making any AWS call at all on Free, only printing the
// upgrade note this test asserts on.
describe("CloudCostTree — --with-usage consent flow (Free)", function () {
  this.timeout(180000);

  const fixture = path.join(__dirname, "..", "test-e2e", "fixtures", "webapp.yaml");
  let browser: VSBrowser;

  // findSettingByID can race the Settings tree's own load/index on the very
  // first open of a session (observed: 0 results immediately after
  // openSettings(), then found fine moments later) — retry rather than
  // adding one fixed sleep that would either be too short under load or
  // waste time once the tree's already warm.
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
    browser = VSBrowser.instance;
    // globalState (where the consent "yes" is stored) persists across
    // ExTester runs — reset it so the one-time modal actually appears
    // this run, the same way it would for a machine that's never seen it.
    await new Workbench().executeCommand("CloudCostTree: Reset AWS Consent Prompts");
    await browser.driver.sleep(500);
    await browser.openResources(fixture);
  });

  after(async () => {
    // Best-effort: leave the setting off for whichever test runs next,
    // regardless of which assertion below failed.
    try {
      const checkbox = await withUsageCheckbox();
      if (await checkbox.getValue()) {
        await checkbox.setValue(false);
      }
    } catch {
      // already off, or the settings tab isn't in a state to check — fine.
    }
    await new EditorView().closeAllEditors();
  });

  it("shows a one-time modal when the setting is turned on, and reverts the checkbox on Cancel", async () => {
    const checkbox = await withUsageCheckbox();
    expect(await checkbox.getValue(), "expected cloudcosttree.withUsage to start off").to.equal(false);

    await checkbox.setValue(true);
    await browser.driver.sleep(1000);

    const dialog = new ModalDialog();
    const message = await dialog.getMessage();
    expect(message).to.contain("enable usage-aware analysis");

    const details = await dialog.getDetails();
    expect(details).to.contain("read-only");
    expect(details).to.contain("default credential chain");
    expect(details).to.contain("CloudCostTree Roots only");

    await dialog.pushButton("Cancel");
    await browser.driver.sleep(1000);

    const checkboxAfter = await withUsageCheckbox();
    expect(await checkboxAfter.getValue(), "declining the modal should revert the checkbox").to.equal(false);
  });

  it("keeps the setting on after accepting, and the Analyze panel shows the Free upgrade-nudge notice banner (Free pill, not Roots)", async () => {
    const checkbox = await withUsageCheckbox();
    await checkbox.setValue(true);
    await browser.driver.sleep(1000);

    const dialog = new ModalDialog();
    await dialog.pushButton("Enable");
    await browser.driver.sleep(500);

    const checkboxAfter = await withUsageCheckbox();
    expect(await checkboxAfter.getValue(), "accepting the modal should leave the checkbox on").to.equal(true);

    // Closes the Settings tab along with everything else, including the
    // fixture itself — "Analyze Current File" (resolveTargetPath,
    // extension.ts) falls back to the active text editor when invoked with
    // no URI (as executeCommand does here), so without reopening the
    // fixture there's nothing active for it to resolve, and it just shows
    // its own "open or select an infrastructure file" warning instead of
    // ever reaching CostTreePanel.
    await new EditorView().closeAllEditors();
    await browser.openResources(fixture);
    const workbench = new Workbench();
    await workbench.executeCommand("CloudCostTree: Analyze Current File");
    await browser.driver.sleep(6000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle, `expected a "CloudCostTree..." tab, got: ${titles.join(", ")}`).to.not.be.undefined;
    await editorView.openEditor(cctTitle!);

    const view = new WebView();
    await view.switchToFrame();
    try {
      const notice = await view.findWebElement(By.className("cct-notice"));
      const noticeText = await notice.getText();
      // Official build on Free: "--with-usage requires CloudCostTree Roots";
      // a build from source: "--with-usage reads live data ... part of
      // CloudCostTree Roots (official build)".
      expect(noticeText).to.match(/--with-usage\s+(requires|reads\s+live\s+data\s+from\s+your\s+own\s+AWS\s+account,\s+which\s+is\s+part\s+of)\s+CloudCostTree\s+Roots/);

      // media/main.ts's buildToolbar always renders exactly one plan-tier
      // pill now (a persistent Free/Roots indicator, independent of whether
      // --with-usage actually ran — see its own "Persistent plan
      // indicator" comment), so "cct-usage-pill" alone no longer
      // distinguishes "real usage data was used." What must hold on Free
      // is that the ONE pill present reads "Free," never "Roots" — proving
      // this run's --with-usage request didn't get treated as if it
      // succeeded.
      const pills = await view.findWebElements(By.className("cct-usage-pill"));
      expect(pills, "expected exactly one plan-tier pill").to.have.lengthOf(1);
      const pillText = await pills[0].getText();
      expect(pillText.trim(), "Free never actually calls AWS, so the pill must read Free, not Roots").to.equal("Free");
    } finally {
      await view.switchBack();
    }
  });
});
