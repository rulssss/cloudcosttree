import * as path from "path";
import { CheckboxSetting, EditorView, ModalDialog, VSBrowser, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real, button-driven E2E for the --flow-logs consent flow (extension.ts's
// ensureFlowLogsConsent). Same shape as reconcileConsent.test.ts. The modal
// here must warn about the CloudWatch Logs Insights scan cost AND make clear
// this never *enables* Flow Logs. Free binary only (no AWS calls).
describe("CloudCostTree — --flow-logs consent flow (Free)", function () {
  this.timeout(180000);

  const fixture = path.join(__dirname, "..", "test-e2e", "fixtures", "webapp.yaml");
  let browser: VSBrowser;

  async function flowLogsCheckbox(): Promise<CheckboxSetting> {
    const settings = await new Workbench().openSettings();
    for (let attempt = 0; attempt < 5; attempt++) {
      const setting = (await settings.findSettingByID("cloudcosttree.flowLogs")) as CheckboxSetting | undefined;
      if (setting) return setting;
      await new Promise((r) => setTimeout(r, 1000));
    }
    throw new Error("cloudcosttree.flowLogs setting never appeared in the Settings UI");
  }

  before(async () => {
    browser = VSBrowser.instance;
    await new Workbench().executeCommand("CloudCostTree: Reset AWS Consent Prompts");
    await browser.driver.sleep(500);
    await browser.openResources(fixture);
  });

  after(async () => {
    try {
      const checkbox = await flowLogsCheckbox();
      if (await checkbox.getValue()) {
        await checkbox.setValue(false);
      }
    } catch {
      // already off — fine.
    }
    await new EditorView().closeAllEditors();
  });

  it("shows a cost-aware modal when turned on, and reverts the checkbox on Cancel", async () => {
    const checkbox = await flowLogsCheckbox();
    expect(await checkbox.getValue(), "expected cloudcosttree.flowLogs to start off").to.equal(false);

    await checkbox.setValue(true);
    await browser.driver.sleep(1000);

    const dialog = new ModalDialog();
    const message = await dialog.getMessage();
    expect(message).to.contain("VPC Flow Logs");

    const details = await dialog.getDetails();
    expect(details).to.contain("never enables Flow Logs");
    expect(details).to.contain("$0.005 per GB scanned");
    expect(details).to.contain("read-only");

    await dialog.pushButton("Cancel");
    await browser.driver.sleep(1000);

    const checkboxAfter = await flowLogsCheckbox();
    expect(await checkboxAfter.getValue(), "declining the modal should revert the checkbox").to.equal(false);
  });

  it("keeps the setting on after accepting", async () => {
    const checkbox = await flowLogsCheckbox();
    await checkbox.setValue(true);
    await browser.driver.sleep(1000);

    const dialog = new ModalDialog();
    await dialog.pushButton("Enable");
    await browser.driver.sleep(500);

    const checkboxAfter = await flowLogsCheckbox();
    expect(await checkboxAfter.getValue(), "accepting the modal should leave the checkbox on").to.equal(true);
  });
});
