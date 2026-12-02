import * as fs from "fs";
import * as path from "path";
import { EditorView, VSBrowser, WebView, By, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real button-driven E2E for the "Select as Baseline for Compare" /
// "Compare with Baseline" command pair (README: "diff" via the UI). Both
// are VS Code commands, not webview buttons, so this drives the command
// palette rather than clicking inside the webview — still a real,
// end-to-end exercise of the extension's own registered commands.
describe("CloudCostTree webview — Compare with Baseline", function () {
  this.timeout(180000);

  // __dirname is out-e2e/ at runtime — see applyWhatIf.test.ts's fixture
  // comment for why this reaches back into the sibling test-e2e/ source dir.
  const fixtureDir = path.join(__dirname, "..", "test-e2e", "fixtures");
  const baseline = path.join(fixtureDir, "webapp.yaml");
  const current = path.join(fixtureDir, "webapp-current-e2e.yaml");

  let browser: VSBrowser;

  before(async () => {
    const baselineContent = fs.readFileSync(baseline, "utf8");
    // A larger instance type on web-server produces an unambiguous cost
    // increase for the comparison to show.
    const modified = baselineContent.replace("instance_type: t3.medium", "instance_type: m5.large");
    expect(modified).to.not.equal(baselineContent, "expected the t3.medium -> m5.large replacement to actually match");
    fs.writeFileSync(current, modified, "utf8");
    browser = VSBrowser.instance;
  });

  after(async () => {
    fs.rmSync(current, { force: true });
    await new EditorView().closeAllEditors();
  });

  it("selects a baseline, compares against a modified current file, and renders a read-only diff", async () => {
    const workbench = new Workbench();

    await browser.openResources(baseline);
    await browser.driver.sleep(1000);
    await workbench.executeCommand("CloudCostTree: Select as Baseline for Compare");
    await browser.driver.sleep(500);

    await browser.openResources(current);
    await browser.driver.sleep(1000);
    await workbench.executeCommand("CloudCostTree: Compare with Baseline");
    await browser.driver.sleep(5000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle, `expected a CloudCostTree comparison tab, got: ${titles.join(", ")}`).to.not.be.undefined;
    await editorView.openEditor(cctTitle!);

    const view = new WebView();
    await view.switchToFrame();
    try {
      const tileLabels = await view.findWebElements(By.className("cct-tile-label"));
      const labelTexts = await Promise.all(tileLabels.map((e) => e.getText().then((t) => t.toLowerCase())));
      expect(labelTexts).to.include("baseline");
      expect(labelTexts).to.include("current");
      expect(labelTexts).to.include("delta");

      // Comparison mode is read-only: clicking a tree node must NOT open a
      // what-if detail/form panel (see media/main.ts's buildTreeNode
      // readOnly param, threaded from !!state.comparison).
      const nodeNames = await view.findWebElements(By.className("cct-node-name"));
      expect(nodeNames.length).to.be.greaterThan(0);
      await nodeNames[0].click();
      await browser.driver.sleep(500);
      const whatIfForms = await view.findWebElements(By.className("cct-whatif-form"));
      expect(whatIfForms.length, "comparison view must stay read-only, no what-if form on node click").to.equal(0);
    } finally {
      await view.switchBack();
    }
  });
});
