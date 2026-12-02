import * as path from "path";
import { By, EditorView, InputBox, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real button-driven E2E for the "+ Add to Scenario" / "Run Scenario" flow
// — the UI equivalent of the CLI's --scenario flag (see README's "What-if
// panel" section). Stages a what-if on two different resources, then runs
// them together and asserts the combined result actually reflects both.
describe("CloudCostTree webview — Add to Scenario / Run Scenario", function () {
  this.timeout(180000);

  // __dirname is out-e2e/ at runtime — see applyWhatIf.test.ts's fixture
  // comment for why this reaches back into the sibling test-e2e/ source dir.
  const fixture = path.join(__dirname, "..", "test-e2e", "fixtures", "webapp.yaml");
  let browser: VSBrowser;

  before(async () => {
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    await new EditorView().closeAllEditors();
  });

  async function selectTreeNode(view: WebView, name: string) {
    const nodeNames = await view.findWebElements(By.className("cct-node-name"));
    for (const el of nodeNames) {
      if ((await el.getText()).trim() === name) {
        await el.click();
        return;
      }
    }
    throw new Error(`tree node ${JSON.stringify(name)} not found`);
  }

  // The instance-type/instance-class field is a "searchable-select"
  // (media/main.ts) — a button that opens a native VS Code QuickPick
  // (panel.ts's openInstanceTypePicker), not a plain <select>, since the
  // real catalog is 1,300+ EC2 types/250+ RDS classes. Leaves the webview
  // iframe to interact with the QuickPick (native UI, not part of the
  // iframe DOM), then switches back before clicking Apply.
  async function applyWhatIf(view: WebView, optionText: string) {
    const pickerButton = await view.findWebElement(By.css(".cct-whatif-form button.cct-input"));
    await pickerButton.click();

    await view.switchBack();
    const picker = await InputBox.create();
    await picker.setText(optionText);
    await picker.selectQuickPick(optionText);
    await view.switchToFrame();

    const applyButton = await view.findWebElement(
      By.xpath('//button[contains(@class,"cct-btn-primary") and text()="Apply What-If"]')
    );
    await applyButton.click();
  }

  it("stages two resources and runs them as a combined scenario", async () => {
    const workbench = new Workbench();
    await workbench.executeCommand("CloudCostTree: Analyze Current File");
    await browser.driver.sleep(5000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle).to.not.be.undefined;
    await editorView.openEditor(cctTitle!);

    // A fresh install's first activation shows a one-time "CloudCostTree is
    // ready — Run Demo" toast (extension.ts's ensureWelcomeShown) — see
    // applyWhatIf.test.ts's identical dismiss step for why this is needed
    // before any webview click in this same region.
    for (const n of await new Workbench().getNotifications()) {
      await n.dismiss();
    }

    const view = new WebView();
    await view.switchToFrame();

    try {
      // First resource: web-server -> m5.large.
      await selectTreeNode(view, "web-server");
      await browser.driver.sleep(500);
      await applyWhatIf(view, "m5.large");
      await browser.driver.sleep(1000);

      const addToScenario = await view.findWebElement(
        By.xpath('//button[contains(@class,"cct-btn") and text()="＋ Add to Scenario"]')
      );
      await addToScenario.click();
      await browser.driver.sleep(1000);

      // One entry staged so far.
      let scenarioTitle = await view.findWebElement(By.className("cct-section-title")).then((e) => e.getText());
      expect(scenarioTitle.toLowerCase()).to.include("scenario (1 staged)");

      // Second resource: primary-db -> db.m5.xlarge (RDS instance class,
      // also a searchable-select — see applyWhatIf's own comment above).
      await selectTreeNode(view, "primary-db");
      await browser.driver.sleep(500);
      await applyWhatIf(view, "db.m5.xlarge");
      await browser.driver.sleep(1000);

      const addToScenario2 = await view.findWebElement(
        By.xpath('//button[contains(@class,"cct-btn") and text()="＋ Add to Scenario"]')
      );
      await addToScenario2.click();
      await browser.driver.sleep(1000);

      scenarioTitle = await view.findWebElement(By.className("cct-section-title")).then((e) => e.getText());
      expect(scenarioTitle.toLowerCase()).to.include("scenario (2 staged)");

      const runScenario = await view.findWebElement(
        By.xpath('//button[contains(@class,"cct-btn-primary") and starts-with(text(),"Run Scenario")]')
      );
      await runScenario.click();
      await browser.driver.sleep(3000);

      // Both resources should now show an increased (▲) price in the tree.
      const deltaUp = await view.findWebElements(By.className("cct-node-delta-up"));
      expect(deltaUp.length, "expected at least 2 resources with a ▲ delta after running the combined scenario").to.be.greaterThan(1);
    } finally {
      await view.switchBack();
    }
  });
});
