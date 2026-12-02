import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { By, EditorView, InputBox, ModalDialog, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real button-driven E2E for "💾 Save Snapshot" on the PRO tier — the "Yes"
// (include usage data) path must save a real snapshot with NO Free-tier
// upsell wording, unlike saveSnapshotFree.test.ts's second save. Run
// separately via `npm run test:e2e:pro` (see package.json) against a
// Roots-activated binary, same setup as generateFilePro.test.ts.
//
// Deliberately does not assert on the exact success wording beyond "no Roots
// upsell": --with-usage makes real AWS calls (applyUsageBasedCloudWatchOverrides,
// cmd/cloudcosttree/license_gate.go), which soft-degrade to a warning
// notice — not a failure — when this machine's AWS credentials/region/
// permissions aren't fully set up for it. Either outcome is correct
// behavior for a Roots binary; only seeing the Free-tier "requires
// CloudCostTree Roots" note would be a real bug.
describe("CloudCostTree webview — Save Snapshot on Roots", function () {
  this.timeout(180000);

  const fixtureDir = path.join(__dirname, "..", "test-e2e", "fixtures");
  const fixture = path.join(fixtureDir, "webapp.yaml");
  const today = new Date().toISOString().slice(0, 10);
  const snapshotPath = path.join(os.homedir(), ".cloudcosttree", "history", `webapp-${today}-cct.json`);

  let browser: VSBrowser;

  before(async () => {
    fs.rmSync(snapshotPath, { force: true });
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    fs.rmSync(snapshotPath, { force: true });
    await new EditorView().closeAllEditors();
  });

  it("saves a real snapshot with no Free-tier upsell wording", async () => {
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
      const saveButton = await view.findWebElement(
        By.xpath('//button[contains(@class,"cct-btn") and contains(text(),"Save Snapshot")]')
      );
      await saveButton.click();
    } finally {
      await view.switchBack();
    }

    await browser.driver.sleep(500);
    await (await InputBox.create()).confirm(); // accept the pre-filled default snapshot name
    await browser.driver.sleep(500);
    await new ModalDialog().pushButton("Yes");
    await browser.driver.sleep(3000); // --with-usage's real AWS calls are slower than a plain save

    expect(fs.existsSync(snapshotPath), "expected a snapshot file to be written").to.be.true;

    const notifications = await new Workbench().getNotifications();
    let sawSnapshotNotification = false;
    for (const n of notifications) {
      const message = await n.getMessage();
      if (message.toLowerCase().includes("snapshot") && message.toLowerCase().includes("saved")) {
        sawSnapshotNotification = true;
        expect(message.toLowerCase(), `Roots run must never show the Free upsell: ${message}`).to.not.include("requires cloudcosttree pro");
      }
      await n.dismiss();
    }
    expect(sawSnapshotNotification, "expected a 'snapshot ... saved' notification").to.be.true;
  });
});
