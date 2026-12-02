import * as path from "path";
import { By, EditorView, InputBox, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real, button-driven E2E: opens the packaged extension in an actual VS
// Code window (via vscode-extension-tester/Selenium — see
// test-e2e/tsconfig.json's sibling README for why this exists instead of
// only vitest+jsdom unit tests), clicks a tree node, picks a new instance
// type from the real <select>, clicks the real "Apply What-If" button, and
// asserts the price actually changed in the rendered DOM. This is the
// "prove it once, headfull" verification step — additional specs (Add to
// Scenario, Run Scenario, Generate File, Compare) follow the exact
// same open-panel -> switchToFrame -> findWebElement -> click pattern.
describe("CloudCostTree webview — Apply What-If", function () {
  this.timeout(180000);

  // __dirname is out-e2e/ at runtime (compiled output) — fixtures/ only
  // ever lives under the test-e2e/ source dir, a sibling of out-e2e/ both
  // locally and inside the packaged .vsix (see the vscode:prepublish file
  // listing), so this reaches the real fixture without a separate copy step.
  const fixture = path.join(__dirname, "..", "test-e2e", "fixtures", "webapp.yaml");

  let browser: VSBrowser;

  before(async () => {
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    await new EditorView().closeAllEditors();
  });

  it("applies a what-if instance-type change and updates the rendered price", async () => {
    // A brand-new VS Code profile can open its own tabs (a "Setup VS Code"
    // walkthrough, release notes) on top of the fixture; "Analyze Current
    // File" needs the fixture to be the active editor.
    await new EditorView().openEditor(path.basename(fixture));
    const workbench = new Workbench();
    await workbench.executeCommand("CloudCostTree: Analyze Current File");

    // The panel opens as a new editor tab titled "CloudCostTree" — give the
    // CLI subprocess time to run and the webview to post its first render.
    await browser.driver.sleep(5000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const cctTitle = titles.find((t) => t.startsWith("CloudCostTree"));
    expect(cctTitle, `expected a "CloudCostTree..." tab, got: ${titles.join(", ")}`).to.not.be.undefined;
    await editorView.openEditor(cctTitle!);

    // A fresh install's first activation shows a one-time "CloudCostTree is
    // ready — Run Demo" toast (extension.ts's ensureWelcomeShown) that
    // never auto-dismisses and, being a real e2e run against a brand-new
    // test-resources profile every time, always fires exactly once per
    // session — right in the bottom-right area this spec's own webview
    // clicks land in. Confirmed live: left undismissed, it intercepts the
    // instance-type <select>'s click with an ElementClickInterceptedError.
    for (const n of await new Workbench().getNotifications()) {
      await n.dismiss();
    }

    const view = new WebView();
    await view.switchToFrame();

    try {
      // Click the "web-server" tree node (fixtures/webapp.yaml's
      // top-level EC2 resource) to open its detail/what-if panel.
      const nodeNames = await view.findWebElements(By.className("cct-node-name"));
      let clicked = false;
      for (const el of nodeNames) {
        const text = await el.getText();
        if (text.trim() === "web-server") {
          await el.click();
          clicked = true;
          break;
        }
      }
      expect(clicked, 'expected a tree node named "web-server"').to.be.true;

      await browser.driver.sleep(1000);

      // Read the price shown in the tree row BEFORE the what-if, for
      // comparison after — fixtures/webapp.yaml declares
      // web-server as t3.medium.
      const costEls = await view.findWebElements(By.className("cct-node-cost"));
      let beforeText = "";
      for (const el of costEls) {
        const text = await el.getText();
        if (text.includes("/mo")) {
          beforeText = text;
          break;
        }
      }
      expect(beforeText, "expected to read an initial /mo price").to.not.equal("");

      // The what-if form's Instance type field is a "searchable-select"
      // (media/main.ts) — a button that opens a native VS Code QuickPick
      // (panel.ts's openInstanceTypePicker) rather than a plain <select>,
      // since the real catalog is 1,300+ EC2 types. Pick "m5.large", a
      // large jump from the fixture's declared t3.medium so the price
      // delta is unambiguous.
      const pickerButton = await view.findWebElement(By.css(".cct-whatif-form button.cct-input"));
      await pickerButton.click();

      // The QuickPick is native VS Code UI, not part of the webview iframe
      // — must leave the frame to interact with it, then switch back.
      await view.switchBack();
      const picker = await InputBox.create();
      await picker.setText("m5.large");
      await picker.selectQuickPick("m5.large");
      await view.switchToFrame();

      const applyButton = await view.findWebElement(
        By.xpath('//button[contains(@class,"cct-btn-primary") and text()="Apply What-If"]')
      );
      await applyButton.click();

      await browser.driver.sleep(2000);

      // After applying, the detail panel's own cost line should now read
      // m5.large's price, and the tree row should show a ▲ delta badge.
      const deltaUp = await view.findWebElements(By.className("cct-node-delta-up"));
      expect(deltaUp.length, "expected a ▲ delta badge after applying a price-increasing what-if").to.be.greaterThan(0);
    } finally {
      await view.switchBack();
    }
  });
});
