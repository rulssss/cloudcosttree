import * as fs from "fs";
import * as path from "path";
import { By, EditorView, InputBox, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real button-driven E2E for "Generate File" on the PRO tier — must
// actually write the simulated change to a new "webapp_cct" folder next to
// the original, and never touch the original itself (see README's
// "Writing simulated changes to disk" section). Run separately from the
// Free-tier spec via `npm run test:e2e:pro` (see package.json), with
// cloudcosttree.binaryPath pointed at a Roots-activated binary (settings.pro.json)
// — the invoking shell must also set HOME to a scratch dir where that
// binary's devtest Roots cert is already activated, so this never touches
// the real user's ~/.cloudcosttree state.
describe("CloudCostTree webview — Generate File on Roots", function () {
  this.timeout(180000);

  // __dirname is out-e2e/ at runtime — see applyWhatIf.test.ts's fixture
  // comment for why this reaches back into the sibling test-e2e/ source dir.
  const fixtureDir = path.join(__dirname, "..", "test-e2e", "fixtures");
  const fixture = path.join(fixtureDir, "webapp.yaml");
  const generatedDir = path.join(fixtureDir, "webapp_cct");
  const originalContent = fs.readFileSync(fixture, "utf8");

  let browser: VSBrowser;

  before(async () => {
    fs.rmSync(generatedDir, { recursive: true, force: true });
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    fs.rmSync(generatedDir, { recursive: true, force: true });
    await new EditorView().closeAllEditors();
  });

  it("writes the simulated change to a new webapp_cct/ folder, original untouched", async () => {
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
    // before any webview click in this same region. This is the first spec
    // in the Roots suite's file list, so it hits a genuinely fresh install
    // every run.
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

    expect(fs.existsSync(generatedDir), "expected webapp_cct/ to be written on Roots").to.be.true;
    const generatedFile = path.join(generatedDir, "webapp_cct.yaml");
    expect(fs.existsSync(generatedFile), "expected webapp_cct/webapp_cct.yaml").to.be.true;
    const generatedContent = fs.readFileSync(generatedFile, "utf8");
    expect(generatedContent).to.include("m5.large");

    // The original input must never be modified.
    const originalAfter = fs.readFileSync(fixture, "utf8");
    expect(originalAfter).to.equal(originalContent);
  });
});
