import * as fs from "fs";
import * as path from "path";
import { By, EditorView, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// "CloudCostTree: Organization Report" on Roots, end to end: the command
// finds the workspace's cloudcosttree-org.yaml, runs `org report --export
// json` through the real binary (several stacks at once, --jobs default)
// and renders the org view. Run via `npm run test:e2e:pro` against a
// Roots-activated binary (see generateFilePro.test.ts).
describe("CloudCostTree — Organization Report on Roots", function () {
  this.timeout(180000);

  const orgDir = path.join(__dirname, "..", "test-e2e", "fixtures", "org");
  const outDir = path.join(orgDir, "cloudcosttree-org-report");
  let browser: VSBrowser;

  before(async () => {
    fs.rmSync(outDir, { recursive: true, force: true });
    browser = VSBrowser.instance;
    await browser.openResources(orgDir);
    await browser.driver.sleep(3000);
  });

  after(async () => {
    fs.rmSync(outDir, { recursive: true, force: true });
    await new EditorView().closeAllEditors();
  });

  it("shows every stack, the failed one with its reason, and no Roots upsell", async () => {
    await new Workbench().executeCommand("CloudCostTree: Organization Report");
    await browser.driver.sleep(10000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const title = titles.find((t) => t.includes("Org report"));
    expect(title, `expected the org report tab, got: ${titles}`).to.not.be.undefined;
    await editorView.openEditor(title!);

    const view = new WebView();
    await view.switchToFrame();
    let text = "";
    try {
      text = await (await view.findWebElement(By.css("body"))).getText();
      // The save button is the page's way to export; it must be there.
      await view.findWebElement(By.xpath('//button[contains(text(),"Save report")]'));
    } finally {
      await view.switchBack();
    }

    for (const want of ["E2E org", "webapp-prod", "optimize-staging", "missing-stack", "Not estimated", "path not found"]) {
      expect(text, `org view should show "${want}"`).to.include(want);
    }
    expect(text.toLowerCase()).to.not.include("part of cloudcosttree roots");

    for (const n of await new Workbench().getNotifications()) {
      const message = await n.getMessage();
      expect(message.toLowerCase(), `unexpected notification: ${message}`).to.not.include("failed");
      await n.dismiss();
    }
  });
});
