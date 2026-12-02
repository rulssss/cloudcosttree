import * as fs from "fs";
import * as path from "path";
import { By, EditorView, InputBox, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real button-driven E2E for "Generate File" on the FREE tier: writing a
// simulated change to a new folder (--write-changes) is free, so it must
// write the file exactly as Roots does, with no upgrade warning, and never
// touch the original input.
describe("CloudCostTree webview — Generate File on Free", function () {
  this.timeout(180000);

  // __dirname is out-e2e/ at runtime — see applyWhatIf.test.ts's fixture
  // comment for why this reaches back into the sibling test-e2e/ source dir.
  const fixtureDir = path.join(__dirname, "..", "test-e2e", "fixtures");
  const fixture = path.join(fixtureDir, "webapp.yaml");
  const generatedDir = path.join(fixtureDir, "webapp_cct");

  let browser: VSBrowser;

  before(async () => {
    // Clean slate: a leftover webapp_cct/ from a previous run would make
    // this test's "it was written" assertion meaningless.
    fs.rmSync(generatedDir, { recursive: true, force: true });
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    fs.rmSync(generatedDir, { recursive: true, force: true });
    await new EditorView().closeAllEditors();
  });

  it("writes the simulated change to a new folder, with no upgrade warning", async () => {
    const originalContent = fs.readFileSync(fixture, "utf8");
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
    // before any webview click in this same region. Only actually fires
    // here when this spec happens to run before applyWhatIf/scenario in
    // the suite's file order, but dismissing an empty notification list is
    // a no-op, so this is safe (and correct) regardless of run order.
    for (const n of await new Workbench().getNotifications()) {
      await n.dismiss();
    }

    const view = new WebView();
    await view.switchToFrame();
    try {
      const nodeNames = await view.findWebElements(By.className("cct-node-name"));
      let clicked = false;
      for (const el of nodeNames) {
        if ((await el.getText()).trim() === "web-server") {
          await el.click();
          clicked = true;
          break;
        }
      }
      expect(clicked).to.be.true;
      await browser.driver.sleep(500);

      // Instance type is a "searchable-select" (media/main.ts) — a button
      // opening a native VS Code QuickPick (panel.ts's
      // openInstanceTypePicker), not a plain <select>. Leave the webview
      // iframe to interact with it, then switch back.
      const pickerButton = await view.findWebElement(By.css(".cct-whatif-form button.cct-input"));
      await pickerButton.click();
      await view.switchBack();
      const picker = await InputBox.create();
      await picker.setText("m5.large");
      await picker.selectQuickPick("m5.large");
      await view.switchToFrame();

      const applyButton = await view.findWebElement(
        By.xpath('//button[contains(@class,"cct-btn-primary") and text()="Apply What-If"]')
      );
      await applyButton.click();
      await browser.driver.sleep(1000);

      const generateButton = await view.findWebElement(
        By.xpath('//button[contains(@class,"cct-btn") and text()="Generate File"]')
      );
      await generateButton.click();
      await browser.driver.sleep(3000);
    } finally {
      await view.switchBack();
    }

    const notifications = await new Workbench().getNotifications();
    let sawUpgradeWarning = false;
    for (const n of notifications) {
      const message = await n.getMessage();
      if (message.toLowerCase().includes("requires cloudcosttree")) {
        sawUpgradeWarning = true;
      }
      // Dismiss every notification we saw — a toast left on screen can
      // intercept clicks in a later spec's webview (confirmed live: this
      // exact toast blocked applyWhatIf.test.ts's iframe click when run
      // after this spec in the same VS Code session).
      await n.dismiss();
    }
    expect(sawUpgradeWarning, "expected no upgrade warning: --write-changes is free").to.be.false;
    expect(fs.existsSync(generatedDir), "expected webapp_cct/ to be written on Free").to.be.true;
    expect(fs.existsSync(path.join(generatedDir, "webapp_cct.yaml")), "expected webapp_cct/webapp_cct.yaml").to.be.true;
    // The original input must never be modified.
    expect(fs.readFileSync(fixture, "utf8")).to.equal(originalContent);
  });
});
