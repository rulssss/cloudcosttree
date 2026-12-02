import * as path from "path";
import { By, EditorView, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real, button-driven E2E for the Cost Score summary tile (see
// media/main.ts's appendScoreTile) — opens the packaged extension in an
// actual VS Code window, runs a real analysis, and asserts the tile is
// present with a real "<grade> (<numeric>/100)" value, the same
// open-panel -> switchToFrame -> findWebElement pattern as
// applyWhatIf.test.ts.
describe("CloudCostTree webview — Cost Score", function () {
  this.timeout(180000);

  const fixture = path.join(__dirname, "..", "test-e2e", "fixtures", "webapp.yaml");

  let browser: VSBrowser;

  before(async () => {
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    await new EditorView().closeAllEditors();
  });

  it("renders a Cost Score tile with a real grade and number", async () => {
    const workbench = new Workbench();
    await workbench.executeCommand("CloudCostTree: Analyze Current File");
    await browser.driver.sleep(5000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle, `expected a "CloudCostTree..." tab, got: ${titles.join(", ")}`).to.not.be.undefined;
    await editorView.openEditor(cctTitle!);

    const view = new WebView();
    await view.switchToFrame();

    try {
      // .cct-tile-label is CSS text-transform: uppercase (main.css) —
      // Selenium's getText() returns the rendered (visually-uppercased)
      // text, not the raw DOM textContent, so match case-insensitively
      // the same way compare.test.ts's tile-label assertions already do.
      const tileLabels = await view.findWebElements(By.className("cct-tile-label"));
      const labelTexts = await Promise.all(tileLabels.map((e) => e.getText().then((t) => t.toLowerCase())));
      expect(labelTexts).to.include("cost score");

      const scoreIndex = labelTexts.indexOf("cost score");
      const tileValues = await view.findWebElements(By.className("cct-tile-value"));
      const scoreValueText = await tileValues[scoreIndex].getText();
      expect(scoreValueText, `expected a "<grade> (<n>/100)" value, got "${scoreValueText}"`).to.match(/^[A-F] \(\d{1,3}\/100\)$/);

      // Color-coding: the value element should carry one of the three
      // grade classes (media/main.css's cct-score-good/fair/poor), not
      // just the bare cct-tile-value class.
      const className = await tileValues[scoreIndex].getAttribute("class");
      expect(className).to.match(/cct-score-(good|fair|poor)/);
    } finally {
      await view.switchBack();
    }
  });
});
