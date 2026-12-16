import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { execFileSync } from "child_process";
import { By, EditorView, TextEditor, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// An OpenTofu .tofu file is analyzed like a .tf file: the CLI plans it
// with tofu, the panel opens, and the editor gets cost CodeLenses. Needs
// `tofu` in PATH (skipped otherwise); the fixture's provider uses throwaway
// keys, so the plan makes no AWS call (OpenTofu still downloads the AWS
// provider from registry.opentofu.org on first run).
describe("CloudCostTree — OpenTofu .tofu file", function () {
  this.timeout(300000);

  let browser: VSBrowser;
  let file: string;

  before(async function () {
    try {
      execFileSync("tofu", ["version"], { stdio: "ignore" });
    } catch {
      this.skip();
    }
    // Planned in a temp copy: tofu init writes .terraform/ next to it.
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "cct-e2e-tofu-"));
    file = path.join(dir, "main.tofu");
    fs.copyFileSync(path.join(__dirname, "..", "test-e2e", "fixtures", "tofu", "main.tofu"), file);
    browser = VSBrowser.instance;
    await browser.openResources(file);
  });

  after(async () => {
    await new EditorView().closeAllEditors();
    if (file) fs.rmSync(path.dirname(file), { recursive: true, force: true });
  });

  it("analyzes the .tofu file and shows cost CodeLenses on it", async () => {
    await new EditorView().openEditor("main.tofu");
    await new Workbench().executeCommand("CloudCostTree: Analyze Current File");

    // First run downloads the AWS provider: wait for the panel tab.
    const editorView = new EditorView();
    let cctTitle: string | undefined;
    for (let i = 0; i < 60 && !cctTitle; i++) {
      await browser.driver.sleep(2000);
      cctTitle = (await editorView.getOpenEditorTitles()).find((t) => t.startsWith("CloudCostTree"));
    }
    expect(cctTitle, "expected a CloudCostTree panel tab").to.not.be.undefined;

    // Kept for the failure message: an analysis error (e.g. tofu not in
    // the PATH VS Code hands the CLI) surfaces as a notification.
    const notices: string[] = [];
    for (const n of await new Workbench().getNotifications()) {
      notices.push(await n.getMessage());
      await n.dismiss();
    }

    await editorView.openEditor(cctTitle!);
    // The tab opens as soon as the analysis starts; the tree fills in when
    // tofu init + plan finish (the first run downloads the AWS provider).
    const view = new WebView();
    await view.switchToFrame();
    let names: string[] = [];
    let body = "";
    try {
      for (let i = 0; i < 60 && !names.some((n) => /orders/.test(n)); i++) {
        names = await Promise.all(
          (await view.findWebElements(By.className("cct-node-name"))).map((e) => e.getText())
        );
        if (!names.some((n) => /orders/.test(n))) await browser.driver.sleep(2000);
      }
      if (!names.some((n) => /orders/.test(n))) {
        body = await (await view.findWebElement(By.css("body"))).getText();
      }
    } finally {
      await view.switchBack();
    }
    expect(
      names.join(" | "),
      `the RDS instance from the .tofu file. Panel text: ${body.slice(0, 2000)}\nNotifications: ${notices.join(" || ")}`
    ).to.match(/orders/);

    const editor = (await editorView.openEditor("main.tofu")) as TextEditor;
    let lenses: string[] = [];
    for (let i = 0; i < 10 && !lenses.some((t) => /💰 \$[\d,.]+\/mo/.test(t)); i++) {
      await browser.driver.sleep(2000);
      lenses = await Promise.all((await editor.getCodeLenses()).map((l) => l.getText()));
    }
    expect(lenses.some((t) => /💰 \$[\d,.]+\/mo/.test(t)), `expected a priced CodeLens, got: ${lenses.join(", ")}`).to.be.true;
  });
});
