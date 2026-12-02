import * as path from "path";
import { By, EditorView, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real button-driven E2E for the "⚡ Optimize" checklist — auto-builds a
// what-if scenario from the FinOps recommendations already shown, the same
// way the CLI's --optimize flag does, reusing the existing Scenario/Run
// Scenario pipeline once entries are built (see panel.ts's applyOptimize
// handler). Confirms: the button shows the right eligible count, safe fixes
// are pre-checked while a needs-review one (Multi-AZ) isn't, and applying
// the checked selection actually reduces cost for both safe resources.
describe("CloudCostTree webview — Optimize", function () {
  this.timeout(180000);

  const fixture = path.join(__dirname, "..", "test-e2e", "fixtures", "optimize.yaml");
  let browser: VSBrowser;

  before(async () => {
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    await new EditorView().closeAllEditors();
  });

  it("pre-checks safe fixes, leaves Multi-AZ unchecked, and applies the checked selection", async () => {
    const workbench = new Workbench();
    await workbench.executeCommand("CloudCostTree: Analyze Current File");
    await browser.driver.sleep(5000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle).to.not.be.undefined;
    await editorView.openEditor(cctTitle!);

    const view = new WebView();
    await view.switchToFrame();

    try {
      const optimizeButton = await view.findWebElement(
        By.xpath('//button[contains(@class,"cct-btn-primary") and starts-with(text(),"⚡ Optimize")]'),
      );
      const buttonLabel = await optimizeButton.getText();
      // "⚡ Optimize (N)" — N is every eligible recommendation (safe +
      // needs-review), at least the 3 this fixture is built to produce
      // (old-gen instance, gp2 volume, Multi-AZ).
      const eligibleCount = Number(buttonLabel.match(/\((\d+)\)/)?.[1]);
      expect(eligibleCount).to.be.at.least(3);

      await optimizeButton.click();
      await browser.driver.sleep(1000);

      // .cct-section-title is CSS text-transform: uppercase (main.css) —
      // getText() returns the rendered (uppercased) text, not the raw
      // textContent, same reason scenario.test.ts lowercases before
      // comparing its own section title.
      const sectionTitle = await view.findWebElement(By.className("cct-section-title")).then((e) => e.getText());
      expect(sectionTitle.toLowerCase()).to.equal("optimize");

      const checkboxes = await view.findWebElements(By.css('.cct-optimize-row input[type="checkbox"]'));
      expect(checkboxes.length).to.equal(eligibleCount);

      let checkedCount = 0;
      for (const box of checkboxes) {
        if (await box.isSelected()) checkedCount++;
      }
      // Exactly the two mechanically-safe fixes (old-gen instance, gp2
      // volume) are pre-checked — Multi-AZ (and any Graviton/Reserved-
      // Instance-candidate nudge db.m5.large also triggers) must not be.
      expect(checkedCount).to.equal(2);

      const reviewBadges = await view.findWebElements(By.xpath('//span[contains(@class,"cct-badge-severity") and contains(text(),"REVIEW")]'));
      expect(reviewBadges.length).to.be.at.least(1);

      const applyButton = await view.findWebElement(
        By.xpath('//button[contains(@class,"cct-btn-primary") and starts-with(text(),"Apply Selected")]'),
      );
      expect(await applyButton.getText()).to.include("(2)");
      await applyButton.click();
      await browser.driver.sleep(3000);

      // Both safe resources should now show a decreased (▼) price.
      const deltaDown = await view.findWebElements(By.className("cct-node-delta-down"));
      expect(deltaDown.length, "expected at least 2 resources with a ▼ delta after applying the optimize selection").to.be.greaterThan(1);
    } finally {
      await view.switchBack();
    }
  });
});
