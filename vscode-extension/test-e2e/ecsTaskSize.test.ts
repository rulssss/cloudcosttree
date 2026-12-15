import * as path from "path";
import { By, EditorView, Key, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// An ECS service with no known task size is priced at the smallest Fargate
// task and says so; the What-If form's "Task vCPU" field sets the real size
// and the price goes up. Same open-panel -> switchToFrame -> click pattern
// as applyWhatIf.test.ts.
describe("CloudCostTree webview — ECS task size", function () {
  this.timeout(180000);

  const fixture = path.join(__dirname, "..", "test-e2e", "fixtures", "ecs.yaml");
  let browser: VSBrowser;

  before(async () => {
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    await new EditorView().closeAllEditors();
  });

  it("shows the assumed size and prices a real one from the What-If form", async () => {
    await new EditorView().openEditor(path.basename(fixture));
    await new Workbench().executeCommand("CloudCostTree: Analyze Current File");
    await browser.driver.sleep(5000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle, `expected a "CloudCostTree..." tab, got: ${titles.join(", ")}`).to.not.be.undefined;
    await editorView.openEditor(cctTitle!);

    for (const n of await new Workbench().getNotifications()) {
      await n.dismiss();
    }

    const view = new WebView();
    await view.switchToFrame();
    try {
      let clicked = false;
      for (const el of await view.findWebElements(By.className("cct-node-name"))) {
        // Rendered as "api ×4" (the service's desired count).
        if (/^api\b/.test((await el.getText()).trim())) {
          await el.click();
          clicked = true;
          break;
        }
      }
      expect(clicked, 'expected a tree node named "api"').to.be.true;
      await browser.driver.sleep(1500);

      const body = await view.findWebElement(By.css("body"));
      const bodyText = await body.getText();
      expect(bodyText, "the detail panel should disclose the assumed task size").to.include("smallest Fargate task size");
      // --with-usage can't measure a task size, so it must not be suggested.
      expect(bodyText, "no --with-usage nudge for an assumed task size").to.not.include("Add --with-usage");

      // The "Task vCPU" row's number input (media/main.ts buildWhatIfForm).
      const input = await view.findWebElement(
        By.xpath('//div[contains(@class,"cct-field-row")][label[normalize-space()="Task vCPU"]]//input')
      );
      await input.sendKeys("1");
      expect(
        await view.findWebElements(By.xpath('//label[normalize-space()="Task memory (GB)"]')),
        'expected a "Task memory (GB)" field too'
      ).to.have.length(1);

      // Enter submits the What-If form exactly like "Apply What-If" does,
      // without a mouse click a late notification toast (e.g. the previous
      // spec's "wrote IAM policy") can intercept.
      await input.sendKeys(Key.ENTER);
      await browser.driver.sleep(2500);

      const deltaUp = await view.findWebElements(By.className("cct-node-delta-up"));
      expect(deltaUp.length, "expected a ▲ delta badge after setting a bigger task size").to.be.greaterThan(0);
    } finally {
      await view.switchBack();
    }
  });
});
