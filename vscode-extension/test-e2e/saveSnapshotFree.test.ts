import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { By, EditorView, InputBox, ModalDialog, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real button-driven E2E for "💾 Save Snapshot" on the FREE tier. Unlike
// "Generate File", plain `cloudcosttree history save` has NO Free/Roots
// gate at all -- only its --with-usage flag does, and even that
// soft-degrades (an upsell note, save still happens) rather than failing
// (see cmd/cloudcosttree/history_cmd.go / pkg/history/store.go) -- so this
// must write a real snapshot on Free in BOTH the "No" and "Yes"
// usage-question paths, with only the toast wording differing. Also
// exercises the name-collision retry: the pre-filled default name is
// "<file>-<date>-cct" (accepted as-is below via the name input box's
// confirm()), so a second save of the same fixture on the same day always
// collides with the first by construction, with no extra setup needed to
// force it.
describe("CloudCostTree webview — Save Snapshot on Free", function () {
  this.timeout(180000);

  // __dirname is out-e2e/ at runtime — see applyWhatIf.test.ts's fixture
  // comment for why this reaches back into the sibling test-e2e/ source dir.
  const fixtureDir = path.join(__dirname, "..", "test-e2e", "fixtures");
  const fixture = path.join(fixtureDir, "webapp.yaml");
  const today = new Date().toISOString().slice(0, 10);
  const snapshotPath = path.join(os.homedir(), ".cloudcosttree", "history", `webapp-${today}-cct.json`);

  let browser: VSBrowser;

  before(async () => {
    // Clean slate: a same-day snapshot left over from a previous run of
    // this spec would make the "no usage data yet" / collision-retry
    // assertions below meaningless.
    fs.rmSync(snapshotPath, { force: true });
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    fs.rmSync(snapshotPath, { force: true });
    await new EditorView().closeAllEditors();
  });

  async function clickSaveSnapshotButton(): Promise<void> {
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
  }

  it("saves without usage data on 'No', then saves-with-a-Roots-note plus an overwrite retry on 'Yes'", async () => {
    const workbench = new Workbench();
    await workbench.executeCommand("CloudCostTree: Analyze Current File");
    await browser.driver.sleep(5000);

    // First save: accept the pre-filled default name, then decline usage
    // data -> plain success, file written.
    await clickSaveSnapshotButton();
    await browser.driver.sleep(500);
    await (await InputBox.create()).confirm();
    await browser.driver.sleep(500);
    await new ModalDialog().pushButton("No");
    await browser.driver.sleep(1500);

    expect(fs.existsSync(snapshotPath), "expected a snapshot file after the first save").to.be.true;

    let notifications = await new Workbench().getNotifications();
    let sawPlainSuccess = false;
    for (const n of notifications) {
      const message = await n.getMessage();
      if (message.toLowerCase().includes("snapshot") && message.toLowerCase().includes("saved") && !message.toLowerCase().includes("pro")) {
        sawPlainSuccess = true;
      }
      // Dismiss every notification we saw — a toast left on screen can
      // intercept clicks later in this same spec (see generateFileFree.test.ts's
      // identical note: confirmed live to block a later click if left up).
      await n.dismiss();
    }
    expect(sawPlainSuccess, "expected a plain 'snapshot saved' notification with no Roots mention").to.be.true;

    // Second save, same file/same day -> same accepted-as-is default name ->
    // a real collision. This time accept the usage-data question, proving
    // Free still saves the snapshot (just without usage data) instead of
    // failing outright.
    await clickSaveSnapshotButton();
    await browser.driver.sleep(500);
    await (await InputBox.create()).confirm();
    await browser.driver.sleep(500);
    await new ModalDialog().pushButton("Yes");
    // Longer than the first save's post-dialog wait: this save also passes
    // -with-usage (real, if fast on Free since it's gated before any AWS
    // call), and the collision dialog only renders once that whole CLI
    // round-trip + rejection reaches the extension host.
    await browser.driver.sleep(3000);

    // Not asserting on the collision dialog's exact message text here: it's
    // a showWarningMessage (vs. the Yes/No question's showInformationMessage
    // above), and VS Code 1.95.3 renders that variant's text under a
    // different internal selector than ModalDialog.getMessage() expects
    // (confirmed live: NoSuchElementError on ".dialog-message-text") — a
    // page-object/VS-Code-version mismatch, not something this test needs
    // to work around beyond pushing the button, which uses the same
    // Notification-button locator both dialog variants share.
    await new ModalDialog().pushButton("Overwrite");
    await browser.driver.sleep(1500);

    expect(fs.existsSync(snapshotPath), "expected the snapshot file to still exist after the overwrite").to.be.true;

    notifications = await new Workbench().getNotifications();
    let sawProUpsell = false;
    for (const n of notifications) {
      const message = await n.getMessage();
      if (message.toLowerCase().includes("snapshot") && message.toLowerCase().includes("roots")) {
        sawProUpsell = true;
      }
      await n.dismiss();
    }
    expect(sawProUpsell, "expected the second save's notification to mention Roots (usage data requested on Free)").to.be.true;
  });
});
