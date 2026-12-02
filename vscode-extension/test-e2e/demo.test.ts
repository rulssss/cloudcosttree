import { By, EditorView, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real, button-driven E2E for "CloudCostTree: Run Demo" — the whole point
// of this command is that it works with NO file open and NO workspace
// resource of the user's own, so unlike every other e2e test in this
// directory this one deliberately never calls browser.openResources()
// first. Same open-panel -> switchToFrame -> findWebElement pattern as
// costScore.test.ts, just proving the zero-input claim specifically.
describe("CloudCostTree webview — Run Demo", function () {
  this.timeout(180000);

  let browser: VSBrowser;

  before(async () => {
    browser = VSBrowser.instance;
  });

  after(async () => {
    await new EditorView().closeAllEditors();
  });

  it("renders a real cost tree with no file open", async () => {
    const workbench = new Workbench();
    await workbench.executeCommand("CloudCostTree: Run Demo");
    await browser.driver.sleep(5000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle, `expected a "CloudCostTree..." tab, got: ${titles.join(", ")}`).to.not.be.undefined;
    await editorView.openEditor(cctTitle!);

    const view = new WebView();
    await view.switchToFrame();

    try {
      // web-server/orders-db are the demo's own bundled resource names (see
      // media/demo.yaml) — their presence confirms the real CLI ran against
      // the bundled example, not an empty/error state.
      const nodeNames = await view.findWebElements(By.className("cct-node-name"));
      const nameTexts = await Promise.all(nodeNames.map((el) => el.getText().then((t) => t.trim())));
      expect(nameTexts).to.include("web-server");
      expect(nameTexts).to.include("orders-db");

      const costEls = await view.findWebElements(By.className("cct-node-cost"));
      const costTexts = await Promise.all(costEls.map((el) => el.getText()));
      expect(costTexts.some((t) => /\$\d/.test(t)), `expected at least one real dollar figure, got: ${costTexts.join(", ")}`).to.be.true;
    } finally {
      await view.switchBack();
    }
  });
});
