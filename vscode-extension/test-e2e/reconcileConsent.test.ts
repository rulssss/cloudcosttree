import * as path from "path";
import { CheckboxSetting, EditorView, ModalDialog, VSBrowser, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real, button-driven E2E for the --reconcile consent flow (extension.ts's
// ensureReconcileConsent). Same shape as withUsageConsent.test.ts, but the
// modal here must additionally warn about the $0.01/request Cost Explorer
// cost — that's the whole reason --reconcile has its own consent gate
// rather than riding on --with-usage's. Free binary only (no AWS calls).
describe("CloudCostTree — --reconcile consent flow (Free)", function () {
  this.timeout(180000);

  const fixture = path.join(__dirname, "..", "test-e2e", "fixtures", "webapp.yaml");
  let browser: VSBrowser;

  async function reconcileCheckbox(): Promise<CheckboxSetting> {
    const settings = await new Workbench().openSettings();
    for (let attempt = 0; attempt < 5; attempt++) {
      const setting = (await settings.findSettingByID("cloudcosttree.reconcile")) as CheckboxSetting | undefined;
      if (setting) return setting;
      await new Promise((r) => setTimeout(r, 1000));
    }
    throw new Error("cloudcosttree.reconcile setting never appeared in the Settings UI");
  }

  before(async () => {
    browser = VSBrowser.instance;
    await new Workbench().executeCommand("CloudCostTree: Reset AWS Consent Prompts");
    await browser.driver.sleep(500);
    await browser.openResources(fixture);
  });

  after(async () => {
    try {
      const checkbox = await reconcileCheckbox();
      if (await checkbox.getValue()) {
        await checkbox.setValue(false);
      }
    } catch {
      // already off — fine.
    }
    await new EditorView().closeAllEditors();
  });

  it("shows a cost-aware modal when turned on, and reverts the checkbox on Cancel", async () => {
    const checkbox = await reconcileCheckbox();
    expect(await checkbox.getValue(), "expected cloudcosttree.reconcile to start off").to.equal(false);

    await checkbox.setValue(true);
    await browser.driver.sleep(1000);

    const dialog = new ModalDialog();
    const message = await dialog.getMessage();
    expect(message).to.contain("reconciliation against your real bill");

    const details = await dialog.getDetails();
    expect(details).to.contain("Cost Explorer");
    expect(details).to.contain("$0.01 per request");
    expect(details).to.contain("cached");
    expect(details).to.contain("read-only");

    await dialog.pushButton("Cancel");
    await browser.driver.sleep(1000);

    const checkboxAfter = await reconcileCheckbox();
    expect(await checkboxAfter.getValue(), "declining the modal should revert the checkbox").to.equal(false);
  });

  it("keeps the setting on after accepting", async () => {
    const checkbox = await reconcileCheckbox();
    await checkbox.setValue(true);
    await browser.driver.sleep(1000);

    const dialog = new ModalDialog();
    await dialog.pushButton("Enable");
    await browser.driver.sleep(500);

    const checkboxAfter = await reconcileCheckbox();
    expect(await checkboxAfter.getValue(), "accepting the modal should leave the checkbox on").to.equal(true);
  });
});
